package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

type ModelHandler struct {
	repo *repo.Queries
}

type modelRequest struct {
	ProviderID       string `json:"provider_id" binding:"required"`
	PlatformName     string `json:"platform_name"`
	UpstreamName     string `json:"upstream_name" binding:"required"`
	IsEnabled        bool   `json:"is_enabled"`
	MaxContextTokens int32  `json:"max_context_tokens"`
	MaxOutputTokens  int32  `json:"max_output_tokens"`
}

func NewModelHandler(r *repo.Queries) *ModelHandler {
	return &ModelHandler{repo: r}
}

func (h *ModelHandler) List(c *gin.Context) {
	enabled := c.DefaultQuery("enabled", "true")
	var (
		rows []db.Model
		err  error
	)
	switch enabled {
	case "true", "":
		rows, err = h.repo.ListEnabledModels(c.Request.Context())
	case "false":
		rows, err = h.repo.ListDisabledModels(c.Request.Context())
	case "all":
		rows, err = h.repo.ListModels(c.Request.Context())
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid enabled filter"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	items := make([]gin.H, 0, len(rows))
	for _, row := range rows {
		items = append(items, modelResponse(row))
	}
	c.JSON(http.StatusOK, items)
}

func (h *ModelHandler) Create(c *gin.Context) {
	var req modelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	providerID, err := uuid.Parse(req.ProviderID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid provider_id"})
		return
	}
	row, err := h.repo.CreateModel(c.Request.Context(), db.CreateModelParams{
		ProviderID:       repo.ToPgUUID(providerID),
		PlatformName:     req.PlatformName,
		UpstreamName:     req.UpstreamName,
		IsEnabled:        req.IsEnabled,
		MaxContextTokens: req.MaxContextTokens,
		MaxOutputTokens:  req.MaxOutputTokens,
	})
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": "model exists"})
		return
	}
	auditFromRequest(c, h.repo, "model.create", "model", repo.ToUUID(row.ID))
	c.JSON(http.StatusCreated, modelResponse(row))
}

func (h *ModelHandler) Update(c *gin.Context) {
	id, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req modelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	providerID, err := uuid.Parse(req.ProviderID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid provider_id"})
		return
	}
	row, err := h.repo.UpdateModel(c.Request.Context(), db.UpdateModelParams{
		ID:               repo.ToPgUUID(id),
		ProviderID:       repo.ToPgUUID(providerID),
		UpstreamName:     req.UpstreamName,
		IsEnabled:        req.IsEnabled,
		MaxContextTokens: req.MaxContextTokens,
		MaxOutputTokens:  req.MaxOutputTokens,
	})
	if err != nil {
		writeDBReadError(c, err)
		return
	}
	auditFromRequest(c, h.repo, "model.update", "model", id)
	c.JSON(http.StatusOK, modelResponse(row))
}

func modelResponse(row db.Model) gin.H {
	return gin.H{
		"id":                 repo.ToUUID(row.ID).String(),
		"provider_id":        repo.ToUUID(row.ProviderID).String(),
		"platform_name":      row.PlatformName,
		"upstream_name":      row.UpstreamName,
		"is_enabled":         row.IsEnabled,
		"max_context_tokens": row.MaxContextTokens,
		"max_output_tokens":  row.MaxOutputTokens,
	}
}
