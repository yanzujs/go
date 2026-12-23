// Package httpx 放 HTTP 层的公共逻辑，避免每个 domain 的 handler 各写一份错误映射。
package httpx

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"gindemo/internal/platform/apperr"
)

// RespondError 是"领域错误 → HTTP 状态码"的唯一映射点。
// 各 domain 的 handler 只需要 return 领域错误，不用关心 404/409/400 怎么写。
func RespondError(c *gin.Context, err error) {
	var ve *apperr.ValidationError

	switch {
	case errors.Is(err, apperr.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})

	case errors.Is(err, apperr.ErrConflict):
		// ConflictError 通过 Unwrap 让 errors.Is 成立，这里再用 As 取当前版本。
		body := gin.H{"error": err.Error()}
		if ce, ok := errors.AsType[*apperr.ConflictError](err); ok {
			body["current_version"] = ce.CurrentVersion
		}
		c.JSON(http.StatusConflict, body)

	case errors.Is(err, apperr.ErrInUse):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})

	case errors.As(err, &ve):
		c.JSON(http.StatusBadRequest, gin.H{"error": ve.Msg, "field": ve.Field})

	case errors.Is(err, apperr.ErrUnauthorized):
		c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})

	case errors.Is(err, apperr.ErrForbidden):
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})

	case errors.Is(err, context.DeadlineExceeded):
		c.JSON(http.StatusGatewayTimeout, gin.H{"error": "请求超时"})

	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}

// QueryInt 把查询参数转成 int；参数不存在时返回 0，由 service 套默认值。
func QueryInt(c *gin.Context, key string) (int, error) {
	raw := c.Query(key)
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, apperr.Invalid(key, key+" 必须是整数")
	}
	return n, nil
}

// ParseID 解析路径参数 :id。
func ParseID(c *gin.Context) (int64, error) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return 0, apperr.Invalid("id", "id 必须是数字")
	}
	return id, nil
}
