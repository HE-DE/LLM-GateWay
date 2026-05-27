package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/company/llm-gateway/internal/control/auth"
	"github.com/company/llm-gateway/internal/control/usagequery"
	"github.com/company/llm-gateway/internal/repo"
)

type UsageHandler struct {
	redis statsReader
	usage *usagequery.Service
}

type statsReader interface {
	HGetAll(ctx context.Context, key string) *redis.MapStringStringCmd
}

func NewUsageHandler(redis statsReader) *UsageHandler {
	return &UsageHandler{redis: redis}
}

func NewUsageQueryHandler(redis statsReader, q *repo.Queries) *UsageHandler {
	return &UsageHandler{redis: redis, usage: usagequery.New(q, time.Now)}
}

func (h *UsageHandler) Today(c *gin.Context) {
	claims := auth.GetClaims(c)
	if claims != nil && !usageAdmin(claims) {
		service, ok := h.queryService(c)
		if !ok {
			return
		}
		userID := claims.UserID
		summary, err := service.Summary(c.Request.Context(), usagequery.Filters{
			Preset: "today",
			UserID: &userID,
		})
		usageResponse(c, summary, err)
		return
	}
	stats, err := h.redis.HGetAll(c.Request.Context(), "stats:today:global").Result()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"request_count":        statsDefault(stats, "request_count"),
		"success_count":        statsDefault(stats, "success_count"),
		"error_count":          statsDefault(stats, "error_count"),
		"input_tokens":         statsDefault(stats, "input_tokens"),
		"output_tokens":        statsDefault(stats, "output_tokens"),
		"total_tokens":         statsDefault(stats, "total_tokens"),
		"upstream_cost_micros": statsDefault(stats, "upstream_cost_micros"),
		"internal_cost_micros": statsDefault(stats, "internal_cost_micros"),
		"estimated_count":      statsDefault(stats, "estimated_count"),
	})
}

func statsDefault(stats map[string]string, field string) string {
	if value := stats[field]; value != "" {
		return value
	}
	return "0"
}

func (h *UsageHandler) Summary(c *gin.Context) {
	service, ok := h.queryService(c)
	if !ok {
		return
	}
	filters, ok := usageFilters(c)
	if !ok {
		return
	}
	scopeUsageFilters(c, &filters)
	summary, err := service.Summary(c.Request.Context(), filters)
	usageResponse(c, summary, err)
}

func (h *UsageHandler) Daily(c *gin.Context) {
	service, ok := h.queryService(c)
	if !ok {
		return
	}
	filters, ok := usageFilters(c)
	if !ok {
		return
	}
	scopeUsageFilters(c, &filters)
	daily, err := service.Daily(c.Request.Context(), filters)
	usageResponse(c, daily, err)
}

func (h *UsageHandler) Breakdown(c *gin.Context) {
	service, ok := h.queryService(c)
	if !ok {
		return
	}
	filters, ok := usageFilters(c)
	if !ok {
		return
	}
	scopeUsageFilters(c, &filters)
	breakdown, err := service.Breakdown(c.Request.Context(), filters)
	usageResponse(c, breakdown, err)
}

func (h *UsageHandler) Events(c *gin.Context) {
	service, ok := h.queryService(c)
	if !ok {
		return
	}
	filters, ok := usageFilters(c)
	if !ok {
		return
	}
	scopeUsageFilters(c, &filters)
	events, err := service.Events(c.Request.Context(), filters)
	usageResponse(c, events, err)
}

func (h *UsageHandler) Trend(c *gin.Context) {
	service, ok := h.queryService(c)
	if !ok {
		return
	}
	filters, ok := usageTrendFilters(c)
	if !ok {
		return
	}
	claims := auth.GetClaims(c)
	if claims != nil && !usageAdmin(claims) {
		if filters.GroupBy == "user" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid group_by"})
			return
		}
		userID := claims.UserID
		filters.UserID = &userID
	}
	trend, err := service.Trend(c.Request.Context(), filters)
	usageResponse(c, trend, err)
}

