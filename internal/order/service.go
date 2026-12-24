package order

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"gindemo/internal/platform/db"
	"gindemo/internal/product"
)

const (
	defaultLimit         = 20
	maxLimit             = 100
	maxItemsPerOrder     = 20
	maxQuantity          = 99
	maxIdempotencyKeyLen = 128
	maxTrackingNoLen     = 64
)

// Repoer 是 Service 需要的订单存储能力。
type Repoer interface {
	Get(ctx context.Context, id int64) (*Order, error)
	List(ctx context.Context, f ListFilter) ([]Order, int, error)
	Create(ctx context.Context, userID int64, items []Item, idempotencyKey string, actorID int64) (*Order, error)
	UpdateStatus(ctx context.Context, id int64, from, to string) (*Order, error)
	GetByIdempotencyKey(ctx context.Context, userID int64, key string) (*Order, error)
	Ship(ctx context.Context, id int64, trackingNo string) (*Order, error)
	Complete(ctx context.Context, id int64) (*Order, error)
	AddEvent(ctx context.Context, orderID int64, action string, actorID int64, note string) error
}

// ProductStore 是订单域对商品域的全部需求：下单扣库存、取消补库存。
// 定义在 order 包（使用方），product 包不需要知道订单的存在。
type ProductStore interface {
	DecreaseStock(ctx context.Context, id int64, qty int) (*product.Product, error)
	IncreaseStock(ctx context.Context, id int64, qty int) error
}

// TxManager 把"开事务 + 构造事务内的 repo"封装起来。
// 这样 Service 不直接依赖 pgx，单测里塞一个假实现就能跑。
type TxManager interface {
	InTx(ctx context.Context, fn func(products ProductStore, orders Repoer) error) error
}

type Service struct {
	reads Repoer // 普通查询走连接池
	tx    TxManager
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{
		reads: NewRepo(pool),
		tx:    &pgTx{pool: pool},
	}
}

// pgTx 是 TxManager 的生产实现：在一个 pgx 事务里构造两个 repo。
type pgTx struct {
	pool *pgxpool.Pool
}

