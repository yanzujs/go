package category

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"gindemo/internal/category/categorydb"
	"gindemo/internal/platform/db"
	"gindemo/internal/platform/sqlutil"
)

// Repo 只负责数据库访问：执行 sqlc 生成的查询并把数据库错误翻译成领域错误。
type Repo struct {
	q *categorydb.Queries
}

func NewRepo(q db.Querier) *Repo {
	return &Repo{q: categorydb.New(q)}
}

func categoryFromRow(c categorydb.Category) *Category {
	return &Category{
		ID:        c.ID,
		Name:      c.Name,
		Version:   c.Version,
		CreatedAt: c.CreatedAt,
		UpdatedAt: c.UpdatedAt,
	}
}

func categoriesFromRows(rows []categorydb.Category) []Category {
	categories := make([]Category, 0, len(rows))
	for _, row := range rows {
		categories = append(categories, *categoryFromRow(row))
	}
	return categories
}

func (r *Repo) List(ctx context.Context, f ListFilter) ([]Category, int, error) {
	pattern := sqlutil.LikePattern(f.Query)

	total, err := r.q.CountCategories(ctx, pattern)
	if err != nil {
		return nil, 0, fmt.Errorf("统计分类总数: %w", err)
	}

	sortBy, sortDir := f.SortBy, f.Order
	if sortBy == "" {
		sortBy = "id"
	}
	if sortDir == "" {
		sortDir = "asc"
	}
	rows, err := r.q.ListCategories(ctx, categorydb.ListCategoriesParams{
		Pattern: pattern,
		SortBy:  sortBy,
		SortDir: sortDir,
		Limit:   int64(f.Limit),
		Offset:  int64(f.Offset),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("查询分类列表: %w", err)
	}
	return categoriesFromRows(rows), int(total), nil
}

func (r *Repo) Get(ctx context.Context, id int64) (*Category, error) {
	row, err := r.q.GetCategory(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询分类 %d: %w", id, err)
	}
	return categoryFromRow(row), nil
}

func (r *Repo) Create(ctx context.Context, name string) (*Category, error) {
	row, err := r.q.CreateCategory(ctx, name)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, invalid("name", "分类名称已存在")
		}
		return nil, fmt.Errorf("创建分类: %w", err)
	}
	return categoryFromRow(row), nil
}

// Update 用 version 做乐观锁：只更新客户端看到的那个版本对应的行。
func (r *Repo) Update(ctx context.Context, id int64, name string, version int64) (*Category, error) {
	row, err := r.q.UpdateCategory(ctx, categorydb.UpdateCategoryParams{
		Name:    name,
		ID:      id,
		Version: version,
	})
	if err == nil {
		return categoryFromRow(row), nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return nil, invalid("name", "分类名称已存在")
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("更新分类 %d: %w", id, err)
	}

	current, err := r.q.GetCategoryVersion(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询分类 %d 的版本: %w", id, err)
	}
	return nil, &ConflictError{CurrentVersion: current}
}

func (r *Repo) Delete(ctx context.Context, id int64) error {
	n, err := r.q.DeleteCategory(ctx, id)
	if err != nil {
		// 分类下还有商品时外键会阻止删除：返回 409 的业务冲突，不是 500。
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return fmt.Errorf("%w: 该分类下还有商品，不能删除", ErrInUse)
		}
		return fmt.Errorf("删除分类 %d: %w", id, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
