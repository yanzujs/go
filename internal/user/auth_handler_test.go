package user

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"gindemo/internal/platform/token"
)

// fakeCredRepo 只实现登录需要的那一个方法。
type fakeCredRepo struct {
	user *User
	hash string
	err  error
}

func (f *fakeCredRepo) GetByUsername(_ context.Context, username string) (*User, string, error) {
	if f.err != nil {
		return nil, "", f.err
	}
	if f.user == nil || f.user.Username != username {
		return nil, "", ErrNotFound
	}
	return f.user, f.hash, nil
}

func newAuthTestRouter(t *testing.T, repo credentialRepo) (*gin.Engine, *token.Manager) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	tm := token.NewManager([]byte("test-secret"), time.Hour)

	r := gin.New()
	NewAuthHandler(NewAuthService(repo, tm)).Register(r.Group("/api"))
	return r, tm
}

func newLoginFixture(t *testing.T, password string) *fakeCredRepo {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("生成哈希失败: %v", err)
	}
	return &fakeCredRepo{
		user: &User{ID: 1, Name: "管理员", Username: "admin", Version: 1},
		hash: string(hash),
	}
}

func TestLoginSuccess(t *testing.T) {
	r, tm := newAuthTestRouter(t, newLoginFixture(t, "admin123"))

	w := do(r, http.MethodPost, "/api/auth/login", `{"username":"admin","password":"admin123"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusOK, w.Body)
	}

	var res LoginResult
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("解析响应失败: %v, body=%s", err, w.Body)
	}
	if res.Token == "" {
		t.Fatal("token 不应该为空")
	}
	if res.User == nil || res.User.Username != "admin" {
		t.Fatalf("user = %+v, 期望 username=admin", res.User)
	}

	claims, err := tm.Parse(res.Token)
	if err != nil {
		t.Fatalf("响应里的 token 应该能被校验: %v", err)
	}
	if claims.UserID != 1 || claims.Name != "管理员" {
		t.Fatalf("claims = %+v", claims)
	}

	// 密码哈希绝不能出现在响应里
	if strings.Contains(w.Body.String(), "password") {
		t.Fatalf("响应体泄露了密码相关字段: %s", w.Body)
	}
}

func TestLoginWrongPassword(t *testing.T) {
	r, _ := newAuthTestRouter(t, newLoginFixture(t, "admin123"))

	w := do(r, http.MethodPost, "/api/auth/login", `{"username":"admin","password":"wrong"}`)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusUnauthorized, w.Body)
	}
	if !strings.Contains(w.Body.String(), "用户名或密码错误") {
		t.Fatalf("错误提示不对: %s", w.Body)
	}
}

func TestLoginUnknownUser(t *testing.T) {
	r, _ := newAuthTestRouter(t, newLoginFixture(t, "admin123"))

	w := do(r, http.MethodPost, "/api/auth/login", `{"username":"nobody","password":"admin123"}`)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusUnauthorized, w.Body)
	}
}

func TestLoginMissingFields(t *testing.T) {
	r, _ := newAuthTestRouter(t, newLoginFixture(t, "admin123"))

	w := do(r, http.MethodPost, "/api/auth/login", `{"username":"admin"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestLoginBlankUsername(t *testing.T) {
	r, _ := newAuthTestRouter(t, newLoginFixture(t, "admin123"))

	w := do(r, http.MethodPost, "/api/auth/login", `{"username":"   ","password":"admin123"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}
