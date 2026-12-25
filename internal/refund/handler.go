package refund

import (
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"gindemo/internal/middleware"
	"gindemo/internal/platform/apperr"
	"gindemo/internal/platform/httpx"
	"gindemo/internal/platform/token"
	"gindemo/internal/user"
)

// Handler 负责解析 HTTP 输入、校验数据归属、把领域错误交给统一映射。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Register 挂登录用户可访问的退款路由（普通用户只能看到/操作自己的申请）。
func (h *Handler) Register(g *gin.RouterGroup) {
	g.GET("/refunds", h.list)
	g.GET("/refunds/:id", h.get)
	g.POST("/orders/:id/refunds", h.apply)
	g.POST("/refunds/:id/cancel", h.cancel)
}

// RegisterAdmin 挂管理员审核路由，调用方必须把它挂在管理员鉴权之后。
func (h *Handler) RegisterAdmin(g *gin.RouterGroup) {
	g.POST("/refunds/:id/approve", h.approve)
	g.POST("/refunds/:id/reject", h.reject)
}

// requireRefundClaims 取 RequireAuth 放进 gin.Context 的登录身份。
// 这些路由必须挂在 RequireAuth 后面；这里仍兜底 401，避免分组挂错时变成匿名可访问。
func requireRefundClaims(c *gin.Context) (*token.Claims, bool) {
	claims, ok := middleware.CurrentUser(c)
	if !ok || claims.UserID < 1 {
		httpx.RespondError(c, apperr.Unauthorized("未登录或登录已过期"))
		return nil, false
	}
	return claims, true
}

// loadAccessibleRefund 读取退款申请并校验归属：管理员可看全部，普通用户只能看自己的。
func (h *Handler) loadAccessibleRefund(c *gin.Context, claims *token.Claims, id int64) (*Refund, bool) {
	r, err := h.svc.Get(c.Request.Context(), id)
	if err != nil {
		httpx.RespondError(c, err)
		return nil, false
	}
	if claims.Role != user.RoleAdmin && r.UserID != claims.UserID {
		httpx.RespondError(c, apperr.Forbidden("无权访问该退款申请"))
		return nil, false
	}
	return r, true
}

func (h *Handler) list(c *gin.Context) {
	claims, ok := requireRefundClaims(c)
	if !ok {
		return
	}

	userID, err := httpx.QueryInt(c, "user_id")
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	orderID, err := httpx.QueryInt(c, "order_id")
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
	// 普通用户只能看自己的退款申请：忽略外部传的 user_id，强制改成自己的 ID。
	// 管理员不受限，user_id 留空表示查看全部。
	visibleUserID := int64(userID)
	if claims.Role != user.RoleAdmin {
		visibleUserID = claims.UserID
	}

	f := ListFilter{
		SortBy:  c.Query("sort"),
		Order:   c.Query("order"),
		Limit:   limit,
		Offset:  offset,
		Status:  c.Query("status"),
		UserID:  visibleUserID,
		OrderID: int64(orderID),
	}

	result, err := h.svc.List(c.Request.Context(), f)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *Handler) get(c *gin.Context) {
	claims, ok := requireRefundClaims(c)
	if !ok {
		return
	}

	id, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	r, ok := h.loadAccessibleRefund(c, claims, id)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, r)
}

type applyRequest struct {
	Reason string `json:"reason"`
}

// apply 为订单发起整单退款申请。普通用户只能对自己的订单申请，管理员可以代为申请。
func (h *Handler) apply(c *gin.Context) {
	claims, ok := requireRefundClaims(c)
	if !ok {
		return
	}

	orderID, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}

	var req applyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.RespondError(c, invalid("reason", "reason 不能为空"))
		return
	}

	r, err := h.svc.Apply(c.Request.Context(), ApplyInput{
		OrderID: orderID,
		ActorID: claims.UserID,
		IsAdmin: claims.Role == user.RoleAdmin,
		Reason:  req.Reason,
	})
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, r)
}

func (h *Handler) cancel(c *gin.Context) {
	claims, ok := requireRefundClaims(c)
	if !ok {
		return
	}

	id, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	if _, ok := h.loadAccessibleRefund(c, claims, id); !ok {
		return
	}

	r, err := h.svc.Cancel(c.Request.Context(), id, claims.UserID)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, r)
}

type noteRequest struct {
	Note string `json:"note"`
}

// approve 是管理员审核通过退款申请；note 可选。通过后订单变为 refunded 并回补库存。
func (h *Handler) approve(c *gin.Context) {
	claims, ok := requireRefundClaims(c)
	if !ok {
		return
	}

	id, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}

	var req noteRequest
	if err := bindOptionalJSON(c, &req); err != nil {
		httpx.RespondError(c, invalid("body", "请求体不是合法 JSON"))
		return
	}

	r, err := h.svc.Approve(c.Request.Context(), id, req.Note, claims.UserID)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, r)
}

// reject 是管理员驳回退款申请；必须在 body 的 note 里填写驳回原因。
func (h *Handler) reject(c *gin.Context) {
	claims, ok := requireRefundClaims(c)
	if !ok {
		return
	}

	id, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}

	var req noteRequest
	if err := bindOptionalJSON(c, &req); err != nil {
		httpx.RespondError(c, invalid("body", "请求体不是合法 JSON"))
		return
	}

	r, err := h.svc.Reject(c.Request.Context(), id, req.Note, claims.UserID)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, r)
}

// bindOptionalJSON 用于 note 可省略的审核接口：没有 body（或空 body）时保持零值，
// 其余 JSON 解析错误正常返回给调用方。
func bindOptionalJSON(c *gin.Context, dst any) error {
	if c.Request.Body == nil || c.Request.ContentLength == 0 {
		return nil
	}
	if err := c.ShouldBindJSON(dst); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// respondError 在公共映射之上补上退款域特有的状态冲突（409）。
func respondError(c *gin.Context, err error) {
	if errors.Is(err, ErrStatusConflict) {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	httpx.RespondError(c, err)
}
