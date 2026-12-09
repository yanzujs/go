package user

import (
	"context"
	"sync"
	"time"
)

// cacheTTL 是单个用户缓存的存活时间。
// TTL 是缓存一致性的兜底：即使别的实例直接改了库，最多 30 秒后也能读到新值。
// 进程内缓存没有 TTL 就会永久脏读；Redis 缓存同理。
const cacheTTL = 30 * time.Second

// cacheStore 是缓存抽象。Service 只依赖这四个方法，
// 至于背后是进程内 map 还是 Redis，由 main 在启动时决定。
type cacheStore interface {
	Get(ctx context.Context, id int64) (User, bool)
	Set(ctx context.Context, u *User)
	Delete(ctx context.Context, id int64)
	Close()
}

// NewCache 按配置选择缓存实现：
//   - redisURL 为空：进程内缓存，单机开发够用；
//   - 配了 REDIS_URL：Redis 缓存，多实例共享同一份数据。
//
// 连不上 Redis 会直接返回错误，让服务启动失败（fail fast），
// 而不是带病运行到第一个请求才发现配置写错。
func NewCache(ctx context.Context, redisURL string) (cacheStore, error) {
	if redisURL == "" {
		return newMemCache(cacheTTL), nil
	}
	return newRedisCache(ctx, redisURL, cacheTTL)
}

// cacheEntry 是缓存里的一格：值 + 过期时间。
type cacheEntry struct {
	user      User
	expiresAt time.Time
}

// memCache 是进程内缓存，每个实例各有一份。
// 所有字段的并发访问都由 mu 保护：Go 的 map 不是并发安全的，
// 两个 goroutine 同时读写会直接触发 runtime 的 fatal error（不是 panic，recover 不了）。
type memCache struct {
	ttl time.Duration

	mu    sync.RWMutex
	items map[int64]cacheEntry

	stop chan struct{} // 关闭信号，给后台清理 goroutine 用
	once sync.Once     // Close 可以被调用多次，只真正关闭一次
}

func newMemCache(ttl time.Duration) *memCache {
	c := &memCache{
		ttl:   ttl,
		items: make(map[int64]cacheEntry),
		stop:  make(chan struct{}),
	}
	go c.sweep()
	return c
}

// Get 读缓存。返回 User 的值拷贝，调用方改不到缓存里的数据。
func (c *memCache) Get(_ context.Context, id int64) (User, bool) {
	c.mu.RLock()
	e, ok := c.items[id]
	c.mu.RUnlock()

	if !ok {
		return User{}, false
	}
	if time.Now().After(e.expiresAt) {
		// 过期就顺手删掉。这里不能拿着 RLock 去写 map，所以要重新拿写锁。
		c.Delete(context.Background(), id)
		return User{}, false
	}
	return e.user, true
}

func (c *memCache) Set(_ context.Context, u *User) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items[u.ID] = cacheEntry{user: *u, expiresAt: time.Now().Add(c.ttl)}
}

func (c *memCache) Delete(_ context.Context, id int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.items, id)
}

// sweep 周期性清掉过期条目，避免没人访问的 key 永远占着内存。
// 这是 Go 里最常见的后台任务写法：for + select + ticker + stop。
func (c *memCache) sweep() {
	interval := c.ttl / 2
	if interval <= 0 {
		interval = time.Second
	}

	t := time.NewTicker(interval)
	defer t.Stop()

	for {
		select {
		case <-t.C:
			now := time.Now()
			c.mu.Lock()
			for id, e := range c.items {
				if now.After(e.expiresAt) {
					delete(c.items, id)
				}
			}
			c.mu.Unlock()

		case <-c.stop:
			return // 必须 return，否则 goroutine 泄漏
		}
	}
}

// Close 停掉后台 goroutine。配合 defer 使用，保证进程退出前不泄漏。
func (c *memCache) Close() {
	c.once.Do(func() { close(c.stop) })
}
