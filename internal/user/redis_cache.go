package user

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// userKey 给 key 加命名空间，避免和别的业务/服务撞 key。
// 多实例部署时，所有实例用同一套 key 规则才能共享缓存。
func userKey(id int64) string {
	return "gindemo:user:" + strconv.FormatInt(id, 10)
}

// redisCache 把缓存放在 Redis 里：多实例共享、重启不丢、容量不受单机内存限制。
// 代价是每次读写都要走一次网络（通常 < 1ms，但比进程内 map 慢）。
type redisCache struct {
	rdb *redis.Client
	ttl time.Duration
}

func newRedisCache(ctx context.Context, url string, ttl time.Duration) (*redisCache, error) {
	opt, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("解析 REDIS_URL: %w", err)
	}

	rdb := redis.NewClient(opt)

	// 启动时探活：配置写错、Redis 没起，都在启动阶段暴露。
	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := rdb.Ping(pingCtx).Err(); err != nil {
		_ = rdb.Close()
		return nil, fmt.Errorf("连接 Redis: %w", err)
	}

	return &redisCache{rdb: rdb, ttl: ttl}, nil
}

// Get 读缓存。任何 Redis 故障都当成 miss：
// 缓存是加速手段，不是数据源，Redis 挂了应该退化成直接查库，而不是让接口 500。
func (c *redisCache) Get(ctx context.Context, id int64) (User, bool) {
	data, err := c.rdb.Get(ctx, userKey(id)).Bytes()
	if err != nil {
		// redis.Nil = key 不存在；其它错误 = 网络/超时/序列化问题。
		// 两种情况都返回 miss，由 Service 回源数据库。
		return User{}, false
	}

	var u User
	if err := json.Unmarshal(data, &u); err != nil {
		// 脏数据（比如别的手写坏了 key）也当 miss，下一次 Set 会覆盖
		return User{}, false
	}
	return u, true
}

// Set 写缓存。失败只影响性能，不影响正确性，所以不返回错误。
func (c *redisCache) Set(ctx context.Context, u *User) {
	data, err := json.Marshal(u)
	if err != nil {
		return
	}
	_ = c.rdb.Set(ctx, userKey(u.ID), data, c.ttl).Err()
}

// Delete 删缓存。更新/删除用户后调用，保证读请求不会吃到旧值。
func (c *redisCache) Delete(ctx context.Context, id int64) {
	_ = c.rdb.Del(ctx, userKey(id)).Err()
}

func (c *redisCache) Close() {
	_ = c.rdb.Close()
}
