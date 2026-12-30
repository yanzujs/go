package product

import (
	"context"
	"errors"
	"fmt"
	"math"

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

// TableName 让 GORM 把领域模型 Product 直接映射到 products 表。
func (Product) TableName() string { return "products" }

// UpdateInput 用指针表达"这个字段没传"。nil 表示保留原值。
// CategoryID 特殊：nil = 保留；0 = 清空为未分类；正数 = 归到该分类。
type UpdateInput struct {
	Name       *string
	PriceCents *int64
	Stock      *int
	Status     *string
	CategoryID *int64
	Version    int64
}

func (r *Repo) List(ctx context.Context, f ListFilter) ([]Product, int, error) {
	pattern := sqlutil.LikePattern(f.Query)
	base := func() *gorm.DB {
		q := r.db.WithContext(ctx).Model(&Product{}).Where("name ILIKE ? ESCAPE '\\'", pattern)
		if f.CategoryID > 0 {
			q = q.Where("category_id = ?", f.CategoryID)
		}
		return q
	}

	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("统计商品总数: %w", err)
	}

	sortBy, sortDir := f.SortBy, f.Order
	if sortBy == "" {
		sortBy = "id"
	}
	if sortDir == "" {
		sortDir = "asc"
	}
	var products []Product
	if err := base().Order(sortBy + " " + sortDir).Limit(f.Limit).Offset(f.Offset).Find(&products).Error; err != nil {
		return nil, 0, fmt.Errorf("查询商品列表: %w", err)
	}
	if products == nil {
		products = []Product{}
	}
	return products, int(total), nil
}

func (r *Repo) Get(ctx context.Context, id int64) (*Product, error) {
	var p Product
	err := r.db.WithContext(ctx).First(&p, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询商品 %d: %w", id, err)
	}
	return &p, nil
}

func (r *Repo) Create(ctx context.Context, name string, priceCents int64, stock int, categoryID *int64) (*Product, error) {
	p := Product{
		Name:       name,
		PriceCents: priceCents,
		Stock:      stock,
		Status:     StatusOnSale,
		CategoryID: categoryID,
		Version:    1,
	}
	if err := r.db.WithContext(ctx).Create(&p).Error; err != nil {
		if errors.Is(err, gorm.ErrForeignKeyViolated) {
			return nil, invalid("category_id", "分类不存在")
		}
		return nil, fmt.Errorf("创建商品: %w", err)
	}
	return &p, nil
}

// Update 只更新客户端显式传了的字段，并用 version 做乐观锁。
func (r *Repo) Update(ctx context.Context, id int64, in UpdateInput) (*Product, error) {
	updates := map[string]any{}
	if in.Name != nil {
		updates["name"] = *in.Name
	}
	if in.PriceCents != nil {
		updates["price_cents"] = *in.PriceCents
	}
	if in.Stock != nil {
		if *in.Stock > math.MaxInt32 {
			return nil, invalid("stock", "stock 超出范围")
		}
		updates["stock"] = *in.Stock
	}
	if in.Status != nil {
		updates["status"] = *in.Status
	}
	if in.CategoryID != nil {
		if *in.CategoryID == 0 {
			updates["category_id"] = nil
		} else {
			updates["category_id"] = *in.CategoryID
		}
	}
	updates["version"] = gorm.Expr("version + 1")
	updates["updated_at"] = gorm.Expr("now()")

	var out Product
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&Product{}).Where("id = ? AND version = ?", id, in.Version).Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			var cur Product
			if err := tx.Select("version").First(&cur, id).Error; err != nil {
				return err
			}
			return &ConflictError{CurrentVersion: cur.Version}
		}
		return tx.First(&out, id).Error
	})
	if err != nil {
		if errors.Is(err, gorm.ErrForeignKeyViolated) {
			return nil, invalid("category_id", "分类不存在")
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		if errors.Is(err, ErrConflict) {
			return nil, err
		}
		return nil, fmt.Errorf("更新商品 %d: %w", id, err)
	}
	return &out, nil
}

func (r *Repo) Delete(ctx context.Context, id int64) error {
	res := r.db.WithContext(ctx).Delete(&Product{}, id)
	if res.Error != nil {
		if errors.Is(res.Error, gorm.ErrForeignKeyViolated) {
			return fmt.Errorf("%w: 该商品已出现在订单中，不能删除，可改为下架", ErrInUse)
		}
		return fmt.Errorf("删除商品 %d: %w", id, res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// DecreaseStock 原子地扣库存：条件写在 WHERE 里，不需要先查再改。
// 只有"上架中且库存足够"的商品才会被扣，并发下也不会超卖。
// 调用方通常在一个事务里连着下多件商品，所以这里不再额外开事务。
func (r *Repo) DecreaseStock(ctx context.Context, id int64, qty int) (*Product, error) {
	if qty <= 0 {
		return nil, invalid("quantity", "quantity 必须大于 0")
	}

	var out Product
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&Product{}).
			Where("id = ? AND status = ? AND stock >= ?", id, StatusOnSale, qty).
			Updates(map[string]any{
				"stock":      gorm.Expr("stock - ?", qty),
				"version":    gorm.Expr("version + 1"),
				"updated_at": gorm.Expr("now()"),
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			// 没更新到行：区分"不存在 / 已下架 / 库存不足"，给调用方能映射成 4xx 的领域错误。
			var info Product
			err := tx.Select("name", "status", "stock").First(&info, id).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
			switch {
			case info.Status != StatusOnSale:
				return fmt.Errorf("%w: %s", ErrOffShelf, info.Name)
			case info.Stock < qty:
				return fmt.Errorf("%w: %s（剩余 %d，需要 %d）", ErrInsufficientStock, info.Name, info.Stock, qty)
			default:
				return fmt.Errorf("扣减商品 %d 库存失败", id)
			}
		}
		return tx.First(&out, id).Error
	})
	if err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrOffShelf) || errors.Is(err, ErrInsufficientStock) {
			return nil, err
		}
		return nil, fmt.Errorf("扣减商品 %d 库存: %w", id, err)
	}
	return &out, nil
}

// IncreaseStock 把库存加回去，取消订单 / 退款通过时用。
// 故意不检查 status：商品下架了也得还库存，否则这部分数量就凭空消失了。
func (r *Repo) IncreaseStock(ctx context.Context, id int64, qty int) error {
	if qty <= 0 {
		return invalid("quantity", "quantity 必须大于 0")
	}

	res := r.db.WithContext(ctx).Model(&Product{}).Where("id = ?", id).Updates(map[string]any{
		"stock":      gorm.Expr("stock + ?", qty),
		"version":    gorm.Expr("version + 1"),
		"updated_at": gorm.Expr("now()"),
	})
	if res.Error != nil {
		return fmt.Errorf("回补商品 %d 库存: %w", id, res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
