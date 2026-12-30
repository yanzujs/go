package review

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"gindemo/internal/order"
)

// reviewRow 是 product_reviews 表的 GORM 持久化模型。
type reviewRow struct {
	ID         int64
	OrderID    int64
	ProductID  int64
	UserID     int64
	Rating     int
	Content    string
	Status     string
	AdminReply string
	RepliedBy  *int64
	RepliedAt  *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (reviewRow) TableName() string { return "product_reviews" }

// reviewView 是 join 了商品名和买家显示名之后的行。
type reviewView struct {
	ID          int64
	OrderID     int64
	ProductID   int64
	ProductName string
	UserID      int64
	UserName    string
	Rating      int
	Content     string
	Status      string
	AdminReply  string
	RepliedBy   *int64
	RepliedAt   *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

const reviewViewColumns = "r.id, r.order_id, r.product_id, r.user_id, r.rating, r.content, r.status, " +
	"r.admin_reply, r.replied_by, r.replied_at, r.created_at, r.updated_at, " +
	"p.name AS product_name, u.name AS user_name"

// Repo 只负责数据库访问：所有读写都通过 GORM 完成，并把数据库错误翻译成领域错误。
type Repo struct {
	db *gorm.DB
}

func NewRepo(db *gorm.DB) *Repo {
	return &Repo{db: db}
}

func reviewFromRow(r reviewRow) *Review {
	return &Review{
		ID:         r.ID,
		OrderID:    r.OrderID,
		ProductID:  r.ProductID,
		UserID:     r.UserID,
		Rating:     r.Rating,
		Content:    r.Content,
		Status:     r.Status,
		AdminReply: r.AdminReply,
		RepliedBy:  r.RepliedBy,
		RepliedAt:  r.RepliedAt,
		CreatedAt:  r.CreatedAt,
		UpdatedAt:  r.UpdatedAt,
	}
}

func reviewFromView(v reviewView) *Review {
	return &Review{
		ID:          v.ID,
		OrderID:     v.OrderID,
		ProductID:   v.ProductID,
		ProductName: v.ProductName,
		UserID:      v.UserID,
		UserName:    v.UserName,
		Rating:      v.Rating,
		Content:     v.Content,
		Status:      v.Status,
		AdminReply:  v.AdminReply,
		RepliedBy:   v.RepliedBy,
		RepliedAt:   v.RepliedAt,
		CreatedAt:   v.CreatedAt,
		UpdatedAt:   v.UpdatedAt,
	}
}

func (r *Repo) Get(ctx context.Context, id int64) (*Review, error) {
	var v reviewView
	err := r.db.WithContext(ctx).Table("product_reviews AS r").
		Select(reviewViewColumns).
		Joins("JOIN products p ON p.id = r.product_id").
		Joins("JOIN users u ON u.id = r.user_id").
		Where("r.id = ?", id).
		Take(&v).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询评价 %d: %w", id, err)
	}
	return reviewFromView(v), nil
}

// Create 在一个事务里锁住订单行，再校验“订单已完成 + 商品属于该订单”后写入评价。
// 订单行锁让并发的退款审核（把订单改成 refunded）与提交评价串行化；
// 订单归属由 service 预先校验，同一订单同商品的重复评价由唯一约束兜底。
func (r *Repo) Create(ctx context.Context, orderID, productID int64, rating int, content string) (*Review, error) {
	var out reviewRow
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var o struct {
			ID     int64
			UserID int64
			Status string
		}
		err := tx.Table("orders").Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id, user_id, status").Where("id = ?", orderID).Take(&o).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if o.Status != order.StatusCompleted {
			return conflict("当前订单状态不能评价")
		}

		var n int64
		if err := tx.Table("order_items").Where("order_id = ? AND product_id = ?", orderID, productID).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			return invalid("product_id", "该商品不在这个订单中")
		}

		out = reviewRow{
			OrderID:   orderID,
			ProductID: productID,
			UserID:    o.UserID,
			Rating:    rating,
			Content:   content,
			Status:    StatusPublished,
		}
		return tx.Create(&out).Error
	})
	if err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return nil, conflict("该订单中的该商品已经评价过，不能重复评价")
		}
		if errors.Is(err, gorm.ErrForeignKeyViolated) {
			return nil, ErrNotFound
		}
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrStatusConflict) {
			return nil, err
		}
		return nil, fmt.Errorf("创建评价: %w", err)
	}
	return reviewFromRow(out), nil
}

