package user

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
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
	CreateCredential(ctx context.Context, name, username, passwordHash, role string) (*User, error)
	Update(ctx context.Context, id int64, name string, version int64) (*User, error)
	UpdateRole(ctx context.Context, id int64, role string, version int64) (*User, error)
	Delete(ctx context.Context, id int64) error
	CreateBatch(ctx context.Context, names []string) ([]User, error)
}

// Service 放业务规则：参数校验、默认值、缓存、多个 repo 调用的编排。
// 它不认 HTTP，所以只返回领域错误，不返回状态码。
type Service struct {
	repo  Repoer
	cache cacheStore
}

func NewService(repo Repoer, cache cacheStore) *Service {
	return &Service{repo: repo, cache: cache}
}

// Close 释放后台 goroutine，main 里 defer 调用。
func (s *Service) Close() { s.cache.Close() }

// List 负责分页参数的默认值和边界校验，repo 只管执行。
// 列表不缓存：结果集随过滤条件变化，命中率低，还容易和单条缓存不一致。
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

// Get 走 cache-aside：先查缓存，没有才打数据库，查到再写回。
func (s *Service) Get(ctx context.Context, id int64) (*User, error) {
	if u, ok := s.cache.Get(ctx, id); ok {
		return &u, nil // 注意是局部变量的地址，缓存里存的是值拷贝
	}

	u, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	s.cache.Set(ctx, u)
	return u, nil
}

func (s *Service) Create(ctx context.Context, name string) (*User, error) {
	name, err := normalizeName(name)
	if err != nil {
		return nil, err
	}

	u, err := s.repo.Create(ctx, name)
	if err != nil {
		return nil, err
	}
	s.cache.Set(ctx, u)
	return u, nil
}

// CreateAccountInput 是管理员建"可登录账号"的入参：显示名、登录名、初始密码、角色。
type CreateAccountInput struct {
	Name     string
	Username string
	Password string
	Role     string
}

// CreateAccount 建一个可以登录的账号（管理员接口专用）。
// 它和公开注册的区别是显示名可以不同于登录名，并且可以指定角色。
// 角色只接受 user / admin 两种白名单值，默认 user。
func (s *Service) CreateAccount(ctx context.Context, in CreateAccountInput) (*User, error) {
	name, err := normalizeName(in.Name)
	if err != nil {
		return nil, err
	}

	username := strings.TrimSpace(in.Username)
	if n := utf8.RuneCountInString(username); n < minUsernameLen || n > maxUsernameLen {
		return nil, invalid("username", "username 长度必须在 3 到 32 之间")
	}
	if len(in.Password) < minPasswordLen {
		return nil, invalid("password", "password 至少 8 位")
	}
	if len(in.Password) > maxPasswordLen {
		return nil, invalid("password", "password 最长 72 字节")
	}
	role := in.Role
	if role == "" {
		role = RoleUser
	}
	if role != RoleUser && role != RoleAdmin {
		return nil, invalid("role", "role 只支持 user、admin")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("计算密码哈希: %w", err)
	}
	u, err := s.repo.CreateCredential(ctx, name, username, string(hash), role)
	if err != nil {
		return nil, err
	}
	s.cache.Set(ctx, u)
	return u, nil
}

// UpdateRole 修改用户角色；version 必须和客户端手里的版本一致。
// 角色取白名单值。鉴权中间件每次请求都会从库里读当前角色，
// 所以这里改完，目标用户已签发的 token 在下一次请求就会按新角色鉴权。
func (s *Service) UpdateRole(ctx context.Context, id int64, role string, version int64) (*User, error) {
	if role != RoleUser && role != RoleAdmin {
		return nil, invalid("role", "role 只支持 user、admin")
	}
	if version < 1 {
		return nil, invalid("version", "version 必须大于 0")
	}

	u, err := s.repo.UpdateRole(ctx, id, role, version)
	if err != nil {
		s.cache.Delete(ctx, id)
		return nil, err
	}
	// 和 Update 一样：成功后删缓存，让下一次读回源拿最新值，避免并发写乱序。
	s.cache.Delete(ctx, id)
	return u, nil
}

// Update 带上版本号做乐观锁。
// 失败时清掉缓存：冲突说明库里的数据已经不是缓存里那份了，继续留着就是脏数据。
func (s *Service) Update(ctx context.Context, id int64, name string, version int64) (*User, error) {
	name, err := normalizeName(name)
	if err != nil {
		return nil, err
	}
	if version < 1 {
		return nil, invalid("version", "version 必须大于 0")
	}

	u, err := s.repo.Update(ctx, id, name, version)
	if err != nil {
		s.cache.Delete(ctx, id)
		return nil, err
	}
	// 更新成功后删除缓存，让下一次读回源数据库拿最新值。
	// 不直接 Set 新值：两个并发更新可能乱序写缓存，让旧版本覆盖新版本；
	// 删除是幂等的，再配合 30s TTL 把不一致窗口缩到最小。
	s.cache.Delete(ctx, id)
	return u, nil
}

func (s *Service) Delete(ctx context.Context, id int64) error {
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	s.cache.Delete(ctx, id)
	return nil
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
			if ve, ok := errors.AsType[*ValidationError](err); ok {
				return nil, invalid(fmt.Sprintf("names[%d]", i), ve.Msg)
			}
			return nil, err
		}
		clean = append(clean, n)
	}

	users, err := s.repo.CreateBatch(ctx, clean)
	if err != nil {
		return nil, err
	}
	for i := range users {
		s.cache.Set(ctx, &users[i])
	}
	return users, nil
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
