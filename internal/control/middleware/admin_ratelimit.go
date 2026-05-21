package middleware

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"

	"github.com/company/llm-gateway/internal/control/auth"
)

type adminRateLimitRedis interface {
	Eval(ctx context.Context, script string, keys []string, args ...interface{}) *redis.Cmd
}

const adminRateLimitScript = `
local count = redis.call("INCR", KEYS[1])
if count == 1 then
  redis.call("EXPIRE", KEYS[1], tonumber(ARGV[1]))
end
return count
`

type AdminRateLimitConfig struct {
	LimitPerMinute int64
	Prefix         string
	Now            func() time.Time
}

type AdminRateLimiter struct {
	redis adminRateLimitRedis
	cfg   AdminRateLimitConfig
}

func NewAdminRateLimiter(rdb adminRateLimitRedis, cfg AdminRateLimitConfig) *AdminRateLimiter {
	if cfg.LimitPerMinute <= 0 {
		cfg.LimitPerMinute = 60
	}
	if cfg.Prefix == "" {
		cfg.Prefix = "admin:ratelimit"
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &AdminRateLimiter{redis: rdb, cfg: cfg}
}

func (l *AdminRateLimiter) Require(bucket string) gin.HandlerFunc {
	return func(c *gin.Context) {
		identifier := l.identifier(c, bucket)
		key := l.cfg.Prefix + ":" + bucket + ":" + identifier + ":" + l.cfg.Now().UTC().Format("200601021504")

		count, err := l.redis.Eval(c.Request.Context(), adminRateLimitScript, []string{key}, int((2 * time.Minute).Seconds())).Int64()
		if err != nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "admin_rate_limit_unavailable"})
			return
		}
		if count > l.cfg.LimitPerMinute {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "admin_rate_limited"})
			return
		}

		c.Next()
	}
}

func (l *AdminRateLimiter) identifier(c *gin.Context, bucket string) string {
	if bucket == "login" {
		return c.ClientIP()
	}
	if claims := auth.GetClaims(c); claims != nil {
		return claims.UserID.String()
	}
	if userID, ok := c.Get("user_id"); ok {
		if s, ok := userID.(string); ok && s != "" {
			return s
		}
	}
	return c.ClientIP()
}
