package category

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"gindemo/internal/platform/httpx"
)

// Handler 负责解析 HTTP 输入、把领域错误交给公共映射。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Register 挂登录用户可访问的只读路由：下拉选择分类、查看分类详情。
func (h *Handler) Register(g *gin.RouterGroup) {
	g.GET("/categories", h.list)
	g.GET("/categories/:id", h.get)
}

// RegisterAdmin 挂分类维护路由，调用方必须把它挂在管理员鉴权之后。
func (h *Handler) RegisterAdmin(g *gin.RouterGroup) {
	g.POST("/categories", h.create)
	g.PATCH("/categories/:id", h.update)
	g.DELETE("/categories/:id", h.delete)
}

func (h *Handler) list(c *gin.Context) {
	f := ListFilter{
		Query:  c.Query("q"),
		SortBy: c.Query("sort"),
		Order:  c.Query("order"),
	}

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
	f.Limit, f.Offset = limit, offset

	page, err := h.svc.List(c.Request.Context(), f)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

func (h *Handler) get(c *gin.Context) {
	id, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}

	cat, err := h.svc.Get(c.Request.Context(), id)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	c.JSON(http.StatusOK, cat)
}

type createRequest struct {
	Name string `json:"name" binding:"required"`
}

func (h *Handler) create(c *gin.Context) {
	var req createRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.RespondError(c, invalid("name", "name 不能为空"))
		return
	}

	cat, err := h.svc.Create(c.Request.Context(), req.Name)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, cat)
}

type updateRequest struct {
	Name    *string `json:"name"`
	Version *int64  `json:"version"`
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
	if req.Name == nil {
		httpx.RespondError(c, invalid("name", "name 不能为空"))
		return
	}
	if req.Version == nil {
		httpx.RespondError(c, invalid("version", "version 不能为空"))
		return
	}

	cat, err := h.svc.Update(c.Request.Context(), id, *req.Name, *req.Version)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	c.JSON(http.StatusOK, cat)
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
