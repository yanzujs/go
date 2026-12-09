package user

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestCacheSetGet(t *testing.T) {
	c := newMemCache(time.Minute)
	t.Cleanup(c.Close)
	ctx := context.Background()

	c.Set(ctx, &User{ID: 1, Name: "alice", Version: 3})

	u, ok := c.Get(ctx, 1)
	if !ok {
		t.Fatal("应该命中缓存")
	}
	if u.Name != "alice" || u.Version != 3 {
		t.Fatalf("缓存内容不对: %+v", u)
	}
}

func TestCacheMiss(t *testing.T) {
	c := newMemCache(time.Minute)
	t.Cleanup(c.Close)
	ctx := context.Background()

	if _, ok := c.Get(ctx, 99); ok {
		t.Fatal("不存在的 key 不应命中")
	}
}

func TestCacheExpires(t *testing.T) {
	c := newMemCache(20 * time.Millisecond)
	t.Cleanup(c.Close)
	ctx := context.Background()

	c.Set(ctx, &User{ID: 1, Name: "alice"})
	time.Sleep(40 * time.Millisecond)

	if _, ok := c.Get(ctx, 1); ok {
		t.Fatal("过期后不应命中")
	}
}

func TestCacheDelete(t *testing.T) {
	c := newMemCache(time.Minute)
	t.Cleanup(c.Close)
	ctx := context.Background()

	c.Set(ctx, &User{ID: 1, Name: "alice"})
	c.Delete(ctx, 1)

	if _, ok := c.Get(ctx, 1); ok {
		t.Fatal("删除后不应命中")
	}
}

// Close 可能被 defer 和显式调用各触发一次，必须幂等，
// 否则 close 已关闭的 channel 会 panic。
func TestCacheCloseIdempotent(t *testing.T) {
	c := newMemCache(time.Minute)
	c.Close()
	c.Close()
}

// 这条测试要在 go test -race 下跑才有意义：
// 它让多个 goroutine 同时读写同一个 map，验证锁真的起作用。
func TestCacheConcurrentAccess(t *testing.T) {
	c := newMemCache(time.Minute)
	t.Cleanup(c.Close)
	ctx := context.Background()

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		id := int64(i)
		wg.Add(2)
		go func() {
			defer wg.Done()
			c.Set(ctx, &User{ID: id, Name: "x"})
		}()
		go func() {
			defer wg.Done()
			c.Get(ctx, id)
		}()
	}
	wg.Wait()
}

// go test -bench=. -benchmem
func BenchmarkCacheGetParallel(b *testing.B) {
	c := newMemCache(time.Minute)
	defer c.Close()
	ctx := context.Background()
	c.Set(ctx, &User{ID: 1, Name: "alice", Version: 1})

	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			c.Get(ctx, 1)
		}
	})
}
