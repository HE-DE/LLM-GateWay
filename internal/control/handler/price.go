package handler

import (
	"errors"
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
	ClosePrevious       bool    `json:"close_previous"`
}

func NewPriceHandler(r *repo.Queries) *PriceHandler {
	return &PriceHandler{repo: r}
}

func (h *PriceHandler) List(c *gin.Context) {
	var (
		rows []db.ModelPrice
		err  error
	)
	if rawModelID := c.Query("model_id"); rawModelID != "" {
		modelID, parseErr := uuid.Parse(rawModelID)
		if parseErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid model_id"})
			return
		}
		rows, err = h.repo.ListModelPricesByModel(c.Request.Context(), db.ListModelPricesByModelParams{
			ModelID: repo.ToPgUUID(modelID),
			Limit:   100,
		})
	} else {
		rows, err = h.repo.ListModelPrices(c.Request.Context(), db.ListModelPricesParams{Limit: 100})
	}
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
		if !t.After(effectiveFrom) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "effective_until must be after effective_from"})
			return
		}
		effectiveUntil = pgtype.Timestamptz{Time: t, Valid: true}
	}
	inputPrice, err := parseNonNegativeNumeric(req.InputPricePer1k)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid input_price_per_1k"})
		return
	}
	outputPrice, err := parseNonNegativeNumeric(req.OutputPricePer1k)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid output_price_per_1k"})
		return
	}
	cacheHitPrice, err := parseNonNegativeNumeric(req.CacheHitPricePer1k)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid cache_hit_price_per_1k"})
		return
	}
	cacheMissPrice, err := parseNonNegativeNumeric(req.CacheMissPricePer1k)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid cache_miss_price_per_1k"})
		return
	}
	params := db.CreateModelPriceParams{
		ModelID:             repo.ToPgUUID(modelID),
		InputPricePer1k:     inputPrice,
		OutputPricePer1k:    outputPrice,
		CacheHitPricePer1k:  cacheHitPrice,
		CacheMissPricePer1k: cacheMissPrice,
		Currency:            defaultString(req.Currency, "CNY"),
		EffectiveFrom:       pgtype.Timestamptz{Time: effectiveFrom, Valid: true},
		EffectiveUntil:      effectiveUntil,
		Version:             maxInt32(req.Version, 1),
	}
	var row db.ModelPrice
	if req.ClosePrevious {
		err = h.repo.InTx(c.Request.Context(), func(q *repo.Queries) error {
			if err := q.CloseActiveModelPrices(c.Request.Context(), db.CloseActiveModelPricesParams{
				ModelID:        params.ModelID,
				EffectiveUntil: params.EffectiveFrom,
			}); err != nil {
				return err
			}
			overlapCount, err := q.CountOverlappingModelPrices(c.Request.Context(), db.CountOverlappingModelPricesParams{
				ModelID:           params.ModelID,
				NewEffectiveFrom:  params.EffectiveFrom,
				NewEffectiveUntil: params.EffectiveUntil,
			})
			if err != nil {
				return err
			}
			if overlapCount > 0 {
				return errPriceOverlap
			}
			created, err := q.CreateModelPrice(c.Request.Context(), params)
			if err != nil {
				return err
			}
			row = created
			return nil
		})
	} else {
		overlapCount, countErr := h.repo.CountOverlappingModelPrices(c.Request.Context(), db.CountOverlappingModelPricesParams{
			ModelID:           params.ModelID,
			NewEffectiveFrom:  params.EffectiveFrom,
			NewEffectiveUntil: params.EffectiveUntil,
		})
		if countErr != nil {
			err = countErr
		} else if overlapCount > 0 {
			err = errPriceOverlap
		} else {
			row, err = h.repo.CreateModelPrice(c.Request.Context(), params)
		}
	}
	if err != nil {
		if errors.Is(err, errPriceOverlap) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "price range overlaps existing price"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	auditFromRequest(c, h.repo, "price.create", "model_price", repo.ToUUID(row.ID))
	c.JSON(http.StatusCreated, priceResponse(row))
}

func priceResponse(row db.ModelPrice) gin.H {
	var effectiveUntil any
	if row.EffectiveUntil.Valid {
		effectiveUntil = row.EffectiveUntil.Time.UTC()
	}
	return gin.H{
		"id":                      repo.ToUUID(row.ID).String(),
		"model_id":                repo.ToUUID(row.ModelID).String(),
		"input_price_per_1k":      row.InputPricePer1k,
		"output_price_per_1k":     row.OutputPricePer1k,
		"cache_hit_price_per_1k":  row.CacheHitPricePer1k,
		"cache_miss_price_per_1k": row.CacheMissPricePer1k,
		"currency":                row.Currency,
		"effective_from":          row.EffectiveFrom.Time.UTC(),
		"effective_until":         effectiveUntil,
		"version":                 row.Version,
		"created_at":              row.CreatedAt.Time,
	}
}

var errPriceOverlap = errors.New("price range overlaps existing price")

func parseNonNegativeNumeric(value string) (pgtype.Numeric, error) {
	var n pgtype.Numeric
	if value == "" {
		return n, nil
	}
	if err := n.Scan(value); err != nil {
		return n, err
	}
	if !n.Valid || n.NaN || n.InfinityModifier != pgtype.Finite || n.Int.Sign() < 0 {
		return pgtype.Numeric{}, errors.New("invalid numeric")
	}
	return n, nil
}

func maxInt32(value, fallback int32) int32 {
	if value == 0 {
		return fallback
	}
	return value
}
