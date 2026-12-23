package product

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"gindemo/internal/platform/db"
	"gindemo/internal/platform/sqlutil"
	"gindemo/internal/product/productdb"
)

// Repo 只负责和数据库打交道：执行 sqlc 生成的查询、把行模型转成领域模型、
// 翻译领域错误。SQL 全部在 internal/product/queries.sql 里。
//
// Repo 持有由 DBTX 构造的 Queries，所以既能放在连接池上，也能放进别人的事务里执行。
type Repo struct {
	q *productdb.Queries
}

func NewRepo(q db.Querier) *Repo {
	return &Repo{q: productdb.New(q)}
}

// UpdateInput 用指针表达"这个字段没传"。
// nil 会以 SQL NULL 传给 COALESCE，等于保留原值。
// CategoryID 特殊：nil = 保留；0 = 清空为未分类；正数 = 归到该分类。
type UpdateInput struct {
	Name       *string
	PriceCents *int64
	Stock      *int
	Status     *string
	CategoryID *int64
	Version    int64
}

func productFromRow(p productdb.Product) *Product {
	return &Product{
		ID:         p.ID,
		Name:       p.Name,
		PriceCents: p.PriceCents,
		Stock:      p.Stock,
		Status:     p.Status,
		CategoryID: p.CategoryID,
		Version:    p.Version,
		CreatedAt:  p.CreatedAt,
		UpdatedAt:  p.UpdatedAt,
	}
}

func productsFromRows(rows []productdb.Product) []Product {
	products := make([]Product, 0, len(rows))
	for _, row := range rows {
		products = append(products, *productFromRow(row))
	}
	return products
}

func (r *Repo) List(ctx context.Context, f ListFilter) ([]Product, int, error) {
	pattern := sqlutil.LikePattern(f.Query)

	total, err := r.q.CountProducts(ctx, productdb.CountProductsParams{
		Pattern:    pattern,
		CategoryID: f.CategoryID,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("统计商品总数: %w", err)
	}

	sortBy, sortDir := f.SortBy, f.Order
	if sortBy == "" {
		sortBy = "id"
	}
	if sortDir == "" {
		sortDir = "asc"
	}
	rows, err := r.q.ListProducts(ctx, productdb.ListProductsParams{
		Pattern:    pattern,
		CategoryID: f.CategoryID,
		SortBy:     sortBy,
		SortDir:    sortDir,
		Limit:      int64(f.Limit),
		Offset:     int64(f.Offset),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("查询商品列表: %w", err)
	}
	return productsFromRows(rows), int(total), nil
}

func (r *Repo) Get(ctx context.Context, id int64) (*Product, error) {
	row, err := r.q.GetProduct(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询商品 %d: %w", id, err)
	}
	return productFromRow(row), nil
}

func (r *Repo) Create(ctx context.Context, name string, priceCents int64, stock int, categoryID *int64) (*Product, error) {
	row, err := r.q.CreateProduct(ctx, productdb.CreateProductParams{
		Name:       name,
		PriceCents: priceCents,
		Stock:      stock,
		CategoryID: categoryID,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return nil, invalid("category_id", "分类不存在")
		}
		return nil, fmt.Errorf("创建商品: %w", err)
	}
	return productFromRow(row), nil
}

// Update 只更新客户端显式传了的字段，并用 version 做乐观锁。
func (r *Repo) Update(ctx context.Context, id int64, in UpdateInput) (*Product, error) {
	// -1 是 SQL 里的"保留原分类"哨兵；0 清空为 NULL；正数归到该分类。
	categoryID := int64(-1)
	if in.CategoryID != nil {
		categoryID = *in.CategoryID
	}
	params := productdb.UpdateProductParams{
		Name:       in.Name,
		PriceCents: in.PriceCents,
		Status:     in.Status,
		CategoryID: categoryID,
		ID:         id,
		Version:    in.Version,
	}
	if in.Stock != nil {
		// 数据库的 stock 是 INT4，sqlc 为可空参数生成的是 *int32。
		// 先做范围检查再转换，避免 int 被悄悄截断。
		if *in.Stock > math.MaxInt32 {
			return nil, invalid("stock", "stock 超出范围")
		}
		stock := int32(*in.Stock)
		params.Stock = &stock
	}

	row, err := r.q.UpdateProduct(ctx, params)
	if err == nil {
		return productFromRow(row), nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return nil, invalid("category_id", "分类不存在")
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("更新商品 %d: %w", id, err)
	}

	// 没更新到行：可能是商品不存在，也可能是版本过期，再查一次区分。
	current, err := r.q.GetProductVersion(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询商品 %d 的版本: %w", id, err)
	}
	return nil, &ConflictError{CurrentVersion: current}
}

func (r *Repo) Delete(ctx context.Context, id int64) error {
	n, err := r.q.DeleteProduct(ctx, id)
	if err != nil {
		// 商品已经出现在订单明细里时外键会阻止删除。
		// 这是业务冲突（409），可改用下架；不要把它当成 500 漏给客户端。
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return fmt.Errorf("%w: 该商品已出现在订单中，不能删除，可改为下架", ErrInUse)
		}
		return fmt.Errorf("删除商品 %d: %w", id, err)
	}
	if n == 0 {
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

	row, err := r.q.DecreaseStock(ctx, productdb.DecreaseStockParams{Qty: qty, ID: id})
	if err == nil {
		return productFromRow(row), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("扣减商品 %d 库存: %w", id, err)
	}

	// 没更新到行：区分"不存在 / 已下架 / 库存不足"，给调用方一个能映射成 4xx 的领域错误。
	info, err := r.q.GetProductStockInfo(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询商品 %d 状态: %w", id, err)
	}

	switch {
	case info.Status != StatusOnSale:
		return nil, fmt.Errorf("%w: %s", ErrOffShelf, info.Name)
	case info.Stock < qty:
		return nil, fmt.Errorf("%w: %s（剩余 %d，需要 %d）", ErrInsufficientStock, info.Name, info.Stock, qty)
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

	n, err := r.q.IncreaseStock(ctx, productdb.IncreaseStockParams{Qty: qty, ID: id})
	if err != nil {
		return fmt.Errorf("回补商品 %d 库存: %w", id, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
