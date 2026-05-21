package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
