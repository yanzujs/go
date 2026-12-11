package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"gindemo/internal/platform/token"
)

// CurrentUserKey 是登录用户身份在 gin.Context 里的键。
const CurrentUserKey = "current_user"

// RequireAuth 校验 Authorization: Bearer <token>。
// 通过后把身份放进 gin.Context，后面的 handler 直接取，不用重复解析。
func RequireAuth(tm *token.Manager) gin.HandlerFunc {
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

		c.Set(CurrentUserKey, claims)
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
