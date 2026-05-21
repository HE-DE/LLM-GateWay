package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/company/llm-gateway/internal/control/auth"
	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

var errSettingVersionConflict = errors.New("setting version conflict")

type UpdateSettingRequest struct {
	ConfigValue     json.RawMessage `json:"config_value" binding:"required"`
	ExpectedVersion int32           `json:"expected_version" binding:"required"`
	Reason          string          `json:"reason" binding:"required"`
}

type SettingsHandler struct {
	repo *repo.Queries
}

type settingAuditDetail struct {
	ConfigKey       string `json:"config_key"`
	OldValue        string `json:"old_value"`
	NewValue        string `json:"new_value"`
	Reason          string `json:"reason"`
	ExpectedVersion int32  `json:"expected_version"`
	Version         int32  `json:"version"`
}

func NewSettingsHandler(r *repo.Queries) *SettingsHandler {
	return &SettingsHandler{repo: r}
}

func (h *SettingsHandler) List(c *gin.Context) {
	settings, err := h.repo.ListSystemSettings(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	items := make([]gin.H, 0, len(settings))
	for _, setting := range settings {
		items = append(items, settingResponse(setting))
	}
	c.JSON(http.StatusOK, items)
}

func (h *SettingsHandler) Update(c *gin.Context) {
	key := c.Param("key")
	var req UpdateSettingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if strings.TrimSpace(req.Reason) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "reason is required"})
		return
	}

	actorID := uuid.Nil
	if claims := auth.GetClaims(c); claims != nil {
		actorID = claims.UserID
	}

	var setting db.SystemSetting
	err := h.repo.InTx(c.Request.Context(), func(tx *repo.Queries) error {
		oldSetting, err := tx.GetSystemSetting(c.Request.Context(), key)
		if err != nil {
			return err
		}

		setting, err = tx.UpdateSystemSetting(c.Request.Context(), db.UpdateSystemSettingParams{
			ConfigKey:   key,
			ConfigValue: []byte(req.ConfigValue),
			UpdatedBy:   repo.ToPgUUID(actorID),
			Version:     req.ExpectedVersion,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errSettingVersionConflict
			}
			return err
		}

		oldValue := string(oldSetting.ConfigValue)
		newValue := string(req.ConfigValue)
		if _, err := tx.InsertConfigChange(c.Request.Context(), db.InsertConfigChangeParams{
			ActorID:   repo.ToPgUUID(actorID),
			ConfigKey: key,
			OldValue:  &oldValue,
			NewValue:  &newValue,
			Reason:    req.Reason,
		}); err != nil {
			return err
		}

		detail, err := json.Marshal(settingAuditDetail{
			ConfigKey:       key,
			OldValue:        oldValue,
			NewValue:        newValue,
			Reason:          req.Reason,
			ExpectedVersion: req.ExpectedVersion,
			Version:         setting.Version,
		})
		if err != nil {
			return err
		}
		if _, err := tx.InsertAuditLog(c.Request.Context(), db.InsertAuditLogParams{
			ActorID:    repo.ToPgUUID(actorID),
			Action:     "setting.update",
			TargetType: "system_setting",
			TargetID:   repo.ToPgUUID(uuid.Nil),
			Detail:     detail,
		}); err != nil {
			return err
		}

		return nil
	})
	if err != nil {
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			writeDBReadError(c, err)
		case errors.Is(err, errSettingVersionConflict):
			c.JSON(http.StatusConflict, gin.H{"error": "setting_version_conflict"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		}
		return
	}

	c.JSON(http.StatusOK, settingResponse(setting))
}

func settingResponse(setting db.SystemSetting) gin.H {
	var value any
	if err := json.Unmarshal(setting.ConfigValue, &value); err != nil {
		value = string(setting.ConfigValue)
	}
	return gin.H{
		"config_key":   setting.ConfigKey,
		"config_value": value,
		"version":      setting.Version,
		"description":  setting.Description,
		"updated_at":   setting.UpdatedAt.Time,
	}
}
