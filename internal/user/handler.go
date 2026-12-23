package user

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"gindemo/internal/middleware"
	"gindemo/internal/platform/apperr"
	"gindemo/internal/platform/httpx"
)

// Handler 是唯一 import gin 的地方：负责解析 HTTP 输入、把领域错误翻成状态码。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Register 挂所有登录用户都能访问的路由：只能看自己的资料。
func (h *Handler) Register(g *gin.RouterGroup) {
	g.GET("/users/me", h.getCurrentUserInfo)
}

// RegisterAdmin 挂用户管理路由。调用方必须把 g 挂在管理员鉴权之后，
// 否则这些接口仍然谁都能调。
func (h *Handler) RegisterAdmin(g *gin.RouterGroup) {
	g.GET("/users", h.list)
	g.POST("/users", h.create)
	g.POST("/users/batch", h.createBatch)
	g.GET("/users/:id", h.get)
	g.PATCH("/users/:id", h.update)
	g.PATCH("/users/:id/role", h.updateRole)
	g.DELETE("/users/:id", h.delete)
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

// getCurrentUserInfo 返回当前 token 对应的用户，前端刷新页面后用它恢复身份。
// id 不来自路径，来自 RequireAuth 校验过、放进 gin.Context 的 claims。
func (h *Handler) getCurrentUserInfo(c *gin.Context) {
	claims, ok := middleware.CurrentUser(c)
	if !ok {
		// 正常挂在 RequireAuth 后面走不到这里；单独测 handler 或换分组挂载时兜底。
		httpx.RespondError(c, apperr.Unauthorized("未登录或登录已过期"))
		return
	}

	u, err := h.svc.Get(c.Request.Context(), claims.UserID)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	c.JSON(http.StatusOK, u)
}

// createRequest 是 HTTP 入参，binding tag 留在这一层，
// 领域模型 User 不需要知道"什么是 JSON 绑定"。
// username/password/role 是可选的：都为空时走原来的"纯姓名记录"路径，
// 要建可登录账号时填 username + password（role 可选，默认 user）。
type createRequest struct {
	Name     string `json:"name" binding:"required"`
	Username string `json:"username"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

func (h *Handler) create(c *gin.Context) {
	var req createRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.RespondError(c, invalid("name", "name 不能为空"))
		return
	}

	var (
		u   *User
		err error
	)
	if req.Username == "" && req.Password == "" && req.Role == "" {
		u, err = h.svc.Create(c.Request.Context(), req.Name)
	} else {
		u, err = h.svc.CreateAccount(c.Request.Context(), CreateAccountInput{
			Name:     req.Name,
			Username: req.Username,
			Password: req.Password,
			Role:     req.Role,
		})
	}
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, u)
}

// updateRequest 用指针区分"没传"和"传了零值"。
// 这是 Go 里表达可选字段的常用手法：nil = 未提供。
// version 也是必填：客户端必须带上自己看到的版本号，否则无法做乐观锁。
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

	u, err := h.svc.Update(c.Request.Context(), id, *req.Name, *req.Version)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	c.JSON(http.StatusOK, u)
}

type updateRoleRequest struct {
	Role    *string `json:"role"`
	Version *int64  `json:"version"`
}

// updateRole 允许管理员修改用户角色。它和改姓名的 PATCH /users/:id 分开，
// 是为了让通用更新接口永远无法改角色（避免以后误放开提权入口）。
func (h *Handler) updateRole(c *gin.Context) {
	id, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}

	var req updateRoleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.RespondError(c, invalid("body", "请求体不是合法 JSON"))
		return
	}
	if req.Role == nil {
		httpx.RespondError(c, invalid("role", "role 不能为空"))
		return
	}
	if req.Version == nil {
		httpx.RespondError(c, invalid("version", "version 不能为空"))
		return
	}

	u, err := h.svc.UpdateRole(c.Request.Context(), id, *req.Role, *req.Version)
	if err != nil {
		httpx.RespondError(c, err)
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
		httpx.RespondError(c, invalid("names", "names 不能为空"))
		return
	}

	users, err := h.svc.CreateBatch(c.Request.Context(), req.Names)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"count": len(users), "data": users})
}

func (h *Handler) get(c *gin.Context) {
	id, err := httpx.ParseID(c)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}

	u, err := h.svc.Get(c.Request.Context(), id)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	c.JSON(http.StatusOK, u)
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
