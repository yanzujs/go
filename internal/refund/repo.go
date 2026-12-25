package refund

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"gindemo/internal/platform/db"
	"gindemo/internal/refund/refunddb"
)

// Repo 只负责数据库访问：执行 sqlc 生成的退款查询、把行模型转成领域模型、
// 把数据库错误（无行、唯一索引冲突）翻译成领域错误。
type Repo struct {
	q *refunddb.Queries
}

func NewRepo(q db.Querier) *Repo {
	return &Repo{q: refunddb.New(q)}
}

func refundFromRow(r refunddb.Refund) *Refund {
	return &Refund{
		ID:          r.ID,
		OrderID:     r.OrderID,
		UserID:      r.UserID,
		AmountCents: r.AmountCents,
		Reason:      r.Reason,
		Status:      r.Status,
		AdminNote:   r.AdminNote,
		HandledBy:   r.HandledBy,
		HandledAt:   nullableTime(r.HandledAt),
		CreatedAt:   r.CreatedAt,
		UpdatedAt:   r.UpdatedAt,
	}
}

// nullableTime 把可空 timestamptz 的 pgtype.Timestamptz 转成 *time.Time。
func nullableTime(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

func refundsFromRows(rows []refunddb.Refund) []Refund {
	refunds := make([]Refund, 0, len(rows))
	for _, row := range rows {
		refunds = append(refunds, *refundFromRow(row))
	}
	return refunds
}

func (r *Repo) Get(ctx context.Context, id int64) (*Refund, error) {
	row, err := r.q.GetRefund(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询退款申请 %d: %w", id, err)
	}
	return refundFromRow(row), nil
}

// Create 用 insert ... select 一步完成"校验订单状态 + 取金额 + 写申请"：
// 只有订单仍是 paid / shipped / completed 才能插入，金额直接取 orders.total_cents。
// 没插入行说明订单不存在或状态已变，由错误翻译成 404 / 409。
func (r *Repo) Create(ctx context.Context, orderID int64, reason string) (*Refund, error) {
	row, err := r.q.CreateRefund(ctx, refunddb.CreateRefundParams{
		Reason:  reason,
		OrderID: orderID,
	})
	if err == nil {
		return refundFromRow(row), nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, conflict("当前订单状态不能申请退款")
	}
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch pgErr.Code {
		case "23505":
			// 部分唯一索引 refunds_active_order_uidx：同一订单已有待审核/已通过的申请。
			return nil, conflict("该订单已有进行中的退款申请")
		case "23503":
			// 订单或用户刚被删（极少见），按不存在处理。
			return nil, ErrNotFound
		}
	}
	return nil, fmt.Errorf("创建退款申请: %w", err)
}

// UpdateStatus 是条件更新：只有当前状态为 pending 才会改。
// 0 行时再查一次，区分"退款单不存在"(404) 和"已经处理过了"(409)。
func (r *Repo) UpdateStatus(ctx context.Context, id int64, status, note string, handledBy int64) (*Refund, error) {
	var handler *int64
	if handledBy > 0 {
		h := handledBy
		handler = &h
	}

	row, err := r.q.UpdateRefundStatus(ctx, refunddb.UpdateRefundStatusParams{
		Status:    status,
		AdminNote: note,
		HandledBy: handler,
		ID:        id,
	})
	if err == nil {
		return refundFromRow(row), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("更新退款申请 %d 状态: %w", id, err)
	}

	current, getErr := r.q.GetRefund(ctx, id)
	if errors.Is(getErr, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if getErr != nil {
		return nil, fmt.Errorf("查询退款申请 %d 状态: %w", id, getErr)
	}
	return nil, conflict(fmt.Sprintf("退款申请已处理（当前状态 %s），不能重复操作", current.Status))
}

func (r *Repo) List(ctx context.Context, f ListFilter) ([]Refund, int, error) {
	total, err := r.q.CountRefunds(ctx, refunddb.CountRefundsParams{
		UserID:  f.UserID,
		OrderID: f.OrderID,
		Status:  f.Status,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("统计退款申请总数: %w", err)
	}

	sortBy, sortDir := f.SortBy, f.Order
	if sortBy == "" {
		sortBy = "id"
	}
	if sortDir == "" {
		sortDir = "asc"
	}
	rows, err := r.q.ListRefunds(ctx, refunddb.ListRefundsParams{
		UserID:  f.UserID,
		OrderID: f.OrderID,
		Status:  f.Status,
		SortBy:  sortBy,
		SortDir: sortDir,
		Limit:   int64(f.Limit),
		Offset:  int64(f.Offset),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("查询退款申请列表: %w", err)
	}
	return refundsFromRows(rows), int(total), nil
}
