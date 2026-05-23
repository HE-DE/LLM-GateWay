package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/control/auth"
)

func TestAdminRateLimiterBlocksAfterLimit(t *testing.T) {
	rdb := newFakeAdminRedis()
	limiter := NewAdminRateLimiter(rdb, AdminRateLimitConfig{
		LimitPerMinute: 2,
		Prefix:         "admin:ratelimit:test",
		Now:            fixedAdminRateLimitTime,
	})
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("user_id", "user-1")
	})
	router.Use(limiter.Require("user"))
	router.GET("/ok", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	assert.Equal(t, http.StatusNoContent, perform(router, "/ok").Code)
	assert.Equal(t, http.StatusNoContent, perform(router, "/ok").Code)
	assert.Equal(t, http.StatusTooManyRequests, perform(router, "/ok").Code)
}

func TestAdminRateLimiterUsesRuntimeLimitProviderAndFallsBack(t *testing.T) {
	rdb := newFakeAdminRedis()
	limit := int64(1)
	limiter := NewAdminRateLimiter(rdb, AdminRateLimitConfig{
		LimitPerMinute: 3,
		Prefix:         "admin:ratelimit:test",
		Now:            fixedAdminRateLimitTime,
		LimitProvider: func(context.Context) (int64, error) {
			return limit, nil
		},
	})
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("user_id", "user-1") })
	router.Use(limiter.Require("user"))
	router.GET("/ok", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	assert.Equal(t, http.StatusNoContent, perform(router, "/ok").Code)
	assert.Equal(t, http.StatusTooManyRequests, perform(router, "/ok").Code)

	rdb = newFakeAdminRedis()
	limiter = NewAdminRateLimiter(rdb, AdminRateLimitConfig{
		LimitPerMinute: 2,
		Prefix:         "admin:ratelimit:fallback",
		Now:            fixedAdminRateLimitTime,
		LimitProvider: func(context.Context) (int64, error) {
			return 0, errors.New("db unavailable")
		},
	})
	router = gin.New()
	router.Use(func(c *gin.Context) { c.Set("user_id", "user-1") })
	router.Use(limiter.Require("user"))
	router.GET("/ok", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	assert.Equal(t, http.StatusNoContent, perform(router, "/ok").Code)
	assert.Equal(t, http.StatusNoContent, perform(router, "/ok").Code)
	assert.Equal(t, http.StatusTooManyRequests, perform(router, "/ok").Code)
}

func TestAdminRateLimiterSetsTwoMinuteTTLOnFirstIncrement(t *testing.T) {
	rdb := newFakeAdminRedis()
	limiter := NewAdminRateLimiter(rdb, AdminRateLimitConfig{
		LimitPerMinute: 2,
		Prefix:         "admin:ratelimit:test",
		Now:            fixedAdminRateLimitTime,
	})
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("user_id", "user-1")
	})
	router.Use(limiter.Require("user"))
	router.GET("/ok", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	require.Equal(t, http.StatusNoContent, perform(router, "/ok").Code)
	key := "admin:ratelimit:test:user:user-1:202605211002"
	assert.EqualValues(t, 1, rdb.values[key])
	assert.Equal(t, 2*time.Minute, rdb.ttls[key])

	require.Equal(t, http.StatusNoContent, perform(router, "/ok").Code)
	assert.Equal(t, 2*time.Minute, rdb.ttls[key])
	assert.Equal(t, []string{key, key}, rdb.evalKeys)
	assert.Empty(t, rdb.incrKeys)
	assert.Empty(t, rdb.expireKeys)
}

func TestAdminRateLimiterUsesClientIPForLoginBucket(t *testing.T) {
	rdb := newFakeAdminRedis()
	limiter := NewAdminRateLimiter(rdb, AdminRateLimitConfig{
		LimitPerMinute: 1,
		Prefix:         "admin:ratelimit:test",
		Now:            fixedAdminRateLimitTime,
	})
	router := gin.New()
	router.Use(limiter.Require("login"))
	router.POST("/login", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	req := httptest.NewRequest(http.MethodPost, "/login", nil)
	req.RemoteAddr = "203.0.113.8:1234"
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusNoContent, w.Code)

	assert.EqualValues(t, 1, rdb.values["admin:ratelimit:test:login:203.0.113.8:202605211002"])
}

