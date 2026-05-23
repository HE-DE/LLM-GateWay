package handler

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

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

type UpdateKeyPermissionsRequest struct {
	RpmLimit        int32 `json:"rpm_limit" binding:"required"`
	TpmLimit        int32 `json:"tpm_limit" binding:"required"`
	MaxConcurrent   int32 `json:"max_concurrent" binding:"required"`
	MaxOutputTokens int32 `json:"max_output_tokens" binding:"required"`
	AllowStreaming  bool  `json:"allow_streaming"`
}

type UpdateKeyModelsRequest struct {
	ModelIDs []string `json:"model_ids" binding:"required"`
}

type RotateKeyRequest struct {
	Name string `json:"name"`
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
		item := keyResponse(key)
		permission, err := h.repo.GetKeyPermission(c.Request.Context(), key.ID)
		if err != nil {
			writeDBReadError(c, err)
			return
		}
		models, err := h.repo.ListExplicitAllowedModelsForKey(c.Request.Context(), key.ID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		item["permissions"] = keyPermissionResponse(permission)
		item["model_ids"] = pgUUIDStrings(models)
		item["allows_all_enabled_models"] = len(models) == 0
		items = append(items, item)
	}
	c.JSON(http.StatusOK, items)
}

func (h *KeyHandler) Disable(c *gin.Context) {
	h.updateStatus(c, "disabled", "key.disable")
}

func (h *KeyHandler) Revoke(c *gin.Context) {
	h.updateStatus(c, "revoked", "key.revoke")
}

