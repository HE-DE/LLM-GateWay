package handler

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/company/llm-gateway/internal/db"
	gatewaymw "github.com/company/llm-gateway/internal/gateway/middleware"
	keycrypto "github.com/company/llm-gateway/internal/pkg/crypto"
	"github.com/company/llm-gateway/internal/repo"
)

type KeyHandler struct {
	repo             *repo.Queries
	cacheInvalidator keyCacheInvalidator
}

type CreateKeyRequest struct {
	UserID string `json:"user_id" binding:"required"`
	Name   string `json:"name" binding:"required"`
}

type keyCacheInvalidator interface {
	Delete(ctx context.Context, key string) error
}

func NewKeyHandler(r *repo.Queries, invalidators ...keyCacheInvalidator) *KeyHandler {
	var invalidator keyCacheInvalidator
	if len(invalidators) > 0 {
		invalidator = invalidators[0]
	}
	return &KeyHandler{repo: r, cacheInvalidator: invalidator}
}

func (h *KeyHandler) Create(c *gin.Context) {
	var req CreateKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	userID, err := uuid.Parse(req.UserID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user_id"})
		return
	}
	if _, err := h.repo.GetUserByID(c.Request.Context(), repo.ToPgUUID(userID)); err != nil {
		writeDBReadError(c, err)
		return
	}

	plaintext := keycrypto.GenerateVirtualKey()
	key, err := h.repo.CreateKey(c.Request.Context(), db.CreateKeyParams{
		UserID:    repo.ToPgUUID(userID),
		KeyHash:   keycrypto.HashKey(plaintext),
		KeyPrefix: keycrypto.PrefixKey(plaintext),
		Name:      req.Name,
		Status:    "active",
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	_, err = h.repo.CreateKeyPermission(c.Request.Context(), db.CreateKeyPermissionParams{
		KeyID:           key.ID,
		RpmLimit:        60,
		TpmLimit:        100000,
		MaxConcurrent:   5,
		MaxOutputTokens: 8192,
		AllowStreaming:  true,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}

	auditFromRequest(c, h.repo, "key.create", "virtual_key", repo.ToUUID(key.ID))
	resp := keyResponse(key)
	resp["key"] = plaintext
	c.JSON(http.StatusCreated, resp)
}

func (h *KeyHandler) List(c *gin.Context) {
	keys, err := h.repo.ListKeys(c.Request.Context(), db.ListKeysParams{Limit: 100})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	items := make([]gin.H, 0, len(keys))
	for _, key := range keys {
		items = append(items, keyResponse(key))
	}
	c.JSON(http.StatusOK, items)
}

func (h *KeyHandler) Disable(c *gin.Context) {
	h.updateStatus(c, "disabled", "key.disable")
}

func (h *KeyHandler) Revoke(c *gin.Context) {
	h.updateStatus(c, "revoked", "key.revoke")
}

func (h *KeyHandler) updateStatus(c *gin.Context, status string, action string) {
	id, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	key, err := h.repo.GetKeyByID(c.Request.Context(), repo.ToPgUUID(id))
	if err != nil {
		writeDBReadError(c, err)
		return
	}
	if err := h.repo.UpdateKeyStatus(c.Request.Context(), db.UpdateKeyStatusParams{
		ID:     repo.ToPgUUID(id),
		Status: status,
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	if err := invalidateKeyAuthCache(c.Request.Context(), h.cacheInvalidator, key.KeyHash); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	auditFromRequest(c, h.repo, action, "virtual_key", id)
	c.JSON(http.StatusOK, gin.H{"id": id.String(), "status": status})
}

func invalidateKeyAuthCache(ctx context.Context, invalidator keyCacheInvalidator, keyHash string) error {
	if invalidator == nil {
		return nil
	}
	return invalidator.Delete(ctx, gatewaymw.KeyAuthCacheKey(keyHash))
}

func keyResponse(key db.VirtualKey) gin.H {
	return gin.H{
		"id":         repo.ToUUID(key.ID).String(),
		"user_id":    repo.ToUUID(key.UserID).String(),
		"name":       key.Name,
		"key_prefix": key.KeyPrefix,
		"masked_key": keycrypto.MaskKey(key.KeyPrefix),
		"status":     key.Status,
		"expires_at": key.ExpiresAt.Time,
		"created_at": key.CreatedAt.Time,
	}
}
