package middleware

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"gindemo/internal/platform/token"
)

// CurrentUserKey 是登录用户身份在 gin.Context 里的键。
const CurrentUserKey = "current_user"

// SessionChecker 判断 token 里的会话 ID 是否仍是该用户当前唯一有效的会话。
// 由存储层实现（线上是 user.Repo 的数据库查询）；中间件只依赖这个窄接口，
// 不关心会话存在进程内、Redis 还是数据库里。
type SessionChecker interface {
	IsSessionActive(ctx context.Context, userID int64, sessionID string) (bool, error)
	// CurrentRole 返回用户此刻在库里的角色。token 里的 role 只是签发时的快照，
	// 授权要用这个值覆盖它，角色被修改后才能立即生效。
	CurrentRole(ctx context.Context, userID int64) (string, error)
}

// RequireAuth 校验 Authorization: Bearer <token>。
// 除了签名和有效期，还要求 token 的 jti 是该账号当前有效的会话：
// 同一账号再次登录后，旧 token 的 jti 对不上，这里会直接 401 把它踢下线。
// 通过后把身份放进 gin.Context，后面的 handler 直接取，不用重复解析。
func RequireAuth(tm *token.Manager, sessions SessionChecker) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !ok {
			abortUnauthorized(c)
			return
		}

		claims, err := tm.Parse(strings.TrimSpace(raw))
		if err != nil {
			abortUnauthorized(c)
			return
		}

		// 签名对、没过期，只能证明 token 是我们签发的；
		// 不能证明它没被后来的一次登录顶掉，所以还要核对当前会话。
		active, err := sessions.IsSessionActive(c.Request.Context(), claims.UserID, claims.ID)
		if err != nil {
			// 查不清会话是否有效时不能放行（fail closed），
			// 但这属于服务端故障，不是“未登录”，用 503 让客户端可以重试。
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "服务暂时不可用，请稍后重试"})
			return
		}
		if !active {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "账号已在其他设备登录，请重新登录"})
			return
		}

		// token 里的 role 是登录时的快照，可能已经过时（比如管理员被降权）。
		// 授权必须以数据库里的当前角色为准；查不到角色按服务端故障处理（fail closed）。
		role, err := sessions.CurrentRole(c.Request.Context(), claims.UserID)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "服务暂时不可用，请稍后重试"})
			return
		}
		claims.Role = role

		c.Set(CurrentUserKey, claims)
		c.Next()
	}
}

// RequireRole 要求当前登录用户的角色在允许列表里。
// 必须挂在 RequireAuth 后面：角色来自它放进 gin.Context 的 claims。
// 已登录但角色不符统一返回 403（"知道你是谁，但你不能做这件事"），
// 和 401（"不知道你是谁"）区分开。
func RequireRole(roles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		claims, ok := CurrentUser(c)
		if !ok {
			abortUnauthorized(c)
			return
		}
		if !slices.Contains(roles, claims.Role) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "无权限执行此操作"})
			return
		}
		c.Next()
	}
}

// CurrentUser 取出 RequireAuth 放进来的身份；没经过中间件时 ok 为 false。
func CurrentUser(c *gin.Context) (*token.Claims, bool) {
	v, ok := c.Get(CurrentUserKey)
	if !ok {
		return nil, false
	}
	claims, ok := v.(*token.Claims)
	return claims, ok
}

func abortUnauthorized(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "未登录或登录已过期"})
}
