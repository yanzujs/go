package product

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"gindemo/internal/platform/httpx"
)

// Handler 负责解析 HTTP 输入、把领域错误翻成状态码；不写业务规则。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Register 挂所有登录用户都能访问的只读路由：浏览商品不需要管理权限。
func (h *Handler) Register(g *gin.RouterGroup) {
	g.GET("/products", h.list)
	g.GET("/products/:id", h.get)
}

// RegisterAdmin 挂商品维护路由。调用方必须把 g 挂在管理员鉴权之后。
func (h *Handler) RegisterAdmin(g *gin.RouterGroup) {
	g.POST("/products", h.create)
	g.PATCH("/products/:id", h.update)
	g.DELETE("/products/:id", h.delete)
}

func (h *Handler) list(c *gin.Context) {
	limit, err := httpx.QueryInt(c, "limit")
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	offset, err := httpx.QueryInt(c, "offset")
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	categoryID, err := httpx.QueryInt(c, "category_id")
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	f := ListFilter{
		Query:      c.Query("q"),
		SortBy:     c.Query("sort"),
		Order:      c.Query("order"),
		Limit:      limit,
		Offset:     offset,
		CategoryID: int64(categoryID),
	}

	result, err := h.svc.List(c.Request.Context(), f)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

type createRequest struct {
	Name       string `json:"name"`
	PriceCents int64  `json:"price_cents"`
	Stock      int    `json:"stock"`
	CategoryID *int64 `json:"category_id"`
}

func (h *Handler) create(c *gin.Context) {
	var req createRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.RespondError(c, invalid("body", "请求体不是合法 JSON"))
		return
	}

	p, err := h.svc.Create(c.Request.Context(), req.Name, req.PriceCents, req.Stock, req.CategoryID)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, p)
}

// updateRequest 的字段全是指针：nil = 没传 = 不修改。
type updateRequest struct {
	Name       *string `json:"name"`
	PriceCents *int64  `json:"price_cents"`
	Stock      *int    `json:"stock"`
	Status     *string `json:"status"`
	CategoryID *int64  `json:"category_id"`
	Version    *int64  `json:"version"`
}

func (h *Handler) update(c *gin.Context) {
	id, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}

	var req updateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.RespondError(c, invalid("body", "请求体不是合法 JSON"))
		return
	}
	if req.Version == nil {
		httpx.RespondError(c, invalid("version", "version 不能为空"))
		return
	}

	in := UpdateInput{
		Name:       req.Name,
		PriceCents: req.PriceCents,
		Stock:      req.Stock,
		Status:     req.Status,
		CategoryID: req.CategoryID,
		Version:    *req.Version,
	}

	p, err := h.svc.Update(c.Request.Context(), id, in)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	c.JSON(http.StatusOK, p)
}

func (h *Handler) get(c *gin.Context) {
	id, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}

	p, err := h.svc.Get(c.Request.Context(), id)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	c.JSON(http.StatusOK, p)
}

func (h *Handler) delete(c *gin.Context) {
	id, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}

	if err := h.svc.Delete(c.Request.Context(), id); err != nil {
		httpx.RespondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": id})
}
