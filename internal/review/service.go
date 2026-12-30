package review

import (
	"context"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"

	"gindemo/internal/order"
	"gindemo/internal/platform/apperr"
	"gindemo/internal/product"
)

const (
	defaultLimit  = 20
	maxLimit      = 100
	maxContentLen = 500
	maxReplyLen   = 200
)

// Repoer 是 Service 需要的评价存储能力，定义在使用方。
type Repoer interface {
	List(ctx context.Context, f ListFilter) ([]Review, int, error)
	Get(ctx context.Context, id int64) (*Review, error)
	Create(ctx context.Context, orderID, productID int64, rating int, content string) (*Review, error)
	SetStatus(ctx context.Context, id int64, status string) error
	Reply(ctx context.Context, id int64, reply string, replierID int64) error
	RatingSummary(ctx context.Context, productID int64) (int, float64, error)
}

// OrderStore 是评价域对订单域的全部需求：提交评价前读订单校验归属、状态和商品明细。
type OrderStore interface {
	Get(ctx context.Context, id int64) (*order.Order, error)
}

// ProductStore 是评价域对商品域的全部需求：查看商品评价前确认商品存在。
type ProductStore interface {
	Get(ctx context.Context, id int64) (*product.Product, error)
}

type Service struct {
	reads    Repoer
	orders   OrderStore
	products ProductStore
}

func NewService(db *gorm.DB) *Service {
	return &Service{
		reads:    NewRepo(db),
		orders:   order.NewRepo(db),
		products: product.NewRepo(db),
	}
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
	if f.ProductID < 0 {
		return nil, invalid("product_id", "product_id 不能为负数")
	}
	if f.OrderID < 0 {
		return nil, invalid("order_id", "order_id 不能为负数")
	}
	if f.Rating < 0 || f.Rating > 5 {
		return nil, invalid("rating", "rating 必须是 0 到 5 之间的整数（0 表示不过滤）")
	}

	f.Status = strings.ToLower(strings.TrimSpace(f.Status))
	switch f.Status {
	case "", StatusPublished, StatusHidden:
	default:
		return nil, invalid("status", "status 只支持 published、hidden")
	}

	switch f.SortBy {
	case "":
		f.SortBy = "id"
	case "id", "rating", "created_at", "updated_at":
	default:
		return nil, invalid("sort", "sort 只支持 id、rating、created_at、updated_at")
	}

	switch strings.ToLower(f.Order) {
	case "":
		f.Order = "asc"
	case "asc", "desc":
		f.Order = strings.ToLower(f.Order)
	default:
		return nil, invalid("order", "order 只支持 asc、desc")
	}

	reviews, total, err := s.reads.List(ctx, f)
	if err != nil {
		return nil, err
	}
	return &Page{
		Data:   reviews,
		Count:  len(reviews),
		Total:  total,
		Limit:  f.Limit,
		Offset: f.Offset,
	}, nil
}

func (s *Service) Get(ctx context.Context, id int64) (*Review, error) {
	return s.reads.Get(ctx, id)
}

// ListByProduct 返回某个商品已发布的评价（按提交时间倒序，最新的在前）+ 评分汇总。
// 隐藏的评价不会出现在这里，也不计入平均分。
func (s *Service) ListByProduct(ctx context.Context, productID int64, limit, offset int) (*ProductPage, error) {
	if productID < 1 {
		return nil, invalid("product_id", "product_id 必须大于 0")
	}
	if limit == 0 {
		limit = defaultLimit
	}
	if limit < 1 || limit > maxLimit {
		return nil, invalid("limit", "limit 必须在 1 到 100 之间")
	}
	if offset < 0 {
		return nil, invalid("offset", "offset 不能为负数")
	}

	if _, err := s.products.Get(ctx, productID); err != nil {
		return nil, err
	}

	f := ListFilter{
		SortBy:    "id",
		Order:     "desc",
		Limit:     limit,
		Offset:    offset,
		ProductID: productID,
		Status:    StatusPublished,
	}
	reviews, total, err := s.reads.List(ctx, f)
	if err != nil {
		return nil, err
	}
	reviewCount, average, err := s.reads.RatingSummary(ctx, productID)
	if err != nil {
		return nil, err
	}
	return &ProductPage{
		Data:          reviews,
		Count:         len(reviews),
		Total:         total,
		Limit:         limit,
		Offset:        offset,
		AverageRating: average,
		ReviewCount:   reviewCount,
	}, nil
}

// Create 提交一条评价：只有订单买家本人、订单已完成、且商品在该订单明细里才行。
// 同一订单里的同一商品只能评价一次（数据库唯一约束兜底）。
func (s *Service) Create(ctx context.Context, in CreateInput) (*Review, error) {
	if in.OrderID < 1 {
		return nil, invalid("order_id", "order_id 必须大于 0")
	}
	if in.ProductID < 1 {
		return nil, invalid("product_id", "product_id 必须大于 0")
	}
	if in.Rating < 1 || in.Rating > 5 {
		return nil, invalid("rating", "rating 必须在 1 到 5 之间")
	}
	content := strings.TrimSpace(in.Content)
	if content == "" {
		return nil, invalid("content", "评价内容不能为空")
	}
	if utf8.RuneCountInString(content) > maxContentLen {
		return nil, invalid("content", "评价内容不能超过 500 个字符")
	}

	o, err := s.orders.Get(ctx, in.OrderID)
	if err != nil {
		return nil, err
	}
	if o.UserID != in.UserID {
		return nil, apperr.Forbidden("只能评价自己的订单")
	}
	if o.Status != order.StatusCompleted {
		return nil, conflict("只有已完成的订单才能评价")
	}

	found := false
	for _, it := range o.Items {
		if it.ProductID == in.ProductID {
			found = true
			break
		}
	}
	if !found {
		return nil, invalid("product_id", "该商品不在这个订单中")
	}

	created, err := s.reads.Create(ctx, in.OrderID, in.ProductID, in.Rating, content)
	if err != nil {
		return nil, err
	}
	// 再查一次带商品名/用户名的完整评价，返回给调用方。
	return s.reads.Get(ctx, created.ID)
}

// SetStatus 是管理员隐藏/恢复评价展示状态。
func (s *Service) SetStatus(ctx context.Context, id int64, status string) (*Review, error) {
	status = strings.ToLower(strings.TrimSpace(status))
	switch status {
	case StatusPublished, StatusHidden:
	default:
		return nil, invalid("status", "status 只支持 published、hidden")
	}
	if err := s.reads.SetStatus(ctx, id, status); err != nil {
		return nil, err
	}
	return s.reads.Get(ctx, id)
}

// Reply 是管理员回复评价（再次提交会覆盖之前的回复）。
func (s *Service) Reply(ctx context.Context, id int64, reply string, actorID int64) (*Review, error) {
	reply = strings.TrimSpace(reply)
	if reply == "" {
		return nil, invalid("reply", "回复内容不能为空")
	}
	if utf8.RuneCountInString(reply) > maxReplyLen {
		return nil, invalid("reply", "回复内容不能超过 200 个字符")
	}
	if err := s.reads.Reply(ctx, id, reply, actorID); err != nil {
		return nil, err
	}
	return s.reads.Get(ctx, id)
}
