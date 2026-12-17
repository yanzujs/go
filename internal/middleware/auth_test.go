package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"gindemo/internal/platform/token"
)

// fakeSessions 模拟会话存储，并记下中间件查的是哪个用户的哪个会话 ID。
type fakeSessions struct {
	active bool
	err    error
	calls  []sessionCall
}

type sessionCall struct {
	userID    int64
	sessionID string
}

func (f *fakeSessions) IsSessionActive(_ context.Context, userID int64, sessionID string) (bool, error) {
	f.calls = append(f.calls, sessionCall{userID: userID, sessionID: sessionID})
	if f.err != nil {
		return false, f.err
	}
	return f.active, nil
}

func TestRequireAuthRejectsMissingHeader(t *testing.T) {
	tm := token.NewManager([]byte("test-secret"), time.Hour)
	sessions := &fakeSessions{active: true}
	r := newTestEngine(RequireAuth(tm, sessions))

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d, 期望 %d", w.Code, http.StatusUnauthorized)
	}
	if len(sessions.calls) != 0 {
		t.Fatal("没有 token 时不应该去查会话")
	}
}

func TestRequireAuthRejectsNonBearerScheme(t *testing.T) {
	tm := token.NewManager([]byte("test-secret"), time.Hour)
	r := newTestEngine(RequireAuth(tm, &fakeSessions{active: true}))

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Token abc")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d, 期望 %d", w.Code, http.StatusUnauthorized)
	}
}

func TestRequireAuthRejectsInvalidToken(t *testing.T) {
	tm := token.NewManager([]byte("test-secret"), time.Hour)
	r := newTestEngine(RequireAuth(tm, &fakeSessions{active: true}))

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer 不是token")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d, 期望 %d", w.Code, http.StatusUnauthorized)
	}
}

func TestRequireAuthSetsClaims(t *testing.T) {
	tm := token.NewManager([]byte("test-secret"), time.Hour)
	raw, _, err := tm.Issue(42, "李四", "sid-1")
	if err != nil {
		t.Fatalf("签发失败: %v", err)
	}

	gin.SetMode(gin.TestMode)
	sessions := &fakeSessions{active: true}
	r := gin.New()
	r.Use(RequireAuth(tm, sessions))

	var gotUserID int64
	var gotName string
	r.GET("/x", func(c *gin.Context) {
		claims, ok := CurrentUser(c)
		if !ok {
			c.Status(http.StatusInternalServerError)
			return
		}
		gotUserID, gotName = claims.UserID, claims.Name
		c.Status(http.StatusOK)
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 %d", w.Code, http.StatusOK)
	}
	if gotUserID != 42 || gotName != "李四" {
		t.Fatalf("上下文里的身份 = (%d, %q), 期望 (42, 李四)", gotUserID, gotName)
	}
	// 必须拿 token 里的 jti 去核对当前会话，不能只看签名。
	if len(sessions.calls) != 1 || sessions.calls[0] != (sessionCall{userID: 42, sessionID: "sid-1"}) {
		t.Fatalf("会话校验调用 = %+v, 期望 userID=42 sessionID=sid-1", sessions.calls)
	}
}

// 同一账号又登录了一次：旧 token 签名没问题、也没过期，但已经不是当前会话，必须 401。
func TestRequireAuthRejectsTokenKickedByNewLogin(t *testing.T) {
	tm := token.NewManager([]byte("test-secret"), time.Hour)
	raw, _, err := tm.Issue(42, "李四", "旧会话")
	if err != nil {
		t.Fatalf("签发失败: %v", err)
	}

	reached := false
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequireAuth(tm, &fakeSessions{active: false}))
	r.GET("/x", func(c *gin.Context) {
		reached = true
		c.Status(http.StatusOK)
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusUnauthorized, w.Body)
	}
	if !strings.Contains(w.Body.String(), "其他设备登录") {
		t.Fatalf("被顶下线时应该给出明确原因: %s", w.Body)
	}
	if reached {
		t.Fatal("会话已失效的请求不应该进入业务 handler")
	}
}

// 会话存储故障时不能 fail open（放行），用 503 而不是假装未登录。
func TestRequireAuthFailsClosedWhenSessionCheckErrors(t *testing.T) {
	tm := token.NewManager([]byte("test-secret"), time.Hour)
	raw, _, err := tm.Issue(42, "李四", "sid-1")
	if err != nil {
		t.Fatalf("签发失败: %v", err)
	}

	r := newTestEngine(RequireAuth(tm, &fakeSessions{active: true, err: errors.New("db down")}))
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusServiceUnavailable, w.Body)
	}
}

func TestCurrentUserWithoutMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/x", func(c *gin.Context) {
		if _, ok := CurrentUser(c); ok {
			c.Status(http.StatusInternalServerError)
			return
		}
		c.Status(http.StatusOK)
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 %d", w.Code, http.StatusOK)
	}
}
