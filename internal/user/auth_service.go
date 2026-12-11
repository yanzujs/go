package user

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"gindemo/internal/platform/apperr"
	"gindemo/internal/platform/token"
)

// credentialRepo 是登录需要的存储能力，比 Repoer 窄得多。
// 接口定义在使用方，AuthService 的测试只实现这一个方法就够了。
type credentialRepo interface {
	GetByUsername(ctx context.Context, username string) (*User, string, error)
}

// dummyHash 用在"用户不存在"的分支里：照样跑一次 bcrypt 比对，
// 让成功/失败两条路径耗时接近，别人就没法靠响应时间猜哪些用户名存在。
var dummyHash = func() []byte {
	h, _ := bcrypt.GenerateFromPassword([]byte("timing-equalizer"), bcrypt.DefaultCost)
	return h
}()

// AuthService 只做一件事：用户名密码 → token。
type AuthService struct {
	repo credentialRepo
	tm   *token.Manager
}

func NewAuthService(repo credentialRepo, tm *token.Manager) *AuthService {
	return &AuthService{repo: repo, tm: tm}
}

// LoginResult 是登录成功后返回给前端的东西。
// expires_at 让前端知道什么时候该重新登录，不用自己解 JWT。
type LoginResult struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	User      *User     `json:"user"`
}

func (s *AuthService) Login(ctx context.Context, username, password string) (*LoginResult, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return nil, apperr.Invalid("username", "username 不能为空")
	}
	if password == "" {
		return nil, apperr.Invalid("password", "password 不能为空")
	}

	u, hash, err := s.repo.GetByUsername(ctx, username)
	if errors.Is(err, ErrNotFound) {
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return nil, apperr.Unauthorized("用户名或密码错误")
	}
	if err != nil {
		return nil, err
	}

	// 密码错误和用户不存在返回同一句话，避免泄露"这个用户名存在"。
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return nil, apperr.Unauthorized("用户名或密码错误")
	}

	raw, exp, err := s.tm.Issue(u.ID, u.Name)
	if err != nil {
		return nil, err
	}
	return &LoginResult{Token: raw, ExpiresAt: exp, User: u}, nil
}

// EnsureAdmin 在启动时按环境变量创建管理员账号：有则跳过，无则新建。
// 返回 true 表示这次真的建了。
func EnsureAdmin(ctx context.Context, r *Repo, username, password string) (bool, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return false, fmt.Errorf("计算密码哈希: %w", err)
	}
	return r.UpsertCredential(ctx, username, string(hash))
}