// SetStatus 修改评价的展示状态（published / hidden）。返回 ErrNotFound 表示评价不存在。
func (r *Repo) SetStatus(ctx context.Context, id int64, status string) error {
	res := r.db.WithContext(ctx).Model(&reviewRow{}).Where("id = ?", id).Updates(map[string]any{
		"status":     status,
		"updated_at": gorm.Expr("now()"),
	})
	if res.Error != nil {
		return fmt.Errorf("更新评价 %d 状态: %w", id, res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// Reply 写入/更新管理员回复。replierID 小于 1 时 replied_by 记为 NULL。
func (r *Repo) Reply(ctx context.Context, id int64, reply string, replierID int64) error {
	var replier *int64
	if replierID > 0 {
		replier = &replierID
	}
	res := r.db.WithContext(ctx).Model(&reviewRow{}).Where("id = ?", id).Updates(map[string]any{
		"admin_reply": reply,
		"replied_by":  replier,
		"replied_at":  gorm.Expr("now()"),
		"updated_at":  gorm.Expr("now()"),
	})
	if res.Error != nil {
		return fmt.Errorf("回复评价 %d: %w", id, res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repo) List(ctx context.Context, f ListFilter) ([]Review, int, error) {
	base := func() *gorm.DB {
		q := r.db.WithContext(ctx).Table("product_reviews AS r").
			Joins("JOIN products p ON p.id = r.product_id").
			Joins("JOIN users u ON u.id = r.user_id")
		if f.UserID > 0 {
			q = q.Where("r.user_id = ?", f.UserID)
		}
		if f.ProductID > 0 {
			q = q.Where("r.product_id = ?", f.ProductID)
		}
		if f.OrderID > 0 {
			q = q.Where("r.order_id = ?", f.OrderID)
		}
		if f.Status != "" {
			q = q.Where("r.status = ?", f.Status)
		}
		if f.Rating > 0 {
			q = q.Where("r.rating = ?", f.Rating)
		}
		return q
	}

	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("统计评价总数: %w", err)
	}

	sortCol := "r.id"
	switch f.SortBy {
	case "rating":
		sortCol = "r.rating"
	case "created_at":
		sortCol = "r.created_at"
	case "updated_at":
		sortCol = "r.updated_at"
	}
	dir := "ASC"
	if strings.EqualFold(f.Order, "desc") {
		dir = "DESC"
	}

	var views []reviewView
	err := base().Select(reviewViewColumns).
		Order(sortCol + " " + dir + ", r.id ASC").
		Limit(f.Limit).Offset(f.Offset).
		Scan(&views).Error
	if err != nil {
		return nil, 0, fmt.Errorf("查询评价列表: %w", err)
	}
	reviews := make([]Review, 0, len(views))
	for _, v := range views {
		reviews = append(reviews, *reviewFromView(v))
	}
	return reviews, int(total), nil
}

// RatingSummary 只统计已发布的评价；没有评价时数量和平均分都是 0。
func (r *Repo) RatingSummary(ctx context.Context, productID int64) (int, float64, error) {
	var row struct {
		ReviewCount   int64
		AverageRating float64
	}
	err := r.db.WithContext(ctx).Table("product_reviews").
		Select("count(*)::bigint AS review_count, coalesce(round(avg(rating)::numeric, 1), 0)::float8 AS average_rating").
		Where("product_id = ? AND status = ?", productID, StatusPublished).
		Scan(&row).Error
	if err != nil {
		return 0, 0, fmt.Errorf("查询商品 %d 的评价汇总: %w", productID, err)
	}
	return int(row.ReviewCount), row.AverageRating, nil
}
