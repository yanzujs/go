package user

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
)

// newTestRedisCache 起一个进程内的 Redis（miniredis），
// 不用装任何外部服务就能测 Redis 实现。
func newTestRedisCache(t *testing.T, ttl time.Duration) (*redisCache, *miniredis.Miniredis) {
	t.Helper()

	mr := miniredis.RunT(t)
	c, err := newRedisCache(context.Background(), "redis://"+mr.Addr(), ttl)
	if err != nil {
		t.Fatalf("初始化 redisCache 失败: %v", err)
	}
	t.Cleanup(c.Close)
	return c, mr
}

func TestRedisCacheSetGet(t *testing.T) {
	c, _ := newTestRedisCache(t, time.Minute)
	ctx := context.Background()

	c.Set(ctx, &User{ID: 7, Name: "alice", Version: 2})

	u, ok := c.Get(ctx, 7)
	if !ok {
		t.Fatal("应该命中缓存")
	}
	if u.Name != "alice" || u.Version != 2 || u.ID != 7 {
		t.Fatalf("缓存内容不对: %+v", u)
	}
}

func TestRedisCacheUsesNamespacedKey(t *testing.T) {
	c, mr := newTestRedisCache(t, time.Minute)

	c.Set(context.Background(), &User{ID: 7, Name: "alice"})

	if !mr.Exists("gindemo:user:7") {
		t.Fatalf("key 不符合预期, keys=%v", mr.Keys())
	}
}

func TestRedisCacheMiss(t *testing.T) {
	c, _ := newTestRedisCache(t, time.Minute)

	if _, ok := c.Get(context.Background(), 99); ok {
		t.Fatal("不存在的 key 不应命中")
	}
}

func TestRedisCacheExpires(t *testing.T) {
	c, mr := newTestRedisCache(t, 30*time.Second)
	ctx := context.Background()

	c.Set(ctx, &User{ID: 1, Name: "alice"})
	mr.FastForward(31 * time.Second) // 手动让 miniredis 的时间前进

	if _, ok := c.Get(ctx, 1); ok {
		t.Fatal("TTL 到期后不应命中")
	}
}

func TestRedisCacheDelete(t *testing.T) {
	c, mr := newTestRedisCache(t, time.Minute)
	ctx := context.Background()

	c.Set(ctx, &User{ID: 1, Name: "alice"})
	c.Delete(ctx, 1)

	if _, ok := c.Get(ctx, 1); ok {
		t.Fatal("删除后不应命中")
	}
	if mr.Exists("gindemo:user:1") {
		t.Fatal("Redis 里的 key 应该被删掉")
	}
}

// 脏数据（不是合法 JSON）应该当 miss，而不是让接口报错。
func TestRedisCacheCorruptValue(t *testing.T) {
	c, mr := newTestRedisCache(t, time.Minute)

	mr.Set("gindemo:user:1", "not-json")

	if _, ok := c.Get(context.Background(), 1); ok {
		t.Fatal("非法 JSON 不应命中")
	}
}

// Redis 挂了：缓存读写都应该退化成 miss / 无操作，不能把请求带崩。
func TestRedisCacheDegradesWhenDown(t *testing.T) {
	c, mr := newTestRedisCache(t, time.Minute)
	c.Set(context.Background(), &User{ID: 1, Name: "alice"})

	mr.Close() // 模拟 Redis 宕机

	if _, ok := c.Get(context.Background(), 1); ok {
		t.Fatal("Redis 不可用时应该返回 miss")
	}
	// 不应 panic
	c.Set(context.Background(), &User{ID: 2, Name: "bob"})
	c.Delete(context.Background(), 1)
}

func TestNewRedisCacheBadURL(t *testing.T) {
	if _, err := newRedisCache(context.Background(), "not-a-redis-url", time.Minute); err == nil {
		t.Fatal("非法 URL 应该返回错误")
	}
}

func TestNewCacheFallsBackToMemory(t *testing.T) {
	c, err := NewCache(context.Background(), "")
	if err != nil {
		t.Fatalf("空 REDIS_URL 不应该报错: %v", err)
	}
	defer c.Close()

	if _, ok := c.(*memCache); !ok {
		t.Fatalf("期望 memCache, 实际 %T", c)
	}
}
