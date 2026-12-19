package token

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestIssueAndParseRoundTrip(t *testing.T) {
	m := NewManager([]byte("test-secret"), time.Hour)

	raw, exp, err := m.Issue(7, "张三", "admin", "sid-1")
	if err != nil {
		t.Fatalf("签发失败: %v", err)
	}
	if !exp.After(time.Now()) {
		t.Fatalf("过期时间 %v 应该在未来", exp)
	}

	claims, err := m.Parse(raw)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if claims.UserID != 7 || claims.Name != "张三" || claims.Role != "admin" {
		t.Fatalf("claims = %+v, 期望 uid=7 name=张三 role=admin", claims)
	}
	if claims.Subject != "7" {
		t.Fatalf("sub = %q, 期望 \"7\"", claims.Subject)
	}
	if claims.ID != "sid-1" {
		t.Fatalf("jti = %q, 期望 \"sid-1\"", claims.ID)
	}
}

// 单会话上线前签发的 token 没有 jti，无法核对当前会话，必须一律拒绝。
func TestParseRejectsTokenWithoutSessionID(t *testing.T) {
	now := time.Now()
	claims := Claims{
		UserID:    1,
		Name:      "旧 token",
		Subject:   "1",
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
	}
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("test-secret"))
	if err != nil {
		t.Fatalf("构造无 jti token 失败: %v", err)
	}

	m := NewManager([]byte("test-secret"), time.Hour)
	if _, err := m.Parse(raw); err == nil {
		t.Fatal("没有 jti 的 token 应该被拒绝")
	}
}

func TestParseRejectsExpiredToken(t *testing.T) {
	m := NewManager([]byte("test-secret"), -time.Second)

	raw, _, err := m.Issue(1, "过期", "user", "sid-1")
	if err != nil {
		t.Fatalf("签发失败: %v", err)
	}

	if _, err := m.Parse(raw); err == nil {
		t.Fatal("过期 token 应该被拒绝")
	}
}

func TestParseRejectsOtherSecret(t *testing.T) {
	issuer := NewManager([]byte("secret-a"), time.Hour)
	verifier := NewManager([]byte("secret-b"), time.Hour)

	raw, _, err := issuer.Issue(1, "x", "user", "sid-1")
	if err != nil {
		t.Fatalf("签发失败: %v", err)
	}

	if _, err := verifier.Parse(raw); err == nil {
		t.Fatal("换一把密钥后签名应该校验失败")
	}
}

func TestParseRejectsTamperedPayload(t *testing.T) {
	m := NewManager([]byte("test-secret"), time.Hour)

	raw, _, err := m.Issue(1, "x", "user", "sid-1")
	if err != nil {
		t.Fatalf("签发失败: %v", err)
	}

	// 把签名最后一个字符改掉一个比特，签名必错
	last := raw[len(raw)-1]
	replacement := byte('A')
	if last == replacement {
		replacement = 'B'
	}
	tampered := raw[:len(raw)-1] + string(replacement)

	if _, err := m.Parse(tampered); err == nil {
		t.Fatal("被篡改的 token 应该被拒绝")
	}
}

func TestParseRejectsNoneAlgorithm(t *testing.T) {
	// 攻击者常把 alg 改成 none 并去掉签名，期望服务端"不校验就是通过"
	unsigned, err := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{
		"uid": 1,
		"exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("构造 none token 失败: %v", err)
	}

	m := NewManager([]byte("test-secret"), time.Hour)
	if _, err := m.Parse(unsigned); err == nil {
		t.Fatal("alg=none 的 token 必须被拒绝")
	}
}
