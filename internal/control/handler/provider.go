package handler

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/company/llm-gateway/internal/db"
	secretcrypto "github.com/company/llm-gateway/internal/pkg/crypto"
	"github.com/company/llm-gateway/internal/repo"
)

type providerStore interface {
	auditWriter
	ListProviders(context.Context, db.ListProvidersParams) ([]db.Provider, error)
	CreateProvider(context.Context, db.CreateProviderParams) (db.Provider, error)
	GetProviderByID(context.Context, pgtype.UUID) (db.Provider, error)
	UpdateProvider(context.Context, db.UpdateProviderParams) (db.Provider, error)
}

type ProviderHandler struct {
	repo        providerStore
	secretCodec *secretcrypto.SecretCodec
}

type providerRequest struct {
	Name            string `json:"name" binding:"required"`
	ProviderType    string `json:"provider_type" binding:"required"`
	BaseURL         string `json:"base_url" binding:"required"`
	APIKeyEncrypted string `json:"api_key_encrypted"`
	IsEnabled       bool   `json:"is_enabled"`
	CircuitState    string `json:"circuit_state"`
}

func NewProviderHandler(r providerStore, secretCodec *secretcrypto.SecretCodec) *ProviderHandler {
	return &ProviderHandler{repo: r, secretCodec: secretCodec}
}

func (h *ProviderHandler) List(c *gin.Context) {
	rows, err := h.repo.ListProviders(c.Request.Context(), db.ListProvidersParams{Limit: 100})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	items := make([]gin.H, 0, len(rows))
	for _, row := range rows {
		items = append(items, providerResponse(row))
	}
	c.JSON(http.StatusOK, items)
}

func (h *ProviderHandler) Create(c *gin.Context) {
	var req providerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.APIKeyEncrypted == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "api_key_encrypted is required"})
		return
	}
	apiKeyEncrypted, err := h.encryptProviderSecret(req.APIKeyEncrypted)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "provider_secret_unavailable"})
		return
	}
	row, err := h.repo.CreateProvider(c.Request.Context(), db.CreateProviderParams{
		Name:            req.Name,
		ProviderType:    req.ProviderType,
		BaseUrl:         req.BaseURL,
		ApiKeyEncrypted: apiKeyEncrypted,
		IsEnabled:       req.IsEnabled,
		CircuitState:    defaultString(req.CircuitState, "closed"),
	})
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": "provider exists"})
		return
	}
	auditFromRequest(c, h.repo, "provider.create", "provider", repo.ToUUID(row.ID))
	c.JSON(http.StatusCreated, providerResponse(row))
}

func (h *ProviderHandler) Update(c *gin.Context) {
	id, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req providerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	apiKeyEncrypted := req.APIKeyEncrypted
	if apiKeyEncrypted == "" {
		existing, err := h.repo.GetProviderByID(c.Request.Context(), repo.ToPgUUID(id))
		if err != nil {
			writeDBReadError(c, err)
			return
		}
		apiKeyEncrypted = existing.ApiKeyEncrypted
	} else {
		var err error
		apiKeyEncrypted, err = h.encryptProviderSecret(apiKeyEncrypted)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "provider_secret_unavailable"})
			return
		}
	}
	row, err := h.repo.UpdateProvider(c.Request.Context(), db.UpdateProviderParams{
		ID:              repo.ToPgUUID(id),
		Name:            req.Name,
		ProviderType:    req.ProviderType,
		BaseUrl:         req.BaseURL,
		ApiKeyEncrypted: apiKeyEncrypted,
		IsEnabled:       req.IsEnabled,
		CircuitState:    defaultString(req.CircuitState, "closed"),
	})
	if err != nil {
		writeDBReadError(c, err)
		return
	}
	auditFromRequest(c, h.repo, "provider.update", "provider", id)
	c.JSON(http.StatusOK, providerResponse(row))
}

func (h *ProviderHandler) encryptProviderSecret(plaintext string) (string, error) {
	if h.secretCodec == nil {
		return "", secretcrypto.ErrMissingSecretMaterial
	}
	return h.secretCodec.Encrypt(plaintext)
}

func providerResponse(row db.Provider) gin.H {
	return gin.H{
		"id":            repo.ToUUID(row.ID).String(),
		"name":          row.Name,
		"provider_type": row.ProviderType,
		"base_url":      row.BaseUrl,
		"has_api_key":   row.ApiKeyEncrypted != "",
		"is_enabled":    row.IsEnabled,
		"circuit_state": row.CircuitState,
		"created_at":    row.CreatedAt.Time,
		"updated_at":    row.UpdatedAt.Time,
	}
}

func defaultString(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
