package middleware

import (
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// bucket 是令牌桶：tokens 是当前余额，last 是上次补充时间。
// 每过一段时间按速率补令牌，最多补到 burst。
type bucket struct {
	tokens float64
	last   time.Time
}

// Limiter 是"每个客户端一个令牌桶"的限流器。
// 平均速率 perSecond，允许瞬时突发 burst 个请求。
type Limiter struct {
	perSecond float64
	burst     float64

	mu      sync.Mutex
	buckets map[string]*bucket

	stop chan struct{}
	once sync.Once
}

func NewLimiter(perSecond float64, burst int) *Limiter {
	l := &Limiter{
		perSecond: perSecond,
		burst:     float64(burst),
		buckets:   make(map[string]*bucket),
		stop:      make(chan struct{}),
	}
	go l.cleanup()
	return l
}

// allow 是限流的核心：先按经过的时间补令牌，再判断够不够扣一个。
func (l *Limiter) allow(key string) bool {
	now := time.Now()

	l.mu.Lock()
	defer l.mu.Unlock()

	b, ok := l.buckets[key]
	if !ok {
		// 新客户端：给满桶，允许一上来就突发
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	}

	elapsed := now.Sub(b.last).Seconds()
	b.tokens = math.Min(l.burst, b.tokens+elapsed*l.perSecond)
	b.last = now

	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// cleanup 定期删掉长时间不活跃的桶，否则每个来访 IP 都会永久留一条记录。
func (l *Limiter) cleanup() {
	t := time.NewTicker(time.Minute)
	defer t.Stop()

	for {
		select {
		case <-t.C:
			cutoff := time.Now().Add(-10 * time.Minute)
			l.mu.Lock()
			for key, b := range l.buckets {
				if b.last.Before(cutoff) {
					delete(l.buckets, key)
				}
			}
			l.mu.Unlock()

		case <-l.stop:
			return
		}
	}
}

func (l *Limiter) Close() {
	l.once.Do(func() { close(l.stop) })
}

// Middleware 返回给 gin 用的处理函数。按客户端 IP 限流。
func (l *Limiter) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !l.allow(c.ClientIP()) {
			// 告诉客户端大概多久后再试：补一个令牌需要 1/perSecond 秒
			retry := 1.0
			if l.perSecond > 0 {
				retry = 1 / l.perSecond
			}
			c.Header("Retry-After", strconv.Itoa(int(math.Ceil(retry))))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "请求过于频繁，请稍后再试"})
			return
		}
		c.Next()
	}
}
