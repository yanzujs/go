package refund

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"gindemo/internal/order"
	"gindemo/internal/platform/apperr"
	"gindemo/internal/platform/db"
	"gindemo/internal/product"
)

const (
	defaultLimit = 20
	maxLimit     = 100
	maxReasonLen = 200
	maxNoteLen   = 200
)

// Repoer 是 Service 需要的退款存储能力，定义在使用方。
type Repoer interface {
	List(ctx context.Context, f ListFilter) ([]Refund, int, error)
	Get(ctx context.Context, id int64) (*Refund, error)
	Create(ctx context.Context, orderID int64, reason string) (*Refund, error)
	UpdateStatus(ctx context.Context, id int64, status, note string, handledBy int64) (*Refund, error)
}

// OrderStore 是退款域对订单域的全部需求：
// 申请时读订单校验归属/状态；审核通过时把订单置为 refunded 并写一条 refunded 轨迹。
type OrderStore interface {
	Get(ctx context.Context, id int64) (*order.Order, error)
	Refund(ctx context.Context, id int64) (*order.Order, error)
	AddEvent(ctx context.Context, orderID int64, action string, actorID int64, note string) error
}

// ProductStore 是退款域对商品域的全部需求：审核通过时把整单商品库存加回去。
type ProductStore interface {
	IncreaseStock(ctx context.Context, id int64, qty int) error
}

// TxManager 把"开事务 + 构造事务内的各域 repo"封装起来。
type TxManager interface {
	InTx(ctx context.Context, fn func(refunds Repoer, orders OrderStore, products ProductStore) error) error
}

type Service struct {
	reads  Repoer     // 普通查询/单条更新走连接池
	orders OrderStore // 申请退款时读订单（校验归属和状态）
	tx     TxManager
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{
		reads:  NewRepo(pool),
		orders: order.NewRepo(pool),
		tx:     &pgTx{pool: pool},
	}
}

// pgTx 是 TxManager 的生产实现：在一个 pgx 事务里构造退款、订单、商品三个 repo。
type pgTx struct {
	pool *pgxpool.Pool
}

func (t *pgTx) InTx(ctx context.Context, fn func(Repoer, OrderStore, ProductStore) error) error {
	return db.InTx(ctx, t.pool, func(q db.Querier) error {
		return fn(NewRepo(q), order.NewRepo(q), product.NewRepo(q))
	})
}

func (s *Service) List(ctx context.Context, f ListFilter) (*Page, error) {
	if f.Limit == 0 {
		f.Limit = defaultLimit
	}
	if f.Limit < 1 || f.Limit > maxLimit {
		return nil, invalid("limit", "limit 必须在 1 到 100 之间")
	}
	if f.Offset < 0 {
		return nil, invalid("offset", "offset 不能为负数")
	}
	if f.UserID < 0 {
		return nil, invalid("user_id", "user_id 不能为负数")
	}
	if f.OrderID < 0 {
		return nil, invalid("order_id", "order_id 不能为负数")
	}

	f.Status = strings.ToLower(strings.TrimSpace(f.Status))
	switch f.Status {
	case "", StatusPending, StatusApproved, StatusRejected, StatusCancelled:
	default:
		return nil, invalid("status", "status 只支持 pending、approved、rejected、cancelled")
	}

	switch f.SortBy {
	case "":
		f.SortBy = "id"
	case "id", "amount_cents", "status", "created_at", "updated_at":
	default:
		return nil, invalid("sort", "sort 只支持 id、amount_cents、status、created_at、updated_at")
	}

	switch strings.ToLower(f.Order) {
	case "":
		f.Order = "asc"
	case "asc", "desc":
		f.Order = strings.ToLower(f.Order)
	default:
		return nil, invalid("order", "order 只支持 asc、desc")
	}

	refunds, total, err := s.reads.List(ctx, f)
	if err != nil {
		return nil, err
	}
	return &Page{
		Data:   refunds,
		Count:  len(refunds),
		Total:  total,
		Limit:  f.Limit,
		Offset: f.Offset,
	}, nil
}

func (s *Service) Get(ctx context.Context, id int64) (*Refund, error) {
	return s.reads.Get(ctx, id)
}

