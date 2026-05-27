package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/redis/go-redis/v9"

	"github.com/company/llm-gateway/internal/db"
	keycrypto "github.com/company/llm-gateway/internal/pkg/crypto"
	"github.com/company/llm-gateway/internal/repo"
)

const (
	authContextKey  = "auth_context"
	keyAuthCacheTTL = 5 * time.Minute
)

var ErrKeyAuthCacheMiss = errors.New("key auth cache miss")

type KeyStore interface {
	GetKeyByHash(ctx context.Context, keyHash string) (db.VirtualKey, error)
	GetKeyPermission(ctx context.Context, keyID pgtype.UUID) (db.KeyPermission, error)
	GetUserByID(ctx context.Context, id pgtype.UUID) (db.User, error)
}

type KeyAuthCache interface {
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key string, value string, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
}

type RedisKeyAuthCache struct {
	client redis.Cmdable
}

func NewRedisKeyAuthCache(client redis.Cmdable) *RedisKeyAuthCache {
	return &RedisKeyAuthCache{client: client}
}

func (c *RedisKeyAuthCache) Get(ctx context.Context, key string) (string, error) {
	value, err := c.client.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", ErrKeyAuthCacheMiss
	}
	return value, err
}

func (c *RedisKeyAuthCache) Set(ctx context.Context, key string, value string, ttl time.Duration) error {
	return c.client.Set(ctx, key, value, ttl).Err()
}

func (c *RedisKeyAuthCache) Delete(ctx context.Context, key string) error {
	return c.client.Del(ctx, key).Err()
}

type AuthContext struct {
	KeyID           uuid.UUID `json:"key_id"`
	UserID          uuid.UUID `json:"user_id"`
	KeyHash         string    `json:"key_hash"`
	RPMLimit        int32     `json:"rpm_limit"`
	TPMLimit        int32     `json:"tpm_limit"`
	MaxConcurrent   int32     `json:"max_concurrent"`
	MaxOutputTokens int32     `json:"max_output_tokens"`
	AllowStreaming  bool      `json:"allow_streaming"`
}

func KeyAuth(store KeyStore, cache KeyAuthCache) gin.HandlerFunc {
	return func(c *gin.Context) {
		plaintext, ok := requestToken(c)
		if !ok {
			AbortJSON(c, http.StatusUnauthorized, "invalid_api_key")
			return
		}
		keyHash := keycrypto.HashKey(plaintext)
		cacheKey := KeyAuthCacheKey(keyHash)

		if cached, err := cache.Get(c.Request.Context(), cacheKey); err == nil {
			authCtx, err := decodeAuthContext(cached)
			if err != nil {
				AbortJSON(c, http.StatusServiceUnavailable, "key_auth_cache_error")
				return
			}
			c.Set(authContextKey, authCtx)
			c.Next()
			return
		} else if !errors.Is(err, ErrKeyAuthCacheMiss) {
			AbortJSON(c, http.StatusServiceUnavailable, "key_auth_cache_error")
			return
		}

		authCtx, err := loadAuthContext(c.Request.Context(), store, keyHash)
		if err != nil {
			var authErr *AuthError
			if errors.As(err, &authErr) {
				AbortJSON(c, authErr.StatusCode, authErr.Code)
				return
			}
			AbortJSON(c, http.StatusServiceUnavailable, "key_auth_error")
			return
		}
		encoded, err := json.Marshal(authCtx)
		if err != nil {
			AbortJSON(c, http.StatusServiceUnavailable, "key_auth_error")
			return
		}
		if err := cache.Set(c.Request.Context(), cacheKey, string(encoded), keyAuthCacheTTL); err != nil {
			AbortJSON(c, http.StatusServiceUnavailable, "key_auth_cache_error")
			return
		}
		c.Set(authContextKey, authCtx)
		c.Next()
	}
}

func KeyAuthCacheKey(keyHash string) string {
	return "keyauth:" + keyHash
}

func GetAuthContext(c *gin.Context) (AuthContext, bool) {
	value, ok := c.Get(authContextKey)
	if !ok {
		return AuthContext{}, false
	}
	authCtx, ok := value.(AuthContext)
	return authCtx, ok
}

type AuthError struct {
	Code       string
	StatusCode int
}

func (e *AuthError) Error() string {
	return e.Code
}

