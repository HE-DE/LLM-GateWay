package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/db"
	secretcrypto "github.com/company/llm-gateway/internal/pkg/crypto"
	"github.com/company/llm-gateway/internal/repo"
)

func TestProviderHandlerEncryptsAPIKeyBeforeStorage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := newProviderHandlerFakeStore()
	handler := NewProviderHandler(store, secretcrypto.NewSecretCodec("test-material"))
	router := gin.New()
	router.POST("/providers", handler.Create)

	body := `{"name":"p","provider_type":"deepseek","base_url":"https://example.test","api_key_encrypted":"provider-secret","is_enabled":true}`
	req := httptest.NewRequest(http.MethodPost, "/providers", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	require.NotEqual(t, "provider-secret", store.created.ApiKeyEncrypted)
	assert.NotContains(t, store.created.ApiKeyEncrypted, "provider-secret")
	plaintext, err := secretcrypto.NewSecretCodec("test-material").Decrypt(store.created.ApiKeyEncrypted)
	require.NoError(t, err)
	assert.Equal(t, "provider-secret", plaintext)
	assert.NotContains(t, w.Body.String(), "api_key_encrypted")
}

type providerHandlerFakeStore struct {
	created db.CreateProviderParams
}

func newProviderHandlerFakeStore() *providerHandlerFakeStore {
	return &providerHandlerFakeStore{}
}

func (s *providerHandlerFakeStore) CreateProvider(ctx context.Context, arg db.CreateProviderParams) (db.Provider, error) {
	s.created = arg
	return db.Provider{
		ID:              repo.ToPgUUID(uuid.New()),
		Name:            arg.Name,
		ProviderType:    arg.ProviderType,
		BaseUrl:         arg.BaseUrl,
		ApiKeyEncrypted: arg.ApiKeyEncrypted,
		IsEnabled:       arg.IsEnabled,
		CircuitState:    arg.CircuitState,
	}, nil
}

func (s *providerHandlerFakeStore) ListProviders(ctx context.Context, arg db.ListProvidersParams) ([]db.Provider, error) {
	return nil, nil
}

func (s *providerHandlerFakeStore) GetProviderByID(ctx context.Context, id pgtype.UUID) (db.Provider, error) {
	return db.Provider{}, nil
}

func (s *providerHandlerFakeStore) UpdateProvider(ctx context.Context, arg db.UpdateProviderParams) (db.Provider, error) {
	return db.Provider{}, nil
}

func (s *providerHandlerFakeStore) InsertAuditLog(ctx context.Context, arg db.InsertAuditLogParams) (db.AuditLog, error) {
	return db.AuditLog{}, nil
}

func TestProviderResponseOmitsSecret(t *testing.T) {
	body, err := json.Marshal(providerResponse(db.Provider{
		ApiKeyEncrypted: "ciphertext",
	}))
	require.NoError(t, err)
	assert.NotContains(t, string(body), "ciphertext")
	assert.NotContains(t, string(body), "api_key_encrypted")
}