func (h *KeyHandler) UpdatePermissions(c *gin.Context) {
	id, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req UpdateKeyPermissionsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !validKeyPermissionRequest(req) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "permission limits must be greater than zero"})
		return
	}
	key, err := h.repo.GetKeyByID(c.Request.Context(), repo.ToPgUUID(id))
	if err != nil {
		writeDBReadError(c, err)
		return
	}
	if !preInvalidateKeyAuthCache(c, h.cacheInvalidator, key.KeyHash) {
		return
	}
	permission, err := h.repo.UpdateKeyPermission(c.Request.Context(), db.UpdateKeyPermissionParams{
		KeyID:           key.ID,
		RpmLimit:        req.RpmLimit,
		TpmLimit:        req.TpmLimit,
		MaxConcurrent:   req.MaxConcurrent,
		MaxOutputTokens: req.MaxOutputTokens,
		AllowStreaming:  req.AllowStreaming,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	postInvalidateKeyAuthCache(c.Request.Context(), h.cacheInvalidator, key.KeyHash)
	auditFromRequest(c, h.repo, "key.permissions.update", "virtual_key", id)
	c.JSON(http.StatusOK, keyPermissionResponse(permission))
}

func (h *KeyHandler) UpdateModels(c *gin.Context) {
	id, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req UpdateKeyModelsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	modelIDs, ok := parseUUIDs(c, "model_ids", req.ModelIDs)
	if !ok {
		return
	}
	key, err := h.repo.GetKeyByID(c.Request.Context(), repo.ToPgUUID(id))
	if err != nil {
		writeDBReadError(c, err)
		return
	}
	if !validateEnabledModels(c, h.repo, modelIDs) {
		return
	}
	if !preInvalidateKeyAuthCache(c, h.cacheInvalidator, key.KeyHash) {
		return
	}
	err = h.repo.InTx(c.Request.Context(), func(q *repo.Queries) error {
		if err := q.ReplaceKeyAllowedModels(c.Request.Context(), key.ID); err != nil {
			return err
		}
		for _, modelID := range modelIDs {
			if err := q.AddKeyAllowedModel(c.Request.Context(), db.AddKeyAllowedModelParams{
				KeyID:   key.ID,
				ModelID: repo.ToPgUUID(modelID),
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	postInvalidateKeyAuthCache(c.Request.Context(), h.cacheInvalidator, key.KeyHash)
	auditFromRequest(c, h.repo, "key.models.update", "virtual_key", id)
	c.JSON(http.StatusOK, gin.H{"id": id.String(), "model_ids": uuidStrings(modelIDs)})
}

func (h *KeyHandler) Rotate(c *gin.Context) {
	id, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req RotateKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		if !errors.Is(err, io.EOF) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}
	plaintext := keycrypto.GenerateVirtualKey()
	name := req.Name
	var newKey db.VirtualKey
	var oldKeyHash string
	err := h.repo.InTx(c.Request.Context(), func(q *repo.Queries) error {
		lockedOldKey, err := q.GetKeyByIDForUpdate(c.Request.Context(), repo.ToPgUUID(id))
		if err != nil {
			return err
		}
		if lockedOldKey.Status != "active" {
			return errKeyNotActive
		}
		oldKeyHash = lockedOldKey.KeyHash
		if err := invalidateKeyAuthCache(c.Request.Context(), h.cacheInvalidator, lockedOldKey.KeyHash); err != nil {
			return errKeyCacheInvalidationFailed
		}
		if name == "" {
			name = lockedOldKey.Name + "-rotated"
		}
		if _, err := q.GetUserByID(c.Request.Context(), lockedOldKey.UserID); err != nil {
			return err
		}
		oldPermission, err := q.GetKeyPermissionForUpdate(c.Request.Context(), lockedOldKey.ID)
		if err != nil {
			return err
		}
		allowedModels, err := q.ListExplicitAllowedModelsForKey(c.Request.Context(), lockedOldKey.ID)
		if err != nil {
			return err
		}
		createdKey, err := q.CreateKey(c.Request.Context(), db.CreateKeyParams{
			UserID:    lockedOldKey.UserID,
			KeyHash:   keycrypto.HashKey(plaintext),
			KeyPrefix: keycrypto.PrefixKey(plaintext),
			Name:      name,
			Status:    "active",
			ExpiresAt: lockedOldKey.ExpiresAt,
		})
		if err != nil {
			return err
		}
		newKey = createdKey
		if _, err := q.CreateKeyPermission(c.Request.Context(), db.CreateKeyPermissionParams{
			KeyID:           createdKey.ID,
			RpmLimit:        oldPermission.RpmLimit,
			TpmLimit:        oldPermission.TpmLimit,
			MaxConcurrent:   oldPermission.MaxConcurrent,
			MaxOutputTokens: oldPermission.MaxOutputTokens,
			AllowStreaming:  oldPermission.AllowStreaming,
		}); err != nil {
			return err
		}
		for _, modelID := range allowedModels {
			if err := q.AddKeyAllowedModel(c.Request.Context(), db.AddKeyAllowedModelParams{
				KeyID:   createdKey.ID,
				ModelID: modelID,
			}); err != nil {
				return err
			}
		}
		return q.UpdateKeyStatus(c.Request.Context(), db.UpdateKeyStatusParams{
			ID:     lockedOldKey.ID,
			Status: "revoked",
		})
	})
	if err != nil {
		if errors.Is(err, errKeyNotActive) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "key is not active"})
			return
		}
		if errors.Is(err, errKeyCacheInvalidationFailed) {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "cache invalidation failed"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	postInvalidateKeyAuthCache(c.Request.Context(), h.cacheInvalidator, oldKeyHash)
	auditFromRequest(c, h.repo, "key.rotate", "virtual_key", id)
	resp := keyResponse(newKey)
	resp["key"] = plaintext
	c.JSON(http.StatusCreated, resp)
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
	if !preInvalidateKeyAuthCache(c, h.cacheInvalidator, key.KeyHash) {
		return
	}
	if err := h.repo.UpdateKeyStatus(c.Request.Context(), db.UpdateKeyStatusParams{
		ID:     repo.ToPgUUID(id),
		Status: status,
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	postInvalidateKeyAuthCache(c.Request.Context(), h.cacheInvalidator, key.KeyHash)
	auditFromRequest(c, h.repo, action, "virtual_key", id)
	c.JSON(http.StatusOK, gin.H{"id": id.String(), "status": status})
}

func invalidateKeyAuthCache(ctx context.Context, invalidator keyCacheInvalidator, keyHash string) error {
	if invalidator == nil {
		return nil
	}
	return invalidator.Delete(ctx, gatewaymw.KeyAuthCacheKey(keyHash))
}

var errKeyNotActive = errors.New("key is not active")
var errKeyCacheInvalidationFailed = errors.New("key cache invalidation failed")

func preInvalidateKeyAuthCache(c *gin.Context, invalidator keyCacheInvalidator, keyHash string) bool {
	if err := invalidateKeyAuthCache(c.Request.Context(), invalidator, keyHash); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "cache invalidation failed"})
		return false
	}
	return true
}

func postInvalidateKeyAuthCache(ctx context.Context, invalidator keyCacheInvalidator, keyHash string) {
	if err := invalidateKeyAuthCache(ctx, invalidator, keyHash); err != nil {
		slog.Warn("post-mutation key auth cache invalidation failed", "error", err)
	}
}

func validKeyPermissionRequest(req UpdateKeyPermissionsRequest) bool {
	return req.RpmLimit > 0 &&
		req.TpmLimit > 0 &&
		req.MaxConcurrent > 0 &&
		req.MaxOutputTokens > 0
}

func validateEnabledModels(c *gin.Context, q *repo.Queries, ids []uuid.UUID) bool {
	for _, id := range ids {
		model, err := q.GetModelByID(c.Request.Context(), repo.ToPgUUID(id))
		if err != nil {
			writeDBReadError(c, err)
			return false
		}
		if !model.IsEnabled {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid model_id"})
			return false
		}
	}
	return true
}

func parseUUIDs(c *gin.Context, field string, raw []string) ([]uuid.UUID, bool) {
	ids := make([]uuid.UUID, 0, len(raw))
	for _, value := range raw {
		id, err := uuid.Parse(value)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid " + field})
			return nil, false
		}
		ids = append(ids, id)
	}
	return ids, true
}

func uuidStrings(ids []uuid.UUID) []string {
	values := make([]string, 0, len(ids))
	for _, id := range ids {
		values = append(values, id.String())
	}
	return values
}

func pgUUIDStrings(ids []pgtype.UUID) []string {
	values := make([]string, 0, len(ids))
	for _, id := range ids {
		values = append(values, repo.ToUUID(id).String())
	}
	return values
}

func keyPermissionResponse(permission db.KeyPermission) gin.H {
	return gin.H{
		"key_id":            repo.ToUUID(permission.KeyID).String(),
		"rpm_limit":         permission.RpmLimit,
		"tpm_limit":         permission.TpmLimit,
		"max_concurrent":    permission.MaxConcurrent,
		"max_output_tokens": permission.MaxOutputTokens,
		"allow_streaming":   permission.AllowStreaming,
	}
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
