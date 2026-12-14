package product

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"gindemo/internal/platform/db"
	"gindemo/internal/platform/sqlutil"
)

const (
	productColumns = `id, name, price_cents, stock, status, version, created_at, updated_at`
	insertProduct  = `INSERT INTO products (name, price_cents, stock) VALUES ($1, $2, $3) RETURNING ` + productColumns
)

// Repo 只负责和数据库打交道：拼 SQL、扫描结果。它不认识 HTTP。
// 持有 Querier 而不是 *pgxpool.Pool，是为了能被放进别人的事务里执行。
type Repo struct {
	q db.Querier
}

func NewRepo(q db.Querier) *Repo {
	return &Repo{q: q}
}

// orderClause 只接受白名单里的列和方向，绝不把用户输入直接拼进 SQL。
func orderClause(sortBy, order string) string {
	col := "id"
	switch sortBy {
	case "name", "price_cents", "stock", "status", "created_at", "updated_at":
		col = sortBy
	}

	dir := "ASC"
	if strings.EqualFold(order, "desc") {
		dir = "DESC"
	}
	return col + " " + dir
}

// UpdateInput 用指针表达"这个字段没传"。
// nil 会以 SQL NULL 传给 COALESCE，等于保留原值。
type UpdateInput struct {
	Name       *string
	PriceCents *int64
	Stock      *int
	Status     *string
	Version    int64
}

func (r *Repo) List(ctx context.Context, f ListFilter) ([]Product, int, error) {
	pattern := sqlutil.LikePattern(f.Query)

	var total int
	if err := r.q.QueryRow(ctx,
		`SELECT COUNT(*) FROM products WHERE name ILIKE $1 ESCAPE '\'`, pattern,
	).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("统计商品总数: %w", err)
	}

	query := `SELECT ` + productColumns + ` FROM products WHERE name ILIKE $1 ESCAPE '\' ORDER BY ` +
		orderClause(f.SortBy, f.Order) + ` LIMIT $2 OFFSET $3`
	rows, err := r.q.Query(ctx, query, pattern, f.Limit, f.Offset)
	if err != nil {
		return nil, 0, fmt.Errorf("查询商品列表: %w", err)
	}
	defer rows.Close()

	products := make([]Product, 0, f.Limit)
	for rows.Next() {
		var p Product
		if err := rows.Scan(&p.ID, &p.Name, &p.PriceCents, &p.Stock, &p.Status, &p.Version, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, 0, fmt.Errorf("扫描商品行: %w", err)
		}
		products = append(products, p)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("遍历商品行: %w", err)
	}
	return products, total, nil
}

func (r *Repo) Get(ctx context.Context, id int64) (*Product, error) {
	var p Product
	err := r.q.QueryRow(ctx,
		`SELECT `+productColumns+` FROM products WHERE id = $1`, id,
	).Scan(&p.ID, &p.Name, &p.PriceCents, &p.Stock, &p.Status, &p.Version, &p.CreatedAt, &p.UpdatedAt)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询商品 %d: %w", id, err)
	}
	return &p, nil
}

func (r *Repo) Create(ctx context.Context, name string, priceCents int64, stock int) (*Product, error) {
	var p Product
	err := r.q.QueryRow(ctx, insertProduct, name, priceCents, stock).
		Scan(&p.ID, &p.Name, &p.PriceCents, &p.Stock, &p.Status, &p.Version, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("创建商品: %w", err)
	}
	return &p, nil
}

// Update 只更新客户端显式传了的字段，并用 version 做乐观锁。
func (r *Repo) Update(ctx context.Context, id int64, in UpdateInput) (*Product, error) {
	var p Product
	err := r.q.QueryRow(ctx,
		`UPDATE products SET
			name        = COALESCE($1, name),
			price_cents = COALESCE($2, price_cents),
			stock       = COALESCE($3, stock),
			status      = COALESCE($4, status),
			version     = version + 1,
			updated_at  = now()
		 WHERE id = $5 AND version = $6
		 RETURNING `+productColumns,
		in.Name, in.PriceCents, in.Stock, in.Status, id, in.Version,
	).Scan(&p.ID, &p.Name, &p.PriceCents, &p.Stock, &p.Status, &p.Version, &p.CreatedAt, &p.UpdatedAt)

	if err == nil {
		return &p, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("更新商品 %d: %w", id, err)
	}

	// 没更新到行：可能是商品不存在，也可能是版本过期，再查一次区分。
	var current int64
	err = r.q.QueryRow(ctx, `SELECT version FROM products WHERE id = $1`, id).Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询商品 %d 的版本: %w", id, err)
	}
	return nil, &ConflictError{CurrentVersion: current}
}

func (r *Repo) Delete(ctx context.Context, id int64) error {
	tag, err := r.q.Exec(ctx, `DELETE FROM products WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("删除商品 %d: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DecreaseStock 原子地扣库存：条件写在 WHERE 里，不需要先查再改。
// 只有"上架中且库存足够"的商品才会被扣，并发下也不会超卖。
// 调用方通常是在一个事务里连着下多件商品，所以这里不做事务控制。
func (r *Repo) DecreaseStock(ctx context.Context, id int64, qty int) (*Product, error) {
	if qty <= 0 {
		return nil, invalid("quantity", "quantity 必须大于 0")
	}

	var p Product
	err := r.q.QueryRow(ctx,
		`UPDATE products
		 SET stock = stock - $1, version = version + 1, updated_at = now()
		 WHERE id = $2 AND status = 'on_sale' AND stock >= $1
		 RETURNING `+productColumns,
		qty, id,
	).Scan(&p.ID, &p.Name, &p.PriceCents, &p.Stock, &p.Status, &p.Version, &p.CreatedAt, &p.UpdatedAt)

	if err == nil {
		return &p, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("扣减商品 %d 库存: %w", id, err)
	}

	// 没更新到行：区分"不存在 / 已下架 / 库存不足"，给调用方一个能映射成 4xx 的领域错误。
	var name, status string
	var stock int
	err = r.q.QueryRow(ctx,
		`SELECT name, status, stock FROM products WHERE id = $1`, id,
	).Scan(&name, &status, &stock)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询商品 %d 状态: %w", id, err)
	}

	switch {
	case status != StatusOnSale:
		return nil, fmt.Errorf("%w: %s", ErrOffShelf, name)
	case stock < qty:
		return nil, fmt.Errorf("%w: %s（剩余 %d，需要 %d）", ErrInsufficientStock, name, stock, qty)
	default:
		return nil, fmt.Errorf("扣减商品 %d 库存失败", id)
	}
}

// IncreaseStock 把库存加回去，取消订单时用。
// 故意不检查 status：商品下架了也得还库存，否则这部分数量就凭空消失了。
// 和 DecreaseStock 一样只做一条原子 UPDATE，事务由调用方掌握。
func (r *Repo) IncreaseStock(ctx context.Context, id int64, qty int) error {
	if qty <= 0 {
		return invalid("quantity", "quantity 必须大于 0")
	}

	tag, err := r.q.Exec(ctx,
		`UPDATE products
		 SET stock = stock + $1, version = version + 1, updated_at = now()
		 WHERE id = $2`,
		qty, id,
	)
	if err != nil {
		return fmt.Errorf("回补商品 %d 库存: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