func (h *UsageHandler) queryService(c *gin.Context) (*usagequery.Service, bool) {
	if h.usage == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "usage_query_unavailable"})
		return nil, false
	}
	return h.usage, true
}

func usageResponse(c *gin.Context, body any, err error) {
	if err == nil {
		c.JSON(http.StatusOK, body)
		return
	}
	if errors.Is(err, usagequery.ErrInvalidFilters) {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
}

func usageFilters(c *gin.Context) (usagequery.Filters, bool) {
	var filters usagequery.Filters
	filters.Preset = c.DefaultQuery("preset", "7d")
	filters.GroupBy = c.Query("group_by")

	if raw := c.Query("start_at"); raw != "" {
		value, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid start_at"})
			return usagequery.Filters{}, false
		}
		filters.StartAt = value
	}
	if raw := c.Query("end_at"); raw != "" {
		value, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid end_at"})
			return usagequery.Filters{}, false
		}
		filters.EndAt = value
	}

	userID, ok := optionalUUID(c, "user_id")
	if !ok {
		return usagequery.Filters{}, false
	}
	filters.UserID = userID
	keyID, ok := optionalUUID(c, "key_id")
	if !ok {
		return usagequery.Filters{}, false
	}
	filters.KeyID = keyID
	providerID, ok := optionalUUID(c, "provider_id")
	if !ok {
		return usagequery.Filters{}, false
	}
	filters.ProviderID = providerID
	modelID, ok := optionalUUID(c, "model_id")
	if !ok {
		return usagequery.Filters{}, false
	}
	filters.ModelID = modelID
	filters.Status = c.Query("status")
	if !usagequery.ValidateStatus(filters.Status) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid status"})
		return usagequery.Filters{}, false
	}
	filters.UsageSource = c.Query("usage_source")
	if !usagequery.ValidateUsageSource(filters.UsageSource) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid usage_source"})
		return usagequery.Filters{}, false
	}

	limit, ok := optionalInt32(c, "limit")
	if !ok {
		return usagequery.Filters{}, false
	}
	filters.Limit = limit
	offset, ok := optionalInt32(c, "offset")
	if !ok {
		return usagequery.Filters{}, false
	}
	filters.Offset = offset
	return filters, true
}

func usageTrendFilters(c *gin.Context) (usagequery.TrendFilters, bool) {
	var filters usagequery.TrendFilters
	filters.Range = c.DefaultQuery("range", "7d")
	filters.GroupBy = c.DefaultQuery("group_by", "model")

	userID, ok := optionalUUID(c, "user_id")
	if !ok {
		return usagequery.TrendFilters{}, false
	}
	filters.UserID = userID
	keyID, ok := optionalUUID(c, "key_id")
	if !ok {
		return usagequery.TrendFilters{}, false
	}
	filters.KeyID = keyID
	modelID, ok := optionalUUID(c, "model_id")
	if !ok {
		return usagequery.TrendFilters{}, false
	}
	filters.ModelID = modelID
	return filters, true
}

func scopeUsageFilters(c *gin.Context, filters *usagequery.Filters) {
	claims := auth.GetClaims(c)
	if claims == nil || usageAdmin(claims) {
		return
	}
	userID := claims.UserID
	filters.UserID = &userID
}

func usageAdmin(claims *auth.Claims) bool {
	for _, role := range claims.Roles {
		if role == "super_admin" || role == "admin" {
			return true
		}
	}
	return false
}

func optionalUUID(c *gin.Context, name string) (*uuid.UUID, bool) {
	raw := c.Query(name)
	if raw == "" {
		return nil, true
	}
	value, err := uuid.Parse(raw)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid " + name})
		return nil, false
	}
	return &value, true
}

func optionalInt32(c *gin.Context, name string) (int32, bool) {
	raw := c.Query(name)
	if raw == "" {
		return 0, true
	}
	value, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid " + name})
		return 0, false
	}
	return int32(value), true
}
