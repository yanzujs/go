package category

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"gindemo/internal/platform/sqlutil"
)

// Repo 只负责数据库访问：所有 CRUD 都通过 GORM 完成，并把数据库错误翻译成领域错误。
type Repo struct {
	db *gorm.DB
}

func NewRepo(db *gorm.DB) *Repo {
	return &Repo{db: db}
}

// TableName 让 GORM 把领域模型 Category 直接映射到 categories 表。
func (Category) TableName() string { return "categories" }

func (r *Repo) List(ctx context.Context, f ListFilter) ([]Category, int, error) {
	pattern := sqlutil.LikePattern(f.Query)
	base := func() *gorm.DB {
		return r.db.WithContext(ctx).Model(&Category{}).Where("name ILIKE ? ESCAPE '\\'", pattern)
	}

	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("统计分类总数: %w", err)
	}

	sortBy, sortDir := f.SortBy, f.Order
	if sortBy == "" {
		sortBy = "id"
	}
	if sortDir == "" {
		sortDir = "asc"
	}
	var categories []Category
	if err := base().Order(sortBy + " " + sortDir).Limit(f.Limit).Offset(f.Offset).Find(&categories).Error; err != nil {
		return nil, 0, fmt.Errorf("查询分类列表: %w", err)
	}
	if categories == nil {
		categories = []Category{}
	}
	return categories, int(total), nil
}

func (r *Repo) Get(ctx context.Context, id int64) (*Category, error) {
	var c Category
	err := r.db.WithContext(ctx).First(&c, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询分类 %d: %w", id, err)
	}
	return &c, nil
}

func (r *Repo) Create(ctx context.Context, name string) (*Category, error) {
	c := Category{Name: name, Version: 1}
	if err := r.db.WithContext(ctx).Create(&c).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return nil, invalid("name", "分类名称已存在")
		}
		return nil, fmt.Errorf("创建分类: %w", err)
	}
	return &c, nil
}

// Update 用 version 做乐观锁：WHERE id = ? AND version = ? 的条件更新是原子操作。
func (r *Repo) Update(ctx context.Context, id int64, name string, version int64) (*Category, error) {
	var out Category
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&Category{}).Where("id = ? AND version = ?", id, version).Updates(map[string]any{
			"name":       name,
			"version":    gorm.Expr("version + 1"),
			"updated_at": gorm.Expr("now()"),
		})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			var cur Category
			if err := tx.Select("version").First(&cur, id).Error; err != nil {
				return err
			}
			return &ConflictError{CurrentVersion: cur.Version}
		}
		return tx.First(&out, id).Error
	})
	if err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return nil, invalid("name", "分类名称已存在")
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		if errors.Is(err, ErrConflict) {
			return nil, err
		}
		return nil, fmt.Errorf("更新分类 %d: %w", id, err)
	}
	return &out, nil
}

func (r *Repo) Delete(ctx context.Context, id int64) error {
	res := r.db.WithContext(ctx).Delete(&Category{}, id)
	if res.Error != nil {
		if errors.Is(res.Error, gorm.ErrForeignKeyViolated) {
			return fmt.Errorf("%w: 该分类下还有商品，不能删除", ErrInUse)
		}
		return fmt.Errorf("删除分类 %d: %w", id, res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