func bearerToken(header string) (string, bool) {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return "", false
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, prefix))
	return token, token != ""
}

func requestToken(c *gin.Context) (string, bool) {
	if token := strings.TrimSpace(c.GetHeader("X-Api-Key")); token != "" {
		return token, true
	}
	return bearerToken(c.GetHeader("Authorization"))
}

func decodeAuthContext(value string) (AuthContext, error) {
	var authCtx AuthContext
	err := json.Unmarshal([]byte(value), &authCtx)
	return authCtx, err
}

func loadAuthContext(ctx context.Context, store KeyStore, keyHash string) (AuthContext, error) {
	key, err := store.GetKeyByHash(ctx, keyHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AuthContext{}, &AuthError{Code: "invalid_api_key", StatusCode: http.StatusUnauthorized}
		}
		return AuthContext{}, err
	}
	if key.Status != "active" {
		return AuthContext{}, &AuthError{Code: "key_" + key.Status, StatusCode: http.StatusUnauthorized}
	}
	if key.ExpiresAt.Valid && time.Now().After(key.ExpiresAt.Time) {
		return AuthContext{}, &AuthError{Code: "key_expired", StatusCode: http.StatusUnauthorized}
	}
	user, err := store.GetUserByID(ctx, key.UserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AuthContext{}, &AuthError{Code: "user_disabled", StatusCode: http.StatusForbidden}
		}
		return AuthContext{}, err
	}
	if !user.IsActive {
		return AuthContext{}, &AuthError{Code: "user_disabled", StatusCode: http.StatusForbidden}
	}
	permission, err := store.GetKeyPermission(ctx, key.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AuthContext{}, &AuthError{Code: "key_permission_missing", StatusCode: http.StatusForbidden}
		}
		return AuthContext{}, err
	}
	return AuthContext{
		KeyID:           repo.ToUUID(key.ID),
		UserID:          repo.ToUUID(key.UserID),
		KeyHash:         keyHash,
		RPMLimit:        permission.RpmLimit,
		TPMLimit:        permission.TpmLimit,
		MaxConcurrent:   permission.MaxConcurrent,
		MaxOutputTokens: permission.MaxOutputTokens,
		AllowStreaming:  permission.AllowStreaming,
	}, nil
}

type ModelStore interface {
	GetModelByPlatformName(ctx context.Context, platformName string) (db.Model, error)
	GetProviderByID(ctx context.Context, id pgtype.UUID) (db.Provider, error)
	ListAllowedModelsForKey(ctx context.Context, keyID pgtype.UUID) ([]db.Model, error)
}

type ResolvedModel struct {
	Model    db.Model
	Provider db.Provider
}

type ResolverError struct {
	Code       string
	StatusCode int
}

func (e *ResolverError) Error() string {
	return e.Code
}

func ResolveModel(ctx context.Context, store ModelStore, keyID pgtype.UUID, rawBody []byte) (ResolvedModel, error) {
	var req struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(rawBody, &req); err != nil || req.Model == "" {
		return ResolvedModel{}, &ResolverError{Code: "invalid_model", StatusCode: http.StatusBadRequest}
	}
	model, err := store.GetModelByPlatformName(ctx, req.Model)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ResolvedModel{}, &ResolverError{Code: "model_not_available", StatusCode: http.StatusForbidden}
		}
		return ResolvedModel{}, err
	}
	if !model.IsEnabled {
		return ResolvedModel{}, &ResolverError{Code: "model_not_available", StatusCode: http.StatusForbidden}
	}
	providerRow, err := store.GetProviderByID(ctx, model.ProviderID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ResolvedModel{}, &ResolverError{Code: "model_not_available", StatusCode: http.StatusForbidden}
		}
		return ResolvedModel{}, err
	}
	if !providerRow.IsEnabled {
		return ResolvedModel{}, &ResolverError{Code: "model_not_available", StatusCode: http.StatusForbidden}
	}
	allowed, err := store.ListAllowedModelsForKey(ctx, keyID)
	if err != nil {
		return ResolvedModel{}, err
	}
	for _, allowedModel := range allowed {
		if allowedModel.ID == model.ID {
			return ResolvedModel{Model: model, Provider: providerRow}, nil
		}
	}
	return ResolvedModel{}, &ResolverError{Code: "model_not_allowed", StatusCode: http.StatusForbidden}
}
