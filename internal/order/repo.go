package order

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"gindemo/internal/platform/db"
)

const orderColumns = `id, user_id, total_cents, status, created_at, updated_at`

// Repo 持有 Querier：放在池上可以读订单，放进事务里可以"扣库存 + 建订单"一起提交。
type Repo struct {
	q db.Querier
}

func NewRepo(q db.Querier) *Repo {
	return &Repo{q: q}
}

func orderClause(sortBy, order string) string {
	col := "id"
	switch sortBy {
	case "total_cents", "status", "created_at", "updated_at":
		col = sortBy
	}

	dir := "ASC"
	if strings.EqualFold(order, "desc") {
		dir = "DESC"
	}
	return col + " " + dir
}

// Create 写入订单头和明细。它假定调用方已经把它放进事务里：
// 这里如果写明细失败，错误会向上抛，由外层 InTx 统一回滚。
func (r *Repo) Create(ctx context.Context, userID int64, items []Item) (*Order, error) {
	var total int64
	for _, it := range items {
		total += it.UnitPriceCents * int64(it.Quantity)
	}

	var o Order
	err := r.q.QueryRow(ctx,
		`INSERT INTO orders (user_id, total_cents) VALUES ($1, $2)
		 RETURNING `+orderColumns,
		userID, total,
	).Scan(&o.ID, &o.UserID, &o.TotalCents, &o.Status, &o.CreatedAt, &o.UpdatedAt)
	if err != nil {
		// 外键失败说明 user_id 不存在，翻译成字段校验错误，让 handler 回 400。
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return nil, invalid("user_id", "用户不存在")
		}
		return nil, fmt.Errorf("创建订单: %w", err)
	}

	for _, it := range items {
		if _, err := r.q.Exec(ctx,
			`INSERT INTO order_items (order_id, product_id, product_name, unit_price_cents, quantity)
			 VALUES ($1, $2, $3, $4, $5)`,
			o.ID, it.ProductID, it.ProductName, it.UnitPriceCents, it.Quantity,
		); err != nil {
			return nil, fmt.Errorf("写入订单明细: %w", err)
		}
	}

	o.Items = items
	return &o, nil
}

func (r *Repo) Get(ctx context.Context, id int64) (*Order, error) {
	var o Order
	err := r.q.QueryRow(ctx,
		`SELECT `+orderColumns+` FROM orders WHERE id = $1`, id,
	).Scan(&o.ID, &o.UserID, &o.TotalCents, &o.Status, &o.CreatedAt, &o.UpdatedAt)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询订单 %d: %w", id, err)
	}

	rows, err := r.q.Query(ctx,
		`SELECT product_id, product_name, unit_price_cents, quantity
		 FROM order_items WHERE order_id = $1 ORDER BY id`, id)
	if err != nil {
		return nil, fmt.Errorf("查询订单 %d 明细: %w", id, err)
	}
	defer rows.Close()

	items := make([]Item, 0, 4)
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ProductID, &it.ProductName, &it.UnitPriceCents, &it.Quantity); err != nil {
			return nil, fmt.Errorf("扫描订单明细: %w", err)
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历订单明细: %w", err)
	}

	o.Items = items
	return &o, nil
}

// List 返回订单头，不带明细（列表页通常不需要每单的明细）。
func (r *Repo) List(ctx context.Context, f ListFilter) ([]Order, int, error) {
	var total int
	if err := r.q.QueryRow(ctx,
		`SELECT COUNT(*) FROM orders WHERE ($1 = 0 OR user_id = $1)`, f.UserID,
	).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("统计订单总数: %w", err)
	}

	query := `SELECT ` + orderColumns + ` FROM orders WHERE ($1 = 0 OR user_id = $1) ORDER BY ` +
		orderClause(f.SortBy, f.Order) + ` LIMIT $2 OFFSET $3`
	rows, err := r.q.Query(ctx, query, f.UserID, f.Limit, f.Offset)
	if err != nil {
		return nil, 0, fmt.Errorf("查询订单列表: %w", err)
	}
	defer rows.Close()

	orders := make([]Order, 0, f.Limit)
	for rows.Next() {
		var o Order
		if err := rows.Scan(&o.ID, &o.UserID, &o.TotalCents, &o.Status, &o.CreatedAt, &o.UpdatedAt); err != nil {
			return nil, 0, fmt.Errorf("扫描订单行: %w", err)
		}
		orders = append(orders, o)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("遍历订单行: %w", err)
	}
	return orders, total, nil
}
