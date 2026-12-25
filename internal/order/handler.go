package order

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"gindemo/internal/middleware"
	"gindemo/internal/platform/apperr"
	"gindemo/internal/platform/httpx"
	"gindemo/internal/platform/token"
	"gindemo/internal/product"
	"gindemo/internal/user"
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
	g.POST("/orders/:id/confirm", h.confirmReceipt)
}

// RegisterAdmin 挂管理员专用的订单履约路由，调用方必须把它挂在管理员鉴权之后。
func (h *Handler) RegisterAdmin(g *gin.RouterGroup) {
	g.POST("/orders/:id/ship", h.ship)
}

// requireOrderClaims 取 RequireAuth 放进 gin.Context 的登录身份。
// 订单路由必须挂在 RequireAuth 后面；这里仍兜底 401，避免分组挂错时变成匿名可访问。
func requireOrderClaims(c *gin.Context) (*token.Claims, bool) {
	claims, ok := middleware.CurrentUser(c)
	if !ok || claims.UserID < 1 {
		httpx.RespondError(c, apperr.Unauthorized("未登录或登录已过期"))
		return nil, false
	}
	return claims, true
}

// canAccessOrder：管理员可以处理所有订单，普通用户只能操作自己的订单。
func canAccessOrder(claims *token.Claims, userID int64) bool {
	return claims.Role == user.RoleAdmin || claims.UserID == userID
}

// loadAccessibleOrder 读取订单并校验归属：不存在返回 404，越权返回 403。
func (h *Handler) loadAccessibleOrder(c *gin.Context, claims *token.Claims, id int64) (*Order, bool) {
	o, err := h.svc.Get(c.Request.Context(), id)
	if err != nil {
		httpx.RespondError(c, err)
		return nil, false
	}
	if !canAccessOrder(claims, o.UserID) {
		httpx.RespondError(c, apperr.Forbidden("无权访问该订单"))
		return nil, false
	}
	return o, true
}

// CreateInput 的幂等键来自请求头 Idempotency-Key（行业惯例，Stripe 也用它），
// 不放 body：body 描述"买什么"，头描述"这是哪一次请求"。
func (h *Handler) create(c *gin.Context) {
	claims, ok := requireOrderClaims(c)
	if !ok {
		return
	}

	var in CreateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		httpx.RespondError(c, invalid("body", "请求体不是合法 JSON"))
		return
	}
	in.IdempotencyKey = c.GetHeader("Idempotency-Key")

	// 普通用户只能给自己下单：user_id 一律取 token 里的身份，
	// 不信任请求体里伪造的 user_id。管理员可以替指定用户建单。
	if claims.Role != user.RoleAdmin {
		in.UserID = claims.UserID
	}
	in.ActorUserID = claims.UserID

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
	claims, ok := requireOrderClaims(c)
	if !ok {
		return
	}

	id, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	if _, ok := h.loadAccessibleOrder(c, claims, id); !ok {
		return
	}

	o, err := h.svc.Pay(c.Request.Context(), id, claims.UserID)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, o)
}

func (h *Handler) cancel(c *gin.Context) {
	claims, ok := requireOrderClaims(c)
	if !ok {
		return
	}

	id, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	if _, ok := h.loadAccessibleOrder(c, claims, id); !ok {
		return
	}

	o, err := h.svc.Cancel(c.Request.Context(), id, claims.UserID)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, o)
}

type shipRequest struct {
	TrackingNo string `json:"tracking_no"`
}

// ship 是管理员把已支付订单标记为已发货，必须填写物流单号。
func (h *Handler) ship(c *gin.Context) {
	claims, ok := requireOrderClaims(c)
	if !ok {
		return
	}

	id, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}

	var req shipRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.RespondError(c, invalid("tracking_no", "tracking_no 不能为空"))
		return
	}

	o, err := h.svc.Ship(c.Request.Context(), id, req.TrackingNo, claims.UserID)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, o)
}

// confirmReceipt 让订单买家确认收到货（管理员也可代为确认），只允许 shipped → completed。
func (h *Handler) confirmReceipt(c *gin.Context) {
	claims, ok := requireOrderClaims(c)
	if !ok {
		return
	}

	id, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	if _, ok := h.loadAccessibleOrder(c, claims, id); !ok {
		return
	}

	o, err := h.svc.ConfirmReceipt(c.Request.Context(), id, claims.UserID)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, o)
}

func (h *Handler) list(c *gin.Context) {
	claims, ok := requireOrderClaims(c)
	if !ok {
		return
	}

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
	// 普通用户只能看自己的订单：忽略外部传的 user_id 过滤条件，强制改成自己的 ID。
	// 管理员不受限，user_id 留空表示查看全部。
	visibleUserID := int64(userID)
	if claims.Role != user.RoleAdmin {
		visibleUserID = claims.UserID
	}

	f := ListFilter{
		SortBy: c.Query("sort"),
		Order:  c.Query("order"),
		Limit:  limit,
		Offset: offset,
		UserID: visibleUserID,
	}

	result, err := h.svc.List(c.Request.Context(), f)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *Handler) get(c *gin.Context) {
	claims, ok := requireOrderClaims(c)
	if !ok {
		return
	}

	id, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}

	o, ok := h.loadAccessibleOrder(c, claims, id)
	if !ok {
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
