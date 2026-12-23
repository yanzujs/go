package category

import (
	"context"
	"strings"
	"unicode/utf8"
)

const (
	maxNameLen   = 30
	defaultLimit = 20
	maxLimit     = 100
)

// Repoer 是 Service 需要的存储能力，定义在使用方。
type Repoer interface {
	List(ctx context.Context, f ListFilter) ([]Category, int, error)
	Get(ctx context.Context, id int64) (*Category, error)
	Create(ctx context.Context, name string) (*Category, error)
	Update(ctx context.Context, id int64, name string, version int64) (*Category, error)
	Delete(ctx context.Context, id int64) error
}

// Service 放分类的业务规则：参数校验、默认值、参数归一化。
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

	switch f.SortBy {
	case "":
		f.SortBy = "id"
	case "id", "name", "created_at", "updated_at":
	default:
		return nil, invalid("sort", "sort 只支持 id、name、created_at、updated_at")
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
		return nil, invalid("q", "q 不能超过 30 个字符")
	}

	categories, total, err := s.repo.List(ctx, f)
	if err != nil {
		return nil, err
	}
	return &Page{
		Data:   categories,
		Count:  len(categories),
		Total:  total,
		Limit:  f.Limit,
		Offset: f.Offset,
	}, nil
}

func (s *Service) Get(ctx context.Context, id int64) (*Category, error) {
	return s.repo.Get(ctx, id)
}

func (s *Service) Create(ctx context.Context, name string) (*Category, error) {
	name, err := normalizeName(name)
	if err != nil {
		return nil, err
	}
	return s.repo.Create(ctx, name)
}

func (s *Service) Update(ctx context.Context, id int64, name string, version int64) (*Category, error) {
	name, err := normalizeName(name)
	if err != nil {
		return nil, err
	}
	if version < 1 {
		return nil, invalid("version", "version 必须大于 0")
	}
	return s.repo.Update(ctx, id, name, version)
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
		return "", invalid("name", "name 不能超过 30 个字符")
	}
	return name, nil
}
