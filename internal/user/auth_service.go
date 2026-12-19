package user

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"gindemo/internal/platform/apperr"
	"gindemo/internal/platform/token"
)

// credentialRepo 是登录/注册需要的存储能力，比 Repoer 窄得多。
// 接口定义在使用方，AuthService 的测试只需要实现这几个方法就够了。
type credentialRepo interface {
	GetByUsername(ctx context.Context, username string) (*User, string, error)
	CreateUser(ctx context.Context, username, passwordHash string) (*User, error)
	SetActiveSession(ctx context.Context, userID int64, sessionID string) error
}

// dummyHash 用在"用户不存在"的分支里：照样跑一次 bcrypt 比对，
// 让成功/失败两条路径耗时接近，别人就没法靠响应时间猜哪些用户名存在。
var dummyHash = func() []byte {
	h, _ := bcrypt.GenerateFromPassword([]byte("timing-equalizer"), bcrypt.DefaultCost)
	return h
}()

// AuthService 负责身份相关业务：注册建号、登录换 token。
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

type RegisterResult struct {
	User *User `json:"user"`
}

// 注册的长度约束。密码上限是 bcrypt 的硬限制：超过 72 字节会直接报错。
const (
	minUsernameLen = 3
	maxUsernameLen = 32
	minPasswordLen = 8
	maxPasswordLen = 72
)

// Register 建账号。这里只做业务规则和哈希；用户名是否重复交给唯一索引判定，
// 冲突由 repo 翻译成 username 字段错误返回，避免"先查再插"的竞态。
func (s *AuthService) Register(ctx context.Context, username, password string) (*RegisterResult, error) {
	username = strings.TrimSpace(username)
	if n := utf8.RuneCountInString(username); n < minUsernameLen || n > maxUsernameLen {
		return nil, apperr.Invalid("username", "username 长度必须在 3 到 32 之间")
	}
	if len(password) < minPasswordLen {
		return nil, apperr.Invalid("password", "password 至少 8 位")
	}
	if len(password) > maxPasswordLen {
		return nil, apperr.Invalid("password", "password 最长 72 字节")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("计算密码哈希: %w", err)
	}

	u, err := s.repo.CreateUser(ctx, username, string(hash))
	if err != nil {
		return nil, err
	}
	return &RegisterResult{User: u}, nil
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

	// 每次登录都生成新的会话 ID，并覆盖库里的“当前会话”。
	// 该账号之前签发的 token 的 jti 和它不一致，下一次请求就会被踢下线。
	sid, err := newSessionID()
	if err != nil {
		return nil, err
	}
	raw, exp, err := s.tm.Issue(u.ID, u.Name, u.Role, sid)
	if err != nil {
		return nil, err
	}
	if err := s.repo.SetActiveSession(ctx, u.ID, sid); err != nil {
		return nil, err
	}
	return &LoginResult{Token: raw, ExpiresAt: exp, User: u}, nil
}

// newSessionID 生成 128 bit 随机会话 ID，用十六进制表示。
// 用 crypto/rand 而不是自增序号：不可预测，也不同设备之间不会撞。
func newSessionID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("生成会话 ID: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// EnsureAdmin 在启动时按环境变量创建管理员账号：有则跳过，无则新建。
// 老库升级后已有同名账号的角色是迁移默认的 user，这里把它补成 admin，
// 但不会重置已有密码。
// 返回 true 表示这次真的建了。
func EnsureAdmin(ctx context.Context, r *Repo, username, password string) (bool, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return false, fmt.Errorf("计算密码哈希: %w", err)
	}
	created, err := r.UpsertCredential(ctx, username, string(hash), RoleAdmin)
	if err != nil {
		return false, err
	}
	if created {
		return true, nil
	}
	if err := r.EnsureRole(ctx, username, RoleAdmin); err != nil {
		return false, err
	}
	return false, nil
}
