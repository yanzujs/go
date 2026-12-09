package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func doFrom(r http.Handler, ip string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.RemoteAddr = ip + ":12345"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestRateLimitAllowsBurstThenRejects(t *testing.T) {
	l := NewLimiter(1, 2) // 每秒补 1 个，最多存 2 个
	t.Cleanup(l.Close)
	r := newTestEngine(l.Middleware())

	for i := 0; i < 2; i++ {
		if w := doFrom(r, "10.0.0.1"); w.Code != http.StatusOK {
			t.Fatalf("第 %d 个请求应通过, 状态码 = %d", i+1, w.Code)
		}
	}

	w := doFrom(r, "10.0.0.1")
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("状态码 = %d, 期望 %d", w.Code, http.StatusTooManyRequests)
	}
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("429 响应应带 Retry-After")
	}
}

func TestRateLimitIsPerClient(t *testing.T) {
	l := NewLimiter(1, 1)
	t.Cleanup(l.Close)
	r := newTestEngine(l.Middleware())

	if w := doFrom(r, "10.0.0.1"); w.Code != http.StatusOK {
		t.Fatalf("A 的第一个请求应通过, 状态码 = %d", w.Code)
	}
	if w := doFrom(r, "10.0.0.1"); w.Code != http.StatusTooManyRequests {
		t.Fatalf("A 的第二个请求应被限流, 状态码 = %d", w.Code)
	}
	// 另一个 IP 有自己的桶，不受 A 影响
	if w := doFrom(r, "10.0.0.2"); w.Code != http.StatusOK {
		t.Fatalf("B 不应被 A 的限流影响, 状态码 = %d", w.Code)
	}
}

func TestRateLimitRefillsOverTime(t *testing.T) {
	l := NewLimiter(200, 1) // 每秒 200 个 → 50ms 补 10 个
	t.Cleanup(l.Close)
	r := newTestEngine(l.Middleware())

	if w := doFrom(r, "10.0.0.1"); w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d", w.Code)
	}
	if w := doFrom(r, "10.0.0.1"); w.Code != http.StatusTooManyRequests {
		t.Fatalf("桶空后应被限流, 状态码 = %d", w.Code)
	}

	time.Sleep(50 * time.Millisecond)

	if w := doFrom(r, "10.0.0.1"); w.Code != http.StatusOK {
		t.Fatalf("令牌补充后应恢复, 状态码 = %d", w.Code)
	}
}
