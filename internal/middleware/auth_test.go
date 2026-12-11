package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"gindemo/internal/platform/token"
)

func TestRequireAuthRejectsMissingHeader(t *testing.T) {
	tm := token.NewManager([]byte("test-secret"), time.Hour)
	r := newTestEngine(RequireAuth(tm))

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d, 期望 %d", w.Code, http.StatusUnauthorized)
	}
}

func TestRequireAuthRejectsNonBearerScheme(t *testing.T) {
	tm := token.NewManager([]byte("test-secret"), time.Hour)
	r := newTestEngine(RequireAuth(tm))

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
	r := newTestEngine(RequireAuth(tm))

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
	raw, _, err := tm.Issue(42, "李四")
	if err != nil {
		t.Fatalf("签发失败: %v", err)
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequireAuth(tm))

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
