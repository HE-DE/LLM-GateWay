//go:build integration

package handler

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/testutil"
)

func TestProviderModelPriceBudgetAndUsageHandlers(t *testing.T) {
	router, q, _ := setupAdminRouter(t)
	testutil.SeedUser(t, q, "root-phase2", "password123", "super_admin")
	token := login(t, router, "root-phase2", "password123")

	provider := performJSON(router, http.MethodPost, "/api/admin/providers", token, gin.H{
		"name":              "deepseek-phase2",
		"provider_type":     "deepseek",
		"base_url":          "http://deepseek.example",
		"api_key_encrypted": "test-key",
		"is_enabled":        true,
		"circuit_state":     "closed",
	})
	require.Equal(t, http.StatusCreated, provider.Code, provider.Body.String())
	assert.NotContains(t, provider.Body.String(), "test-key")
	var providerBody map[string]any
	require.NoError(t, json.Unmarshal(provider.Body.Bytes(), &providerBody))
	providerID := providerBody["id"].(string)

	model := performJSON(router, http.MethodPost, "/api/admin/models", token, gin.H{
		"provider_id":        providerID,
		"platform_name":      "deepseek-chat-phase2",
		"upstream_name":      "deepseek-chat",
		"is_enabled":         true,
		"max_context_tokens": 4096,
		"max_output_tokens":  1024,
	})
	require.Equal(t, http.StatusCreated, model.Code, model.Body.String())
	var modelBody map[string]any
	require.NoError(t, json.Unmarshal(model.Body.Bytes(), &modelBody))
	modelID := modelBody["id"].(string)

	price := performJSON(router, http.MethodPost, "/api/admin/prices", token, gin.H{
		"model_id":            modelID,
		"input_price_per_1k":  "0.001",
		"output_price_per_1k": "0.002",
		"currency":            "CNY",
		"effective_from":      "2026-05-21T00:00:00Z",
		"version":             1,
	})
	require.Equal(t, http.StatusCreated, price.Code, price.Body.String())

	limitTokens := int64(1000)
	budget := performJSON(router, http.MethodPost, "/api/admin/budgets", token, gin.H{
		"name":             "global",
		"target_type":      "global",
		"budget_type":      "daily",
		"limit_tokens":     limitTokens,
		"action_on_exceed": "block",
		"is_active":        true,
	})
	require.Equal(t, http.StatusCreated, budget.Code, budget.Body.String())

	usage := performJSON(router, http.MethodGet, "/api/admin/usage/today", token, nil)
	require.Equal(t, http.StatusOK, usage.Code, usage.Body.String())
	var body map[string]string
	require.NoError(t, json.Unmarshal(usage.Body.Bytes(), &body))
	assert.Equal(t, "0", body["request_count"])
	assert.Equal(t, "0", body["total_tokens"])
}
