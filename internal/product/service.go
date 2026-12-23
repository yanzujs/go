package product

import (
	"context"
	"strings"
	"unicode/utf8"
)

const (
	maxNameLen   = 80
	defaultLimit = 20
	maxLimit     = 100
)

// Repoer 是 Service 需要的存储能力，定义在使用方，测试时塞内存实现即可。
type Repoer interface {
	List(ctx context.Context, f ListFilter) ([]Product, int, error)
	Get(ctx context.Context, id int64) (*Product, error)
	Create(ctx context.Context, name string, priceCents int64, stock int, categoryID *int64) (*Product, error)
	Update(ctx context.Context, id int64, in UpdateInput) (*Product, error)
	Delete(ctx context.Context, id int64) error
}

// Service 放业务规则：默认值、校验、参数归一化。它不认 HTTP。
type Service struct {
	repo Repoer
}

func NewService(repo Repoer) *Service {
	return &Service{repo: repo}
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
	if f.CategoryID < 0 {
		return nil, invalid("category_id", "category_id 不能为负数")
	}

	switch f.SortBy {
	case "":
		f.SortBy = "id"
	case "id", "name", "price_cents", "stock", "status", "created_at", "updated_at":
	default:
		return nil, invalid("sort", "sort 只支持 id、name、price_cents、stock、status、created_at、updated_at")
	}

	switch strings.ToLower(f.Order) {
	case "":
		f.Order = "asc"
	case "asc", "desc":
		f.Order = strings.ToLower(f.Order)
	default:
		return nil, invalid("order", "order 只支持 asc、desc")
	}

	f.Query = strings.TrimSpace(f.Query)
	if utf8.RuneCountInString(f.Query) > maxNameLen {
		return nil, invalid("q", "q 不能超过 80 个字符")
	}

	products, total, err := s.repo.List(ctx, f)
	if err != nil {
		return nil, err
	}

	return &Page{
		Data:   products,
		Count:  len(products),
		Total:  total,
		Limit:  f.Limit,
		Offset: f.Offset,
	}, nil
}

func (s *Service) Get(ctx context.Context, id int64) (*Product, error) {
	return s.repo.Get(ctx, id)
}

func (s *Service) Create(ctx context.Context, name string, priceCents int64, stock int, categoryID *int64) (*Product, error) {
	name, err := normalizeName(name)
	if err != nil {
		return nil, err
	}
	if priceCents <= 0 {
		return nil, invalid("price_cents", "price_cents 必须大于 0")
	}
	if stock < 0 {
		return nil, invalid("stock", "stock 不能为负数")
	}
	categoryID, err = normalizeCategoryID(categoryID)
	if err != nil {
		return nil, err
	}
	return s.repo.Create(ctx, name, priceCents, stock, categoryID)
}

func (s *Service) Update(ctx context.Context, id int64, in UpdateInput) (*Product, error) {
	if in.Version < 1 {
		return nil, invalid("version", "version 必须大于 0")
	}
	if in.Name == nil && in.PriceCents == nil && in.Stock == nil && in.Status == nil && in.CategoryID == nil {
		return nil, invalid("body", "至少提供一个要修改的字段")
	}

	if in.Name != nil {
		name, err := normalizeName(*in.Name)
		if err != nil {
			return nil, err
		}
		in.Name = &name
	}
	if in.PriceCents != nil && *in.PriceCents <= 0 {
		return nil, invalid("price_cents", "price_cents 必须大于 0")
	}
	if in.Stock != nil && *in.Stock < 0 {
		return nil, invalid("stock", "stock 不能为负数")
	}
	if in.Status != nil {
		switch *in.Status {
		case StatusOnSale, StatusOffShelf:
		default:
			return nil, invalid("status", "status 只支持 on_sale、off_shelf")
		}
	}
	if in.CategoryID != nil && *in.CategoryID < 0 {
		return nil, invalid("category_id", "category_id 不能为负数")
	}

	return s.repo.Update(ctx, id, in)
}

func (s *Service) Delete(ctx context.Context, id int64) error {
	return s.repo.Delete(ctx, id)
}

func normalizeName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", invalid("name", "name 不能为空")
	}
	if utf8.RuneCountInString(name) > maxNameLen {
		return "", invalid("name", "name 不能超过 80 个字符")
	}
	return name, nil
}

// normalizeCategoryID 统一"未分类"的表示：nil 和 0 都表示没有分类。
// 正数才是真实分类 ID，负数拒绝。
func normalizeCategoryID(id *int64) (*int64, error) {
	if id == nil || *id == 0 {
		return nil, nil
	}
	if *id < 0 {
		return nil, invalid("category_id", "category_id 不能为负数")
	}
	return id, nil
}