// Apply 发起整单退款申请。普通买家只能对自己的订单申请，管理员可以代为申请。
// 只有 paid / shipped / completed 的订单可以申请；金额由订单表决定，客户端不能指定。
func (s *Service) Apply(ctx context.Context, in ApplyInput) (*Refund, error) {
	if in.OrderID < 1 {
		return nil, invalid("order_id", "order_id 必须大于 0")
	}
	reason, err := normalizeReason(in.Reason)
	if err != nil {
		return nil, err
	}

	o, err := s.orders.Get(ctx, in.OrderID)
	if err != nil {
		return nil, err
	}
	if !in.IsAdmin && o.UserID != in.ActorID {
		return nil, apperr.Forbidden("无权为该订单申请退款")
	}
	if !refundableStatus(o.Status) {
		return nil, conflict("当前订单状态不能申请退款")
	}

	// repo 的 insert ... select 还会再校验一次订单状态；
	// 并发下如果订单刚好变成 refunded，这里会返回 409 而不是写出一条脏申请。
	return s.reads.Create(ctx, o.ID, reason)
}

// Approve 是管理员审核通过退款申请，是跨域事务的核心：
//  1. 条件更新退款单 pending → approved（同时抢占这一行，并发审核只有一个成功）
//  2. 条件更新订单 paid/shipped/completed → refunded
//  3. 按 product_id 升序回补整单库存
//  4. 写一条 refunded 订单轨迹
//
// 任何一步失败整个事务回滚，不会出现"退款通过但库存没退/订单状态没变"。
func (s *Service) Approve(ctx context.Context, id int64, note string, actorID int64) (*Refund, error) {
	note, err := normalizeNote(note, false)
	if err != nil {
		return nil, err
	}

	var out *Refund
	err = s.tx.InTx(ctx, func(refunds Repoer, orders OrderStore, products ProductStore) error {
		r, err := refunds.UpdateStatus(ctx, id, StatusApproved, note, actorID)
		if err != nil {
			return err
		}
		if _, err := orders.Refund(ctx, r.OrderID); err != nil {
			return err
		}
		o, err := orders.Get(ctx, r.OrderID)
		if err != nil {
			return err
		}

		// 和下单、取消订单保持同样的加锁顺序（product_id 升序），避免死锁。
		items := append([]order.Item(nil), o.Items...)
		sort.Slice(items, func(i, j int) bool { return items[i].ProductID < items[j].ProductID })
		for _, it := range items {
			if err := products.IncreaseStock(ctx, it.ProductID, it.Quantity); err != nil {
				return err
			}
		}

		eventNote := fmt.Sprintf("退款单 #%d 审核通过，整单退款 %s", r.ID, formatCents(r.AmountCents))
		if err := orders.AddEvent(ctx, r.OrderID, order.StatusRefunded, actorID, eventNote); err != nil {
			return err
		}

		out = r
		return nil
	})
	if err != nil {
		if errors.Is(err, order.ErrStatusConflict) {
			return nil, conflict("当前订单状态不能退款")
		}
		return nil, err
	}
	return out, nil
}

// Reject 是管理员驳回退款申请：只有 pending 能驳回，必须填写驳回原因。
// 订单状态不变，买家可以修改后重新申请。
func (s *Service) Reject(ctx context.Context, id int64, note string, actorID int64) (*Refund, error) {
	note, err := normalizeNote(note, true)
	if err != nil {
		return nil, err
	}
	return s.reads.UpdateStatus(ctx, id, StatusRejected, note, actorID)
}

// Cancel 撤销一条待审核的退款申请（买家本人或管理员）。订单状态不变，可以重新申请。
func (s *Service) Cancel(ctx context.Context, id int64, actorID int64) (*Refund, error) {
	return s.reads.UpdateStatus(ctx, id, StatusCancelled, "", actorID)
}

func refundableStatus(status string) bool {
	switch status {
	case order.StatusPaid, order.StatusShipped, order.StatusCompleted:
		return true
	default:
		return false
	}
}

func normalizeReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return "", invalid("reason", "退款原因不能为空")
	}
	if utf8.RuneCountInString(reason) > maxReasonLen {
		return "", invalid("reason", "退款原因不能超过 200 个字符")
	}
	return reason, nil
}

func normalizeNote(note string, required bool) (string, error) {
	note = strings.TrimSpace(note)
	if note == "" && required {
		return "", invalid("note", "驳回时必须填写原因")
	}
	if utf8.RuneCountInString(note) > maxNoteLen {
		return "", invalid("note", "note 不能超过 200 个字符")
	}
	return note, nil
}

// formatCents 把分格式化成 ¥12.34，只用于写订单轨迹的备注。
func formatCents(cents int64) string {
	if cents < 0 {
		cents = -cents
	}
	return fmt.Sprintf("¥%d.%02d", cents/100, cents%100)
}