func (t *pgTx) InTx(ctx context.Context, fn func(ProductStore, Repoer) error) error {
	return db.InTx(ctx, t.pool, func(q db.Querier) error {
		return fn(product.NewRepo(q), NewRepo(q))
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

	switch f.SortBy {
	case "":
		f.SortBy = "id"
	case "id", "total_cents", "status", "created_at", "updated_at":
	default:
		return nil, invalid("sort", "sort 只支持 id、total_cents、status、created_at、updated_at")
	}

	switch strings.ToLower(f.Order) {
	case "":
		f.Order = "asc"
	case "asc", "desc":
		f.Order = strings.ToLower(f.Order)
	default:
		return nil, invalid("order", "order 只支持 asc、desc")
	}

	orders, total, err := s.reads.List(ctx, f)
	if err != nil {
		return nil, err
	}

	return &Page{
		Data:   orders,
		Count:  len(orders),
		Total:  total,
		Limit:  f.Limit,
		Offset: f.Offset,
	}, nil
}

func (s *Service) Get(ctx context.Context, id int64) (*Order, error) {
	return s.reads.Get(ctx, id)
}

// Create 是跨模块事务的核心：
// 同一事务里依次扣商品库存、写订单头、写订单明细，任何一步失败全部回滚。
//
// 带幂等键时先走一次快路径查询；并发打进来的同一键会撞唯一索引，
// 事务回滚后重读先落库的那张单返回，调用方看起来就是"只下了一次"。
func (s *Service) Create(ctx context.Context, in CreateInput) (*CreateResult, error) {
	if in.UserID < 1 {
		return nil, invalid("user_id", "user_id 必须大于 0")
	}
	if len(in.Items) == 0 {
		return nil, invalid("items", "items 不能为空")
	}
	if len(in.Items) > maxItemsPerOrder {
		return nil, invalid("items", "一次最多下单 20 种商品")
	}

	key := strings.TrimSpace(in.IdempotencyKey)
	if len(key) > maxIdempotencyKeyLen {
		return nil, invalid("idempotency_key", "Idempotency-Key 最长 128 个字符")
	}

	items := make([]ItemInput, len(in.Items))
	copy(items, in.Items)

	seen := make(map[int64]bool, len(items))
	for i, it := range items {
		if it.ProductID < 1 {
			return nil, invalid(fmt.Sprintf("items[%d].product_id", i), "product_id 必须大于 0")
		}
		if it.Quantity < 1 || it.Quantity > maxQuantity {
			return nil, invalid(fmt.Sprintf("items[%d].quantity", i), "quantity 必须在 1 到 99 之间")
		}
		if seen[it.ProductID] {
			return nil, invalid(fmt.Sprintf("items[%d].product_id", i), "product_id 不能重复")
		}
		seen[it.ProductID] = true
	}

	// 快路径：这个键已经下过单，直接返回上一次的结果，完全不进事务。
	if key != "" {
		o, err := s.reads.GetByIdempotencyKey(ctx, in.UserID, key)
		if err == nil {
			return &CreateResult{Order: o, Replayed: true}, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}

	// 按 product_id 排序再扣库存：所有订单用同一个加锁顺序，避免互相等待成死锁。
	sort.Slice(items, func(i, j int) bool { return items[i].ProductID < items[j].ProductID })

	// 订单轨迹的操作人：管理员替别人建单时是管理员，普通用户下单时就是买家自己。
	actorID := in.ActorUserID
	if actorID < 1 {
		actorID = in.UserID
	}

	var out *Order
	err := s.tx.InTx(ctx, func(products ProductStore, orders Repoer) error {
		snapshots := make([]Item, 0, len(items))
		for _, it := range items {
			p, err := products.DecreaseStock(ctx, it.ProductID, it.Quantity)
			if err != nil {
				return err
			}
			snapshots = append(snapshots, Item{
				ProductID:      p.ID,
				ProductName:    p.Name,
				UnitPriceCents: p.PriceCents,
				Quantity:       it.Quantity,
			})
		}

		o, err := orders.Create(ctx, in.UserID, snapshots, key, actorID)
		if err != nil {
			return err
		}
		out = o
		return nil
	})

	// 并发同键：另一个请求先落库了，我们的事务已回滚（库存也退回去了）。
	// 这时把它的订单读出来还给自己，语义上等价于"这一次请求就是那一次"。
	if errors.Is(err, errDuplicateKey) {
		o, getErr := s.reads.GetByIdempotencyKey(ctx, in.UserID, key)
		if getErr != nil {
			return nil, getErr
		}
		return &CreateResult{Order: o, Replayed: true}, nil
	}
	if err != nil {
		return nil, err
	}
	return &CreateResult{Order: out}, nil
}

// Pay 把待支付订单标记为已支付，并在同一事务里记一条 paid 轨迹。
// 单条条件 UPDATE 自带原子性；事务是为了让状态和轨迹一起成功或回滚。
func (s *Service) Pay(ctx context.Context, id int64, actorID int64) (*Order, error) {
	var out *Order
	err := s.tx.InTx(ctx, func(_ ProductStore, orders Repoer) error {
		o, err := orders.UpdateStatus(ctx, id, StatusCreated, StatusPaid)
		if err != nil {
			return err
		}
		if err := orders.AddEvent(ctx, id, StatusPaid, actorID, ""); err != nil {
			return err
		}
		out = o
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Cancel 取消订单，并在**同一个事务**里把每件商品的库存加回去。
// 状态翻转用条件 UPDATE 抢行锁：两个人同时取消，只有一个能翻转成功，
// 另一个拿到 StatusConflictError，库存不会被加两次。
func (s *Service) Cancel(ctx context.Context, id int64, actorID int64) (*Order, error) {
	var out *Order

	err := s.tx.InTx(ctx, func(products ProductStore, orders Repoer) error {
		if _, err := orders.UpdateStatus(ctx, id, StatusCreated, StatusCancelled); err != nil {
			return err
		}
		if err := orders.AddEvent(ctx, id, StatusCancelled, actorID, ""); err != nil {
			return err
		}

		// 明细在同一事务里读，读到的就是这张单的最终内容。
		o, err := orders.Get(ctx, id)
		if err != nil {
			return err
		}

		// 和下单保持同样的加锁顺序（product_id 升序），避免死锁。
		items := o.Items
		sort.Slice(items, func(i, j int) bool { return items[i].ProductID < items[j].ProductID })
		for _, it := range items {
			if err := products.IncreaseStock(ctx, it.ProductID, it.Quantity); err != nil {
				return err
			}
		}

		out = o
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Ship 是管理员发货：只允许 paid → shipped，物流单号必填。
func (s *Service) Ship(ctx context.Context, id int64, trackingNo string, actorID int64) (*Order, error) {
	trackingNo = strings.TrimSpace(trackingNo)
	if trackingNo == "" {
		return nil, invalid("tracking_no", "tracking_no 不能为空")
	}
	if utf8.RuneCountInString(trackingNo) > maxTrackingNoLen {
		return nil, invalid("tracking_no", "tracking_no 不能超过 64 个字符")
	}

	var out *Order
	err := s.tx.InTx(ctx, func(_ ProductStore, orders Repoer) error {
		o, err := orders.Ship(ctx, id, trackingNo)
		if err != nil {
			return err
		}
		if err := orders.AddEvent(ctx, id, StatusShipped, actorID, "快递单号："+trackingNo); err != nil {
			return err
		}
		out = o
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ConfirmReceipt 把 shipped 的订单置为 completed（买家确认收货，管理员可代为确认）。
func (s *Service) ConfirmReceipt(ctx context.Context, id int64, actorID int64) (*Order, error) {
	var out *Order
	err := s.tx.InTx(ctx, func(_ ProductStore, orders Repoer) error {
		o, err := orders.Complete(ctx, id)
		if err != nil {
			return err
		}
		if err := orders.AddEvent(ctx, id, StatusCompleted, actorID, ""); err != nil {
			return err
		}
		out = o
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
