package middleware

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

// rateLimitKeyPrefix 给限流桶加命名空间，避免和缓存或别的服务撞 key。
const rateLimitKeyPrefix = "gindemo:ratelimit:"

// redisAllowScript 在 Redis 里原子完成"补令牌 + 扣令牌"。
// 时间用 Redis 服务器的 TIME（毫秒），多实例之间不依赖各自的本机时钟。
// KEYS[1] = 桶 key；ARGV[1] = burst；ARGV[2] = perSecond；ARGV[3] = TTL 毫秒。
var redisAllowScript = `
local t = redis.call('TIME')
local now = tonumber(t[1]) * 1000 + math.floor(tonumber(t[2]) / 1000)
local stored = redis.call('HMGET', KEYS[1], 'tokens', 'ts')
local tokens = tonumber(stored[1])
local ts = tonumber(stored[2])
if tokens == nil or ts == nil then
	tokens = tonumber(ARGV[1])
	ts = now
end
local elapsed = now - ts
if elapsed < 0 then elapsed = 0 end
tokens = math.min(tonumber(ARGV[1]), tokens + elapsed * tonumber(ARGV[2]) / 1000)
local allowed = 0
if tokens >= 1 then
	tokens = tokens - 1
	allowed = 1
end
redis.call('HSET', KEYS[1], 'tokens', tostring(tokens), 'ts', tostring(now))
redis.call('PEXPIRE', KEYS[1], ARGV[3])
return allowed
`

// RedisLimiter 把令牌桶放在 Redis 里，多实例共享同一份限流额度。
// Redis 请求期出错时降级到本进程的令牌桶，保证可用性（不会把所有流量拒掉）。
type RedisLimiter struct {
	rdb       *redis.Client
	perSecond float64
	burst     float64
	ttlMs     int64
	local     *Limiter
}

// NewRedisLimiter 连接 redisURL 并启动共享令牌桶。
// 和缓存一样在启动时探活：连不上直接返回错误，让 main 快速失败。
func NewRedisLimiter(ctx context.Context, redisURL string, perSecond float64, burst int) (*RedisLimiter, error) {
	if perSecond <= 0 || burst <= 0 {
		return nil, fmt.Errorf("限流参数必须大于 0: perSecond=%v burst=%d", perSecond, burst)
	}

	opt, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, fmt.Errorf("解析 REDIS_URL（限流）: %w", err)
	}
	rdb := redis.NewClient(opt)

	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := rdb.Ping(pingCtx).Err(); err != nil {
		_ = rdb.Close()
		return nil, fmt.Errorf("连接 Redis（限流）: %w", err)
	}

	return &RedisLimiter{
		rdb:       rdb,
		perSecond: perSecond,
		burst:     float64(burst),
		ttlMs:     bucketTTL(perSecond, burst).Milliseconds(),
		local:     NewLimiter(perSecond, burst),
	}, nil
}

// bucketTTL 是桶闲置后的自动清理时间：至少 10 分钟，且足够把整桶补满。
func bucketTTL(perSecond float64, burst int) time.Duration {
	ttl := 10 * time.Minute
	if perSecond > 0 {
		if refill := time.Duration(math.Ceil(float64(burst)/perSecond)) * time.Second; refill > ttl {
			ttl = refill
		}
	}
	return ttl
}

func (l *RedisLimiter) allow(ctx context.Context, key string) bool {
	res, err := l.rdb.Eval(ctx, redisAllowScript, []string{rateLimitKeyPrefix + key}, l.burst, l.perSecond, l.ttlMs).Int64()
	if err != nil || (res != 0 && res != 1) {
		// 限流是保护措施，不是业务数据源：Redis 挂了不能拒掉所有请求，
		// 降级为每个实例自己的令牌桶（比全局额度宽松，但服务仍可用）。
		return l.local.allow(key)
	}
	return res == 1
}

func (l *RedisLimiter) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !l.allow(c.Request.Context(), c.ClientIP()) {
			c.Header("Retry-After", retryAfterSeconds(l.perSecond))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "请求过于频繁，请稍后再试"})
			return
		}
		c.Next()
	}
}

// Close 同时关闭 Redis 客户端和降级用的本地清理 goroutine。
func (l *RedisLimiter) Close() {
	_ = l.rdb.Close()
	l.local.Close()
}

func retryAfterSeconds(perSecond float64) string {
	retry := 1.0
	if perSecond > 0 {
		retry = 1 / perSecond
	}
	return strconv.Itoa(int(math.Ceil(retry)))
}