func TestAdminRateLimiterUsesJWTClaimsUserID(t *testing.T) {
	rdb := newFakeAdminRedis()
	jwtMgr := auth.NewJWTManager("test-secret", time.Hour)
	userID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	token, err := jwtMgr.Generate(userID, "admin", []string{"admin"})
	require.NoError(t, err)

	limiter := NewAdminRateLimiter(rdb, AdminRateLimitConfig{
		LimitPerMinute: 2,
		Prefix:         "admin:ratelimit:test",
		Now:            fixedAdminRateLimitTime,
	})
	router := gin.New()
	router.Use(auth.AuthMiddleware(jwtMgr))
	router.Use(limiter.Require("user"))
	router.GET("/ok", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	req := httptest.NewRequest(http.MethodGet, "/ok", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.RemoteAddr = "203.0.113.8:1234"
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusNoContent, w.Code)
	assert.EqualValues(t, 1, rdb.values["admin:ratelimit:test:user:11111111-1111-1111-1111-111111111111:202605211002"])
	assert.Zero(t, rdb.values["admin:ratelimit:test:user:203.0.113.8:202605211002"])
}

func TestAdminRateLimiterReturnsUnavailableWhenRedisFails(t *testing.T) {
	rdb := newFakeAdminRedis()
	rdb.err = errors.New("redis unavailable")
	limiter := NewAdminRateLimiter(rdb, AdminRateLimitConfig{
		LimitPerMinute: 2,
		Prefix:         "admin:ratelimit:test",
		Now:            fixedAdminRateLimitTime,
	})
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("user_id", "user-1")
	})
	router.Use(limiter.Require("user"))
	router.GET("/ok", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	w := perform(router, "/ok")
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.JSONEq(t, `{"error":"admin_rate_limit_unavailable"}`, w.Body.String())
}

func TestSecurityHeaders(t *testing.T) {
	router := gin.New()
	router.Use(SecurityHeaders())
	router.GET("/ok", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	w := perform(router, "/ok")

	assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	assert.Equal(t, "DENY", w.Header().Get("X-Frame-Options"))
	assert.Equal(t, "no-referrer", w.Header().Get("Referrer-Policy"))
	assert.Equal(t, "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'", w.Header().Get("Content-Security-Policy"))
}

func perform(router http.Handler, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func fixedAdminRateLimitTime() time.Time {
	return time.Date(2026, 5, 21, 10, 2, 0, 0, time.UTC)
}

type fakeAdminRedis struct {
	values     map[string]int64
	ttls       map[string]time.Duration
	evalKeys   []string
	incrKeys   []string
	expireKeys []string
	err        error
}

func newFakeAdminRedis() *fakeAdminRedis {
	return &fakeAdminRedis{
		values: make(map[string]int64),
		ttls:   make(map[string]time.Duration),
	}
}

func (r *fakeAdminRedis) Incr(ctx context.Context, key string) *redis.IntCmd {
	r.incrKeys = append(r.incrKeys, key)
	if r.err != nil {
		return redis.NewIntResult(0, r.err)
	}
	r.values[key]++
	return redis.NewIntResult(r.values[key], nil)
}

func (r *fakeAdminRedis) Expire(ctx context.Context, key string, expiration time.Duration) *redis.BoolCmd {
	r.expireKeys = append(r.expireKeys, key)
	if r.err != nil {
		return redis.NewBoolResult(false, r.err)
	}
	r.ttls[key] = expiration
	return redis.NewBoolResult(true, nil)
}

func (r *fakeAdminRedis) Eval(ctx context.Context, script string, keys []string, args ...interface{}) *redis.Cmd {
	if r.err != nil {
		return redis.NewCmdResult(nil, r.err)
	}
	if len(keys) != 1 || len(args) != 1 {
		return redis.NewCmdResult(nil, errors.New("unexpected eval arguments"))
	}
	key := keys[0]
	ttlSeconds, ok := args[0].(int)
	if !ok {
		return redis.NewCmdResult(nil, errors.New("unexpected ttl argument"))
	}
	r.evalKeys = append(r.evalKeys, key)
	r.values[key]++
	if r.values[key] == 1 {
		r.ttls[key] = time.Duration(ttlSeconds) * time.Second
	}
	return redis.NewCmdResult(r.values[key], nil)
}
