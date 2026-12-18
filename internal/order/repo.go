package order

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"gindemo/internal/order/orderdb"
	"gindemo/internal/platform/db"
)

// Repo 只负责和数据库打交道：执行 sqlc 生成的查询、把行模型转成领域模型、
// 翻译领域错误。SQL 全部在 internal/order/queries.sql 里。
//
// Repo 持有由 DBTX 构造的 Queries：放在池上可以读订单，放进事务里可以
// "扣库存 + 建订单"一起提交。
type Repo struct {
	q *orderdb.Queries
}

func NewRepo(q db.Querier) *Repo {
	return &Repo{q: orderdb.New(q)}
}

func orderFromRow(o orderdb.Order) *Order {
	return &Order{
		ID:         o.ID,
		UserID:     o.UserID,
		TotalCents: o.TotalCents,
		Status:     o.Status,
		CreatedAt:  o.CreatedAt,
		UpdatedAt:  o.UpdatedAt,
	}
}

func ordersFromRows(rows []orderdb.Order) []Order {
	orders := make([]Order, 0, len(rows))
	for _, row := range rows {
		orders = append(orders, *orderFromRow(row))
	}
	return orders
}

func itemsFromRows(rows []orderdb.GetOrderItemsRow) []Item {
	items := make([]Item, 0, len(rows))
	for _, row := range rows {
		items = append(items, Item{
			ProductID:      row.ProductID,
			ProductName:    row.ProductName,
			UnitPriceCents: row.UnitPriceCents,
			Quantity:       row.Quantity,
		})
	}
	return items
}

// Create 写入订单头和明细。它假定调用方已经把它放进事务里：
// 这里如果写明细失败，错误会向上抛，由外层 InTx 统一回滚。
//
// idempotencyKey 为空表示不做幂等；非空时靠唯一索引去重：
// ON CONFLICT DO NOTHING 不会写第二张单，RETURNING 也就没有行，
// 于是返回 errDuplicateKey 让事务回滚——刚扣掉的库存会跟着退回去。
func (r *Repo) Create(ctx context.Context, userID int64, items []Item, idempotencyKey string) (*Order, error) {
	var total int64
	for _, it := range items {
		total += it.UnitPriceCents * int64(it.Quantity)
	}

	// 空串要传 NULL，否则所有"不带幂等键"的订单会互相冲突。
	var key *string
	if idempotencyKey != "" {
		key = &idempotencyKey
	}

	row, err := r.q.CreateOrder(ctx, orderdb.CreateOrderParams{
		UserID:         userID,
		TotalCents:     total,
		IdempotencyKey: key,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errDuplicateKey
	}
	if err != nil {
		// 外键失败说明 user_id 不存在，翻译成字段校验错误，让 handler 回 400。
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return nil, invalid("user_id", "用户不存在")
		}
		return nil, fmt.Errorf("创建订单: %w", err)
	}

	o := orderFromRow(row)
	for _, it := range items {
		if err := r.q.InsertOrderItem(ctx, orderdb.InsertOrderItemParams{
			OrderID:        o.ID,
			ProductID:      it.ProductID,
			ProductName:    it.ProductName,
			UnitPriceCents: it.UnitPriceCents,
			Quantity:       it.Quantity,
		}); err != nil {
			return nil, fmt.Errorf("写入订单明细: %w", err)
		}
	}

	o.Items = items
	return o, nil
}

func (r *Repo) Get(ctx context.Context, id int64) (*Order, error) {
	row, err := r.q.GetOrder(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询订单 %d: %w", id, err)
	}

	itemRows, err := r.q.GetOrderItems(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("查询订单 %d 明细: %w", id, err)
	}

	o := orderFromRow(row)
	o.Items = itemsFromRows(itemRows)
	return o, nil
}

// GetByIdempotencyKey 按"用户 + 幂等键"找已经下过的单。
// 返回 ErrNotFound 表示这个键还没用过，可以放心下单。
func (r *Repo) GetByIdempotencyKey(ctx context.Context, userID int64, key string) (*Order, error) {
	id, err := r.q.GetOrderIDByIdempotencyKey(ctx, orderdb.GetOrderIDByIdempotencyKeyParams{
		UserID:         userID,
		IdempotencyKey: key,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("按幂等键查询订单: %w", err)
	}
	return r.Get(ctx, id)
}

// UpdateStatus 是条件更新：只有当前状态等于 from 才会改，把校验和写入合成一条原子语句。
// 0 行时再查一次，区分"订单不存在"(404) 和"状态已经变了"(409)。
func (r *Repo) UpdateStatus(ctx context.Context, id int64, from, to string) (*Order, error) {
	row, err := r.q.UpdateOrderStatus(ctx, orderdb.UpdateOrderStatusParams{
		Status:     to,
		ID:         id,
		FromStatus: from,
	})
	if err == nil {
		return orderFromRow(row), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("更新订单 %d 状态: %w", id, err)
	}

	current, err := r.q.GetOrderStatus(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询订单 %d 状态: %w", id, err)
	}
	return nil, &StatusConflictError{Current: current}
}

// List 返回订单头，不带明细（列表页通常不需要每单的明细）。
func (r *Repo) List(ctx context.Context, f ListFilter) ([]Order, int, error) {
	total, err := r.q.CountOrders(ctx, f.UserID)
	if err != nil {
		return nil, 0, fmt.Errorf("统计订单总数: %w", err)
	}

	sortBy, sortDir := f.SortBy, f.Order
	if sortBy == "" {
		sortBy = "id"
	}
	if sortDir == "" {
		sortDir = "asc"
	}
	rows, err := r.q.ListOrders(ctx, orderdb.ListOrdersParams{
		UserID:  f.UserID,
		SortBy:  sortBy,
		SortDir: sortDir,
		Limit:   int64(f.Limit),
		Offset:  int64(f.Offset),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("查询订单列表: %w", err)
	}
	return ordersFromRows(rows), int(total), nil
}
