package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/control/usagequery"
	"github.com/company/llm-gateway/internal/db"
)

type fakeStatsReader struct{}

func (fakeStatsReader) HGetAll(ctx context.Context, key string) *redis.MapStringStringCmd {
	return redis.NewMapStringStringResult(map[string]string{}, nil)
}

func TestUsageTodayReturnsZeroDefaults(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/usage/today", NewUsageHandler(fakeStatsReader{}).Today)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/usage/today", nil))

	require.Equal(t, http.StatusOK, w.Code)
	var body map[string]string
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "0", body["request_count"])
	assert.Equal(t, "0", body["total_tokens"])
}

type fakeUsageStore struct{}

func (fakeUsageStore) UsageSummary(ctx context.Context, arg db.UsageSummaryParams) (db.UsageSummaryRow, error) {
	return db.UsageSummaryRow{RequestCount: 1}, nil
}

func (fakeUsageStore) UsageDaily(ctx context.Context, arg db.UsageDailyParams) ([]db.UsageDailyRow, error) {
	return nil, nil
}

func (fakeUsageStore) UsageBreakdown(ctx context.Context, arg db.UsageBreakdownParams) ([]db.UsageBreakdownRow, error) {
	return nil, nil
}

func (fakeUsageStore) ListUsageEventsFiltered(ctx context.Context, arg db.ListUsageEventsFilteredParams) ([]db.ListUsageEventsFilteredRow, error) {
	return []db.ListUsageEventsFilteredRow{{
		RequestID:     "req_123",
		RequestStatus: "success",
		Currency:      "CNY",
		CreatedAt:     pgtype.Timestamptz{Time: time.Date(2026, 5, 21, 0, 0, 0, 0, time.UTC), Valid: true},
	}}, nil
}

func (fakeUsageStore) UsageTrend(ctx context.Context, arg db.UsageTrendParams) ([]db.UsageTrendRow, error) {
	return nil, nil
}

func TestUsageSummaryRejectsInvalidStartAt(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	handler := &UsageHandler{redis: fakeStatsReader{}, usage: usagequery.New(fakeUsageStore{}, time.Now)}
	router.GET("/usage/summary", handler.Summary)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/usage/summary?preset=custom&start_at=nope", nil))

	require.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "invalid start_at")
}

func TestUsageSummaryWithoutQueryServiceReturnsUnavailable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/usage/summary", NewUsageHandler(fakeStatsReader{}).Summary)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/usage/summary", nil))

	require.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Contains(t, w.Body.String(), "usage_query_unavailable")
}
