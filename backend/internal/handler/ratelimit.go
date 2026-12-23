package handler

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

type rateEntry struct {
	count int
	reset time.Time
}

type rateLimiter struct {
	mu      sync.Mutex
	entries map[string]rateEntry
	limit   int
	window  time.Duration
}

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{
		entries: make(map[string]rateEntry),
		limit:   limit,
		window:  window,
	}
}

func (l *rateLimiter) allow(key string) bool {
	now := time.Now()

	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.entries) >= 4096 {
		for itemKey, entry := range l.entries {
			if now.After(entry.reset) {
				delete(l.entries, itemKey)
			}
		}
		// 仍然超限时淘汰部分条目，保证内存有上界。
		for itemKey := range l.entries {
			if len(l.entries) < 2048 {
				break
			}
			delete(l.entries, itemKey)
		}
	}

	entry, exists := l.entries[key]
	if !exists || now.After(entry.reset) {
		l.entries[key] = rateEntry{count: 1, reset: now.Add(l.window)}
		return true
	}
	if entry.count >= l.limit {
		return false
	}
	entry.count++
	l.entries[key] = entry
	return true
}

var (
	redisRateClient atomic.Pointer[redis.Client]
	rateNamespace   uint64
)

// redisRateScript 在同一原子操作中完成计数与过期设置，避免 INCR 后进程退出导致键永不过期。
var redisRateScript = redis.NewScript(`
local current = redis.call("INCR", KEYS[1])
if current == 1 then
  redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
return current
`)

// ConfigureRedisRateLimit 初始化可选的 Redis 共享限流；地址为空时保持内存限流。
func ConfigureRedisRateLimit(addr, password string, database int) error {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil
	}

	client := redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: password,
		DB:       database,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return err
	}
	if prev := redisRateClient.Swap(client); prev != nil {
		_ = prev.Close()
	}
	return nil
}

// CloseRedisRateLimit 关闭共享限流客户端。
func CloseRedisRateLimit() {
	if prev := redisRateClient.Swap(nil); prev != nil {
		_ = prev.Close()
	}
}

func redisAllow(ctx context.Context, client *redis.Client, key string, limit int, window time.Duration) (bool, error) {
	if client == nil {
		return false, fmt.Errorf("redis rate limit disabled")
	}
	value, err := redisRateScript.Run(ctx, client, []string{key}, window.Milliseconds()).Int64()
	if err != nil {
		return false, err
	}
	return value <= int64(limit), nil
}

// rateLimit 启用 Redis 时优先直走 Redis（跳过本地互斥锁）；仅在未配置 Redis 或 Redis 异常时回退本地内存限流。
func rateLimit(limit int, window time.Duration) gin.HandlerFunc {
	limiter := newRateLimiter(limit, window)
	namespace := fmt.Sprintf(
		"chainproof:ratelimit:%d:%d:%d",
		limit,
		window.Milliseconds(),
		atomic.AddUint64(&rateNamespace, 1),
	)

	return func(c *gin.Context) {
		ip := c.ClientIP()
		allowed := false
		if client := redisRateClient.Load(); client != nil {
			ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
			redisResult, err := redisAllow(ctx, client, namespace+":"+ip, limit, window)
			cancel()
			if err == nil {
				allowed = redisResult
			} else {
				allowed = limiter.allow(ip)
			}
		} else {
			allowed = limiter.allow(ip)
		}
		if !allowed {
			fail(c, http.StatusTooManyRequests, 42901, "请求过于频繁，请稍后再试")
			return
		}
		c.Next()
	}
}
