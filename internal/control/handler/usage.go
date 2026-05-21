package handler

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

type UsageHandler struct {
	redis statsReader
}

type statsReader interface {
	HGetAll(ctx context.Context, key string) *redis.MapStringStringCmd
}

func NewUsageHandler(redis statsReader) *UsageHandler {
	return &UsageHandler{redis: redis}
}

func (h *UsageHandler) Today(c *gin.Context) {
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
