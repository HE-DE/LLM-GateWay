package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/db"
	keycrypto "github.com/company/llm-gateway/internal/pkg/crypto"
	"github.com/company/llm-gateway/internal/repo"
)

type fakeKeyStore struct {
	key         db.VirtualKey
	permission  db.KeyPermission
	user        db.User
	getKeyCalls int
}

func (s *fakeKeyStore) GetKeyByHash(ctx context.Context, hash string) (db.VirtualKey, error) {
	s.getKeyCalls++
	if s.key.KeyHash != hash {
		return db.VirtualKey{}, pgx.ErrNoRows
	}
	return s.key, nil
}

func (s *fakeKeyStore) GetKeyPermission(ctx context.Context, keyID pgtype.UUID) (db.KeyPermission, error) {
	return s.permission, nil
}

func (s *fakeKeyStore) GetUserByID(ctx context.Context, userID pgtype.UUID) (db.User, error) {
	return s.user, nil
}

type memoryKeyAuthCache struct {
	items   map[string]string
	deletes []string
}

func newMemoryKeyAuthCache() *memoryKeyAuthCache {
	return &memoryKeyAuthCache{items: make(map[string]string)}
}

func (c *memoryKeyAuthCache) Get(ctx context.Context, key string) (string, error) {
	item, ok := c.items[key]
	if !ok {
		return "", ErrKeyAuthCacheMiss
	}
	return item, nil
}

func (c *memoryKeyAuthCache) Set(ctx context.Context, key string, value string, ttl time.Duration) error {
	c.items[key] = value
	return nil
}

func (c *memoryKeyAuthCache) Delete(ctx context.Context, key string) error {
	c.deletes = append(c.deletes, key)
	delete(c.items, key)
	return nil
}

func TestKeyAuthRejectsMissingHeader(t *testing.T) {
	router, _ := setupKeyAuthRouter(t, activeKeyStore(t, "sk-test"))

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/protected", nil))

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Contains(t, w.Body.String(), "invalid_api_key")
}

func TestKeyAuthRejectsBadBearerFormat(t *testing.T) {
	router, _ := setupKeyAuthRouter(t, activeKeyStore(t, "sk-test"))

	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Token sk-test")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Contains(t, w.Body.String(), "invalid_api_key")
}

func TestKeyAuthAcceptsAnthropicAPIKeyHeader(t *testing.T) {
	plaintext := "sk-anthropic"
	store := activeKeyStore(t, plaintext)
	router, _ := setupKeyAuthRouter(t, store)

	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("X-Api-Key", plaintext)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, 1, store.getKeyCalls)
}

func TestKeyAuthRejectsInactiveUser(t *testing.T) {
	plaintext := "sk-inactive-user"
	store := activeKeyStore(t, plaintext)
	store.user.IsActive = false
	router, _ := setupKeyAuthRouter(t, store)

	w := performProtected(router, plaintext)

	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "user_disabled")
}

func TestKeyAuthRejectsDisabledKey(t *testing.T) {
	plaintext := "sk-disabled"
	store := activeKeyStore(t, plaintext)
	store.key.Status = "disabled"
	router, _ := setupKeyAuthRouter(t, store)

	w := performProtected(router, plaintext)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Contains(t, w.Body.String(), "key_disabled")
}

func TestKeyAuthUsesCacheHitWithoutDatabaseLookup(t *testing.T) {
	plaintext := "sk-cache-hit"
	store := activeKeyStore(t, plaintext)
	router, cache := setupKeyAuthRouter(t, store)

	first := performProtected(router, plaintext)
	require.Equal(t, http.StatusOK, first.Code, first.Body.String())
	require.Equal(t, 1, store.getKeyCalls)

	store.key.Status = "revoked"
	second := performProtected(router, plaintext)

	assert.Equal(t, http.StatusOK, second.Code, second.Body.String())
	assert.Equal(t, 1, store.getKeyCalls)
	assert.Contains(t, cache.items, KeyAuthCacheKey(keycrypto.HashKey(plaintext)))
}

