package handler

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

type PriceHandler struct {
	repo *repo.Queries
}

type priceRequest struct {
	ModelID             string  `json:"model_id" binding:"required"`
	InputPricePer1k     string  `json:"input_price_per_1k" binding:"required"`
	OutputPricePer1k    string  `json:"output_price_per_1k" binding:"required"`
	CacheHitPricePer1k  string  `json:"cache_hit_price_per_1k"`
	CacheMissPricePer1k string  `json:"cache_miss_price_per_1k"`
	Currency            string  `json:"currency"`
	EffectiveFrom       string  `json:"effective_from"`
	EffectiveUntil      *string `json:"effective_until"`
	Version             int32   `json:"version"`
}

func NewPriceHandler(r *repo.Queries) *PriceHandler {
	return &PriceHandler{repo: r}
}

func (h *PriceHandler) List(c *gin.Context) {
	rows, err := h.repo.ListModelPrices(c.Request.Context(), db.ListModelPricesParams{Limit: 100})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	items := make([]gin.H, 0, len(rows))
	for _, row := range rows {
		items = append(items, priceResponse(row))
	}
	c.JSON(http.StatusOK, items)
}

func (h *PriceHandler) Create(c *gin.Context) {
	var req priceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	modelID, err := uuid.Parse(req.ModelID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid model_id"})
		return
	}
	effectiveFrom := time.Now()
	if req.EffectiveFrom != "" {
		effectiveFrom, err = time.Parse(time.RFC3339, req.EffectiveFrom)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid effective_from"})
			return
		}
	}
	var effectiveUntil pgtype.Timestamptz
	if req.EffectiveUntil != nil {
		t, err := time.Parse(time.RFC3339, *req.EffectiveUntil)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid effective_until"})
			return
		}
		effectiveUntil = pgtype.Timestamptz{Time: t, Valid: true}
	}
	row, err := h.repo.CreateModelPrice(c.Request.Context(), db.CreateModelPriceParams{
		ModelID:             repo.ToPgUUID(modelID),
		InputPricePer1k:     parseNumeric(req.InputPricePer1k),
		OutputPricePer1k:    parseNumeric(req.OutputPricePer1k),
		CacheHitPricePer1k:  parseNumeric(req.CacheHitPricePer1k),
		CacheMissPricePer1k: parseNumeric(req.CacheMissPricePer1k),
		Currency:            defaultString(req.Currency, "CNY"),
		EffectiveFrom:       pgtype.Timestamptz{Time: effectiveFrom, Valid: true},
		EffectiveUntil:      effectiveUntil,
		Version:             maxInt32(req.Version, 1),
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	auditFromRequest(c, h.repo, "price.create", "model_price", repo.ToUUID(row.ID))
	c.JSON(http.StatusCreated, priceResponse(row))
}

func priceResponse(row db.ModelPrice) gin.H {
	return gin.H{
		"id":                     repo.ToUUID(row.ID).String(),
		"model_id":               repo.ToUUID(row.ModelID).String(),
		"input_price_per_1k":     row.InputPricePer1k,
		"output_price_per_1k":    row.OutputPricePer1k,
		"cache_hit_price_per_1k": row.CacheHitPricePer1k,
		"currency":               row.Currency,
		"version":                row.Version,
		"created_at":             row.CreatedAt.Time,
	}
}

func parseNumeric(value string) pgtype.Numeric {
	var n pgtype.Numeric
	if value == "" {
		return n
	}
	_ = n.Scan(value)
	return n
}

func maxInt32(value, fallback int32) int32 {
	if value == 0 {
		return fallback
	}
	return value
}
