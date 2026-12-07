package user

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

// Handler 是唯一 import gin 的地方：负责解析 HTTP 输入、把领域错误翻成状态码。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Register 把本域路由挂到调用方给的 group 上（比如 /api）。
// 这样 main 可以在 group 上统一加鉴权等中间件。
func (h *Handler) Register(g *gin.RouterGroup) {
	g.GET("/users", h.list)
	g.POST("/users", h.create)
	g.POST("/users/batch", h.createBatch)
	g.GET("/users/:id", h.get)
	g.PATCH("/users/:id", h.update)
	g.DELETE("/users/:id", h.delete)
}

func (h *Handler) list(c *gin.Context) {
	f := ListFilter{
		Query:  c.Query("q"),
		SortBy: c.Query("sort"),
		Order:  c.Query("order"),
	}

	limit, err := queryInt(c, "limit")
	if err != nil {
		respondError(c, err)
		return
	}
	offset, err := queryInt(c, "offset")
	if err != nil {
		respondError(c, err)
		return
	}
	f.Limit, f.Offset = limit, offset

	page, err := h.svc.List(c.Request.Context(), f)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

// queryInt 把查询参数转成 int；参数不存在时返回 0，由 service 套默认值。
func queryInt(c *gin.Context, key string) (int, error) {
	raw := c.Query(key)
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, invalid(key, key+" 必须是整数")
	}
	return n, nil
}

// createRequest 是 HTTP 入参，binding tag 留在这一层，
// 领域模型 User 不需要知道"什么是 JSON 绑定"。
type createRequest struct {
	Name string `json:"name" binding:"required"`
}

func (h *Handler) create(c *gin.Context) {
	var req createRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, invalid("name", "name 不能为空"))
		return
	}

	u, err := h.svc.Create(c.Request.Context(), req.Name)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, u)
}

// updateRequest 用指针区分"没传 name"和"传了空字符串"。
// 这是 Go 里表达可选字段的常用手法：nil = 未提供。
type updateRequest struct {
	Name *string `json:"name"`
}

func (h *Handler) update(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		respondError(c, err)
		return
	}

	var req updateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, invalid("body", "请求体不是合法 JSON"))
		return
	}
	if req.Name == nil {
		respondError(c, invalid("name", "name 不能为空"))
		return
	}

	u, err := h.svc.Update(c.Request.Context(), id, *req.Name)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, u)
}

type batchRequest struct {
	Names []string `json:"names" binding:"required"`
}

func (h *Handler) createBatch(c *gin.Context) {
	var req batchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, invalid("names", "names 不能为空"))
		return
	}

	users, err := h.svc.CreateBatch(c.Request.Context(), req.Names)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"count": len(users), "data": users})
}

func (h *Handler) get(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		respondError(c, err)
		return
	}

	u, err := h.svc.Get(c.Request.Context(), id)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, u)
}

func (h *Handler) delete(c *gin.Context) {
	id, err := parseID(c)
	if err != nil {
		respondError(c, err)
		return
	}

	if err := h.svc.Delete(c.Request.Context(), id); err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": id})
}

func parseID(c *gin.Context) (int64, error) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return 0, invalid("id", "id 必须是数字")
	}
	return id, nil
}

// respondError 是"领域错误 → HTTP 状态码"的唯一映射点。
// errors.As 让自定义错误类型也能在这里被识别，不用每个 handler 各写一遍。
func respondError(c *gin.Context, err error) {
	var ve *ValidationError

	switch {
	case errors.Is(err, ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})

	case errors.As(err, &ve):
		c.JSON(http.StatusBadRequest, gin.H{"error": ve.Msg, "field": ve.Field})

	case errors.Is(err, context.DeadlineExceeded):
		c.JSON(http.StatusGatewayTimeout, gin.H{"error": "请求超时"})

	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}
