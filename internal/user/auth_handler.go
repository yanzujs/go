package user

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"gindemo/internal/platform/httpx"
)

// AuthHandler 负责登录和注册两个入口：读 JSON → 调 service → 回响应。
type AuthHandler struct {
	svc *AuthService
}

func NewAuthHandler(svc *AuthService) *AuthHandler {
	return &AuthHandler{svc: svc}
}

// Register 挂在"公开"分组上：登录本身当然不能要求先登录。
func (h *AuthHandler) Register(g *gin.RouterGroup) {
	g.POST("/auth/login", h.login)
	g.POST("/auth/register", h.register)
}

type loginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type registerRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

func (h *AuthHandler) login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.RespondError(c, invalid("body", "username 和 password 不能为空"))
		return
	}

	res, err := h.svc.Login(c.Request.Context(), req.Username, req.Password)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *AuthHandler) register(c *gin.Context) {
	var req registerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.RespondError(c, invalid("body", "username 和 password 不能为空"))
		return
	}

	res, err := h.svc.Register(c.Request.Context(), req.Username, req.Password)
	if err != nil {
		httpx.RespondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, res)
}