func TestResolveModelRejectsModelOutsideKeyAllowList(t *testing.T) {
	keyID := repo.ToPgUUID(uuid.New())
	providerID := repo.ToPgUUID(uuid.New())
	modelID := repo.ToPgUUID(uuid.New())
	otherModelID := repo.ToPgUUID(uuid.New())
	modelRepo := &fakeModelRepo{
		model: db.Model{
			ID:           modelID,
			ProviderID:   providerID,
			PlatformName: "deepseek-chat",
			IsEnabled:    true,
		},
		provider: db.Provider{
			ID:        providerID,
			IsEnabled: true,
		},
		allowedModels: []db.Model{{
			ID:           otherModelID,
			PlatformName: "deepseek-coder",
			IsEnabled:    true,
		}},
	}

	_, err := ResolveModel(context.Background(), modelRepo, keyID, []byte(`{"model":"deepseek-chat"}`))

	var resolverErr *ResolverError
	require.ErrorAs(t, err, &resolverErr)
	assert.Equal(t, http.StatusForbidden, resolverErr.StatusCode)
	assert.Equal(t, "model_not_allowed", resolverErr.Code)
}

func TestRequestIDUsesHeaderOrGeneratesUUID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequestID())
	router.GET("/id", func(c *gin.Context) {
		c.String(http.StatusOK, GetRequestID(c))
	})

	req := httptest.NewRequest(http.MethodGet, "/id", nil)
	req.Header.Set("X-Request-ID", "external-id")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "external-id", w.Body.String())
	assert.Equal(t, "external-id", w.Header().Get("X-Request-ID"))

	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/id", nil))
	require.Equal(t, http.StatusOK, w.Code)
	_, err := uuid.Parse(w.Body.String())
	assert.NoError(t, err)
	assert.Equal(t, w.Body.String(), w.Header().Get("X-Request-ID"))
}

type fakeModelRepo struct {
	model         db.Model
	provider      db.Provider
	allowedModels []db.Model
}

func (r *fakeModelRepo) GetModelByPlatformName(ctx context.Context, name string) (db.Model, error) {
	if r.model.PlatformName != name {
		return db.Model{}, pgx.ErrNoRows
	}
	return r.model, nil
}

func (r *fakeModelRepo) GetProviderByID(ctx context.Context, id pgtype.UUID) (db.Provider, error) {
	if r.provider.ID != id {
		return db.Provider{}, pgx.ErrNoRows
	}
	return r.provider, nil
}

func (r *fakeModelRepo) ListAllowedModelsForKey(ctx context.Context, keyID pgtype.UUID) ([]db.Model, error) {
	return r.allowedModels, nil
}

func setupKeyAuthRouter(t *testing.T, store *fakeKeyStore) (*gin.Engine, *memoryKeyAuthCache) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cache := newMemoryKeyAuthCache()
	router := gin.New()
	router.Use(KeyAuth(store, cache))
	router.GET("/protected", func(c *gin.Context) {
		authCtx, ok := GetAuthContext(c)
		require.True(t, ok)
		c.JSON(http.StatusOK, gin.H{
			"key_id":  authCtx.KeyID.String(),
			"user_id": authCtx.UserID.String(),
		})
	})
	return router, cache
}

func activeKeyStore(t *testing.T, plaintext string) *fakeKeyStore {
	t.Helper()
	keyID := repo.ToPgUUID(uuid.New())
	userID := repo.ToPgUUID(uuid.New())
	return &fakeKeyStore{
		key: db.VirtualKey{
			ID:      keyID,
			UserID:  userID,
			KeyHash: keycrypto.HashKey(plaintext),
			Status:  "active",
		},
		permission: db.KeyPermission{
			KeyID:           keyID,
			RpmLimit:        60,
			TpmLimit:        100000,
			MaxConcurrent:   5,
			MaxOutputTokens: 8192,
			AllowStreaming:  true,
		},
		user: db.User{
			ID:       userID,
			IsActive: true,
		},
	}
}

func performProtected(router http.Handler, plaintext string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Bearer "+plaintext)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}
