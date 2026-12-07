package user

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	maxNameLen   = 50
	defaultLimit = 20
	maxLimit     = 100
	maxBatch     = 100
)

// Repoer 是 Service 需要的存储能力。
// 接口定义在"使用方"（这里），测试时塞一个内存实现即可，不用连数据库。
type Repoer interface {
	List(ctx context.Context, f ListFilter) ([]User, int, error)
	Get(ctx context.Context, id int64) (*User, error)
	Create(ctx context.Context, name string) (*User, error)
	Update(ctx context.Context, id int64, name string) (*User, error)
	Delete(ctx context.Context, id int64) error
	CreateBatch(ctx context.Context, names []string) ([]User, error)
}

// Service 放业务规则：参数校验、默认值、多个 repo 调用的编排。
// 它不认 HTTP，所以只返回领域错误，不返回状态码。
type Service struct {
	repo Repoer
}

func NewService(repo Repoer) *Service {
	return &Service{repo: repo}
}

// List 负责分页参数的默认值和边界校验，repo 只管执行。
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
		return nil, invalid("q", "q 不能超过 50 个字符")
	}

	users, total, err := s.repo.List(ctx, f)
	if err != nil {
		return nil, err
	}

	return &Page{
		Data:   users,
		Count:  len(users),
		Total:  total,
		Limit:  f.Limit,
		Offset: f.Offset,
	}, nil
}

func (s *Service) Get(ctx context.Context, id int64) (*User, error) {
	return s.repo.Get(ctx, id)
}

func (s *Service) Create(ctx context.Context, name string) (*User, error) {
	name, err := normalizeName(name)
	if err != nil {
		return nil, err
	}
	return s.repo.Create(ctx, name)
}

func (s *Service) Update(ctx context.Context, id int64, name string) (*User, error) {
	name, err := normalizeName(name)
	if err != nil {
		return nil, err
	}
	return s.repo.Update(ctx, id, name)
}

func (s *Service) Delete(ctx context.Context, id int64) error {
	return s.repo.Delete(ctx, id)
}

// CreateBatch 先整体校验，再交给 repo 在一个事务里插入。
// 任何一条不合格就直接拒绝，避免"插了一半才发现问题"。
func (s *Service) CreateBatch(ctx context.Context, names []string) ([]User, error) {
	if len(names) == 0 {
		return nil, invalid("names", "names 不能为空")
	}
	if len(names) > maxBatch {
		return nil, invalid("names", "一次最多创建 100 个用户")
	}

	clean := make([]string, 0, len(names))
	for i, name := range names {
		n, err := normalizeName(name)
		if err != nil {
			var ve *ValidationError
			if errors.As(err, &ve) {
				return nil, invalid(fmt.Sprintf("names[%d]", i), ve.Msg)
			}
			return nil, err
		}
		clean = append(clean, n)
	}
	return s.repo.CreateBatch(ctx, clean)
}

// normalizeName 是名字字段的统一校验：去空白、非空、长度上限。
func normalizeName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", invalid("name", "name 不能为空")
	}
	if utf8.RuneCountInString(name) > maxNameLen {
		return "", invalid("name", "name 不能超过 50 个字符")
	}
	return name, nil
}
