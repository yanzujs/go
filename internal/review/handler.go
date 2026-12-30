package review

import (
	"errors"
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

// Register 挂登录用户可访问的评价路由：买家提交评价、查看评价。
func (h *Handler) Register(g *gin.RouterGroup) {
	g.GET("/reviews", h.list)
	g.GET("/reviews/:id", h.get)
	g.POST("/orders/:id/reviews", h.create)
	g.GET("/products/:id/reviews", h.listByProduct)
}

// RegisterAdmin 挂管理员审核路由，调用方必须把它挂在管理员鉴权之后。
func (h *Handler) RegisterAdmin(g *gin.RouterGroup) {
	g.PATCH("/reviews/:id/status", h.setStatus)
	g.PATCH("/reviews/:id/reply", h.reply)
}

// requireReviewClaims 取 RequireAuth 放进 gin.Context 的登录身份。
// 这些路由必须挂在 RequireAuth 后面；这里仍兜底 401，避免分组挂错时变成匿名可访问。
func requireReviewClaims(c *gin.Context) (*token.Claims, bool) {
	claims, ok := middleware.CurrentUser(c)
	if !ok || claims.UserID < 1 {
		httpx.RespondError(c, apperr.Unauthorized("未登录或登录已过期"))
		return nil, false
	}
	return claims, true
}

func (h *Handler) list(c *gin.Context) {
	claims, ok := requireReviewClaims(c)
	if !ok {
		return
	}

	userID, err := httpx.QueryInt(c, "user_id")
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	productID, err := httpx.QueryInt(c, "product_id")
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	orderID, err := httpx.QueryInt(c, "order_id")
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	rating, err := httpx.QueryInt(c, "rating")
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

	f := ListFilter{
		SortBy:    c.Query("sort"),
		Order:     c.Query("order"),
		Limit:     limit,
		Offset:    offset,
		UserID:    int64(userID),
		ProductID: int64(productID),
		OrderID:   int64(orderID),
		Status:    c.Query("status"),
		Rating:    rating,
	}

	// 普通用户只能看自己的评价：忽略外部传的 user_id，强制改成自己的 ID。
	// 管理员不受限，user_id 留空表示查看全部。
	if claims.Role != user.RoleAdmin {
		f.UserID = claims.UserID
	}

	page, err := h.svc.List(c.Request.Context(), f)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

func (h *Handler) get(c *gin.Context) {
	claims, ok := requireReviewClaims(c)
	if !ok {
		return
	}
	id, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	r, err := h.svc.Get(c.Request.Context(), id)
	if err != nil {
		respondError(c, err)
		return
	}
	if claims.Role != user.RoleAdmin && r.UserID != claims.UserID {
		httpx.RespondError(c, apperr.Forbidden("无权访问该评价"))
		return
	}
	c.JSON(http.StatusOK, r)
}

func (h *Handler) listByProduct(c *gin.Context) {
	if _, ok := requireReviewClaims(c); !ok {
		return
	}
	id, err := httpx.ParseID(c)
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
	page, err := h.svc.ListByProduct(c.Request.Context(), id, limit, offset)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

type createRequest struct {
	ProductID int64  `json:"product_id"`
	Rating    int    `json:"rating"`
	Content   string `json:"content"`
}

// create 是买家对自己的已完成订单提交评价。
func (h *Handler) create(c *gin.Context) {
	claims, ok := requireReviewClaims(c)
	if !ok {
		return
	}
	orderID, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}

	var req createRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.RespondError(c, invalid("body", "请求体不是合法 JSON"))
		return
	}

	r, err := h.svc.Create(c.Request.Context(), CreateInput{
		OrderID:   orderID,
		ProductID: req.ProductID,
		UserID:    claims.UserID,
		Rating:    req.Rating,
		Content:   req.Content,
	})
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, r)
}

type statusRequest struct {
	Status string `json:"status"`
}

// setStatus 是管理员隐藏 / 恢复展示一条评价。
func (h *Handler) setStatus(c *gin.Context) {
	if _, ok := requireReviewClaims(c); !ok {
		return
	}
	id, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	var req statusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.RespondError(c, invalid("status", "status 只支持 published、hidden"))
		return
	}
	r, err := h.svc.SetStatus(c.Request.Context(), id, req.Status)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, r)
}

type replyRequest struct {
	Reply string `json:"reply"`
}

// reply 是管理员回复一条评价。
func (h *Handler) reply(c *gin.Context) {
	claims, ok := requireReviewClaims(c)
	if !ok {
		return
	}
	id, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	var req replyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.RespondError(c, invalid("reply", "reply 不能为空"))
		return
	}
	r, err := h.svc.Reply(c.Request.Context(), id, req.Reply, claims.UserID)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, r)
}

// respondError 在公共映射之上补上评价域特有的状态冲突（409）。
func respondError(c *gin.Context, err error) {
	if errors.Is(err, ErrStatusConflict) {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	httpx.RespondError(c, err)
}
