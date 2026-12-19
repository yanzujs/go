// Package token 负责签发和校验登录 token（JWT / HS256）。
// 它只做"身份 → token、token → 身份"的加解密，不碰数据库，也不 import gin。
package token

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Claims 是 token 里携带的身份信息。
// JWT 的 payload 只是 base64，任何人都能解出来，所以这里只放"你是谁"，
// 绝不放密码——真正的密码校验发生在登录接口里。
// Role 是签发时的角色，管理接口的鉴权直接读它；角色被改后要重新登录才生效。
type Claims struct {
	UserID int64  `json:"uid"`
	Name   string `json:"name"`
	Role   string `json:"role"`
	jwt.RegisteredClaims
}

// ErrInvalid 覆盖所有失败原因：格式错、签名不对、已过期。
// 对客户端统一是"未登录或登录已过期"，不必区分。
var ErrInvalid = errors.New("无效的 token")

// Manager 持有一份密钥和 token 有效期，签发和校验都用它。
type Manager struct {
	secret []byte
	ttl    time.Duration
}

func NewManager(secret []byte, ttl time.Duration) *Manager {
	return &Manager{secret: secret, ttl: ttl}
}

// Issue 为用户签发一个 token，同时返回过期时间给前端展示/判断。
// sessionID 写进标准 jti 声明：服务端靠它判断这个 token 是否仍是当前会话。
func (m *Manager) Issue(userID int64, name, role, sessionID string) (string, time.Time, error) {
	now := time.Now()
	exp := now.Add(m.ttl)

	// Go 1.27 起，嵌入结构体的字段可以直接在字面量里初始化，
	// 不用再套一层 jwt.RegisteredClaims{...}（gopls 的 embedlit 提示）。
	claims := Claims{
		UserID:    userID,
		Name:      name,
		Role:      role,
		ID:        sessionID,
		Subject:   strconv.FormatInt(userID, 10),
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(exp),
	}

	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(m.secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("签发 token: %w", err)
	}
	return raw, exp, nil
}

// Parse 校验签名和有效期，成功则返回里面的身份信息。
func (m *Manager) Parse(raw string) (*Claims, error) {
	var claims Claims
	_, err := jwt.ParseWithClaims(raw, &claims,
		func(*jwt.Token) (any, error) { return m.secret, nil },
		// 只认 HS256：签名算法是 token 自己声明的，
		// 不锁定的话攻击者可以改成 none 或别的算法绕过校验。
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		// 没带 exp 的 token 一律不认，避免签发永不过期的凭证。
		jwt.WithExpirationRequired(),
	)
	// 没带 jti 的 token 一律不认：那是在单会话上线前签发的旧 token，
	// 没有会话可以核对，放进来就等于绕过了“后者登录顶掉前者”。
	if err != nil || claims.ID == "" {
		return nil, ErrInvalid
	}
	return &claims, nil
}
