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

// fakeCredRepo 实现注册/登录需要的那两个方法。
type fakeCredRepo struct {
	user      *User
	hash      string
	err       error
	createErr error
	created   []createdUser // 记录注册时真正落库的用户名和哈希
}

type createdUser struct {
	username string
	hash     string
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

func (f *fakeCredRepo) CreateUser(_ context.Context, username, hash string) (*User, error) {
	if f.createErr != nil {
		return nil, f.createErr
	}
	if f.user != nil && f.user.Username == username {
		return nil, invalid("username", "用户名已被使用")
	}
	f.created = append(f.created, createdUser{username: username, hash: hash})
	return &User{ID: 2, Name: username, Username: username, Version: 1}, nil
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

func TestRegisterSuccess(t *testing.T) {
	repo := &fakeCredRepo{}
	r, _ := newAuthTestRouter(t, repo)

	w := do(r, http.MethodPost, "/api/auth/register", `{"username":"alice","password":"s3cret-pass"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusCreated, w.Body)
	}

	var res RegisterResult
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("解析响应失败: %v, body=%s", err, w.Body)
	}
	if res.User == nil || res.User.Username != "alice" {
		t.Fatalf("user = %+v, 期望 username=alice", res.User)
	}
	if strings.Contains(w.Body.String(), "password") {
		t.Fatalf("响应体泄露了密码相关字段: %s", w.Body)
	}

	// 落库的必须是 bcrypt 哈希，而且能用原密码验证通过
	if len(repo.created) != 1 {
		t.Fatalf("CreateUser 调用次数 = %d, 期望 1", len(repo.created))
	}
	got := repo.created[0]
	if got.username != "alice" {
		t.Fatalf("落库用户名 = %q", got.username)
	}
	if got.hash == "s3cret-pass" {
		t.Fatal("落库的是明文密码")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(got.hash), []byte("s3cret-pass")); err != nil {
		t.Fatalf("落库的哈希无法用原密码验证: %v", err)
	}
}

func TestRegisterDuplicateUsername(t *testing.T) {
	repo := newLoginFixture(t, "admin123")
	r, _ := newAuthTestRouter(t, repo)

	w := do(r, http.MethodPost, "/api/auth/register", `{"username":"admin","password":"whatever-1"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
	if !strings.Contains(w.Body.String(), "用户名已被使用") {
		t.Fatalf("错误提示不对: %s", w.Body)
	}
	if len(repo.created) != 0 {
		t.Fatal("重名时不应该落库")
	}
}

func TestRegisterValidation(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"缺字段", `{"username":"alice"}`},
		{"用户名为空", `{"username":"   ","password":"s3cret-pass"}`},
		{"用户名太短", `{"username":"ab","password":"s3cret-pass"}`},
		{"密码太短", `{"username":"alice","password":"1234567"}`},
		{"密码超过 72 字节", `{"username":"alice","password":"` + strings.Repeat("a", 73) + `"}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeCredRepo{}
			r, _ := newAuthTestRouter(t, repo)

			w := do(r, http.MethodPost, "/api/auth/register", tc.body)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
			}
			if len(repo.created) != 0 {
				t.Fatal("校验失败时不应该落库")
			}
		})
	}
}
