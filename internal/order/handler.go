package order

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"gindemo/internal/platform/httpx"
	"gindemo/internal/product"
)

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) Register(g *gin.RouterGroup) {
	g.POST("/orders", h.create)
	g.GET("/orders", h.list)
	g.GET("/orders/:id", h.get)
	g.POST("/orders/:id/pay", h.pay)
	g.POST("/orders/:id/cancel", h.cancel)
}

// CreateInput 的幂等键来自请求头 Idempotency-Key（行业惯例，Stripe 也用它），
// 不放 body：body 描述"买什么"，头描述"这是哪一次请求"。
func (h *Handler) create(c *gin.Context) {
	var in CreateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		httpx.RespondError(c, invalid("body", "请求体不是合法 JSON"))
		return
	}
	in.IdempotencyKey = c.GetHeader("Idempotency-Key")

	res, err := h.svc.Create(c.Request.Context(), in)
	if err != nil {
		respondError(c, err)
		return
	}

	// 重放返回 200 + 原订单，真正新建才是 201。
	if res.Replayed {
		c.Header("Idempotent-Replay", "true")
		c.JSON(http.StatusOK, res.Order)
		return
	}
	c.JSON(http.StatusCreated, res.Order)
}

func (h *Handler) pay(c *gin.Context) {
	id, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}

	o, err := h.svc.Pay(c.Request.Context(), id)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, o)
}

func (h *Handler) cancel(c *gin.Context) {
	id, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}

	o, err := h.svc.Cancel(c.Request.Context(), id)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, o)
}

func (h *Handler) list(c *gin.Context) {
	f := ListFilter{}
	f.SortBy = c.Query("sort")
	f.Order = c.Query("order")

	userID, err := httpx.QueryInt(c, "user_id")
	if err != nil {
		httpx.RespondError(c, err)
		return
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
	f.UserID, f.Limit, f.Offset = int64(userID), limit, offset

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

	o, err := h.svc.Get(c.Request.Context(), id)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, o)
}

// respondError 在公共映射之上，补上订单域特有的冲突错误。
// 库存不足/已下架/状态不允许都是业务冲突（409），不是输入格式错误（400）。
func respondError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, product.ErrInsufficientStock),
		errors.Is(err, product.ErrOffShelf),
		errors.Is(err, ErrStatusConflict):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	default:
		httpx.RespondError(c, err)
	}
}
