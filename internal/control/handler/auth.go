package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"

	"github.com/company/llm-gateway/internal/control/auth"
	"github.com/company/llm-gateway/internal/repo"
)

type LoginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type LoginResponse struct {
	Token    string `json:"token"`
	Username string `json:"username"`
	UserID   string `json:"user_id"`
}

type RedisLoginLimiter struct {
	redis     *redis.Client
	threshold int64
	ttl       time.Duration
}

type AuthHandler struct {
	jwtMgr         *auth.JWTManager
	repo           *repo.Queries
	limiter        *RedisLoginLimiter
	sessionTimeout func(context.Context) (time.Duration, error)
}

func NewRedisLoginLimiter(rdb *redis.Client, threshold int64, ttl time.Duration) *RedisLoginLimiter {
	return &RedisLoginLimiter{
		redis:     rdb,
		threshold: threshold,
		ttl:       ttl,
	}
}

func NewAuthHandler(r *repo.Queries, jwtMgr *auth.JWTManager, limiter *RedisLoginLimiter) *AuthHandler {
	return &AuthHandler{
		repo:    r,
		jwtMgr:  jwtMgr,
		limiter: limiter,
	}
}

func (h *AuthHandler) WithSessionTimeout(provider func(context.Context) (time.Duration, error)) *AuthHandler {
	h.sessionTimeout = provider
	return h
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	ip := c.ClientIP()
	if h.limiter != nil {
		limited, err := h.limiter.TooManyFailures(c.Request.Context(), req.Username, ip)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		if limited {
			c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many login attempts"})
			return
		}
	}

	u, err := h.repo.GetUserByUsername(c.Request.Context(), req.Username)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			h.recordLoginFailure(c.Request.Context(), req.Username, ip)
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	user := repo.ToDomainUser(&u)

	if !user.IsActive {
		h.recordLoginFailure(c.Request.Context(), req.Username, ip)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
		h.recordLoginFailure(c.Request.Context(), req.Username, ip)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		return
	}

	roles, err := h.repo.ListUserRoles(c.Request.Context(), u.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	roleNames := make([]string, 0, len(roles))
	for _, role := range roles {
		roleNames = append(roleNames, role.Name)
	}

	if h.limiter != nil {
		if err := h.limiter.Clear(c.Request.Context(), req.Username, ip); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
	}

	jwtMgr := h.jwtMgr
	if h.sessionTimeout != nil {
		if timeout, err := h.sessionTimeout(c.Request.Context()); err == nil && timeout > 0 {
			jwtMgr = auth.NewJWTManager(h.jwtMgr.Secret(), timeout)
		}
	}
	token, err := jwtMgr.Generate(user.ID, user.Username, roleNames)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to generate token"})
		return
	}

	c.JSON(http.StatusOK, LoginResponse{
		Token:    token,
		Username: user.Username,
		UserID:   user.ID.String(),
	})
}

func SessionTimeoutFromSetting(q *repo.Queries, fallback time.Duration) func(context.Context) (time.Duration, error) {
	return func(ctx context.Context) (time.Duration, error) {
		setting, err := q.GetSystemSetting(ctx, "web.session_timeout_minutes")
		if err != nil {
			return fallback, err
		}
		var minutes int64
		if err := json.Unmarshal(setting.ConfigValue, &minutes); err != nil || minutes <= 0 {
			return fallback, err
		}
		return time.Duration(minutes) * time.Minute, nil
	}
}

func (h *AuthHandler) recordLoginFailure(ctx context.Context, username, ip string) {
	if h.limiter == nil {
		return
	}
	if err := h.limiter.RecordFailure(ctx, username, ip); err != nil {
		slog.Warn("login limiter write failed", "error", err)
	}
}

func (l *RedisLoginLimiter) TooManyFailures(ctx context.Context, username, ip string) (bool, error) {
	userCount, err := l.redis.Get(ctx, loginUsernameKey(username)).Int64()
	if err != nil && err != redis.Nil {
		return false, err
	}
	ipCount, err := l.redis.Get(ctx, loginIPKey(ip)).Int64()
	if err != nil && err != redis.Nil {
		return false, err
	}
	return userCount >= l.threshold || ipCount >= l.threshold, nil
}

func (l *RedisLoginLimiter) RecordFailure(ctx context.Context, username, ip string) error {
	for _, key := range []string{loginUsernameKey(username), loginIPKey(ip)} {
		count, err := l.redis.Incr(ctx, key).Result()
		if err != nil {
			return err
		}
		if count == 1 {
			if err := l.redis.Expire(ctx, key, l.ttl).Err(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (l *RedisLoginLimiter) Clear(ctx context.Context, username, ip string) error {
	return l.redis.Del(ctx, loginUsernameKey(username), loginIPKey(ip)).Err()
}

func loginUsernameKey(username string) string {
	return "admin_login_fail:username:" + username
}

func loginIPKey(ip string) string {
	return "admin_login_fail:ip:" + ip
}
