//go:build integration

package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
	"github.com/company/llm-gateway/internal/testutil"
)

func TestUsageQueries(t *testing.T) {
	router, q, rawDB, _ := setupPhase3ManagementRouter(t)
	root := testutil.SeedUser(t, q.Queries, "root-usage-queries", "password123", "super_admin")
	token := loginSettingsIntegration(t, router, "root-usage-queries", "password123")
	provider, model, key := seedUsageQueryData(t, q, root.ID)
	seedUsageQueryEvents(t, q, rawDB, root.ID, key.ID, provider.ID, model.ID)
	startAt := time.Now().UTC().AddDate(0, 0, -1).Format(time.RFC3339)
	endAt := time.Now().UTC().AddDate(0, 0, 1).Format(time.RFC3339)
	customRange := "preset=custom&start_at=" + url.QueryEscape(startAt) + "&end_at=" + url.QueryEscape(endAt)

	summary := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/summary?"+customRange, token, nil)
	require.Equal(t, http.StatusOK, summary.Code, summary.Body.String())
	assert.Contains(t, summary.Body.String(), `"request_count":2`)
	assert.NotContains(t, strings.ToLower(summary.Body.String()), "prompt")

	daily := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/daily?"+customRange, token, nil)
	require.Equal(t, http.StatusOK, daily.Code, daily.Body.String())
	assert.Contains(t, daily.Body.String(), time.Now().UTC().Format("2006-01-02"))

	breakdown := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/breakdown?"+customRange+"&group_by=model", token, nil)
	require.Equal(t, http.StatusOK, breakdown.Code, breakdown.Body.String())
	assert.Contains(t, breakdown.Body.String(), "usage-query-model")

	invalidBreakdown := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/breakdown?group_by=prompt", token, nil)
	require.Equal(t, http.StatusBadRequest, invalidBreakdown.Code, invalidBreakdown.Body.String())

	events := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/events?"+customRange+"&limit=999", token, nil)
	require.Equal(t, http.StatusOK, events.Code, events.Body.String())
	assert.NotContains(t, strings.ToLower(events.Body.String()), "prompt")
	assert.NotContains(t, events.Body.String(), key.KeyHash)
	assert.NotContains(t, events.Body.String(), "sk-full")

	var eventRows []map[string]any
	require.NoError(t, json.Unmarshal(events.Body.Bytes(), &eventRows))
	require.Len(t, eventRows, 2)
}

func seedUsageQueryData(t *testing.T, q *repo.Queries, userID pgtype.UUID) (db.Provider, db.Model, db.VirtualKey) {
	t.Helper()
	provider, err := q.CreateProvider(context.Background(), db.CreateProviderParams{
		Name:            "usage-query-provider",
		ProviderType:    "deepseek",
		BaseUrl:         "https://deepseek.example",
		ApiKeyEncrypted: "placeholder",
		IsEnabled:       true,
		CircuitState:    "closed",
	})
	require.NoError(t, err)
	model, err := q.CreateModel(context.Background(), db.CreateModelParams{
		ProviderID:       provider.ID,
		PlatformName:     "usage-query-model",
		UpstreamName:     "deepseek-chat",
		IsEnabled:        true,
		MaxContextTokens: 4096,
		MaxOutputTokens:  1024,
	})
	require.NoError(t, err)
	key, err := q.CreateKey(context.Background(), db.CreateKeyParams{
		UserID:    userID,
		KeyHash:   strings.ReplaceAll(uuid.NewString(), "-", "") + strings.ReplaceAll(uuid.NewString(), "-", ""),
		KeyPrefix: "sk-full...abcd",
		Name:      "usage-query-key",
		Status:    "active",
	})
	require.NoError(t, err)
	return provider, model, key
}

func seedUsageQueryEvents(t *testing.T, q *repo.Queries, rawDB settingsIntegrationDB, userID, keyID, providerID, modelID pgtype.UUID) {
	t.Helper()
	ctx := context.Background()
	for _, status := range []string{"success", "error"} {
		event, err := q.InsertUsageEvent(ctx, db.InsertUsageEventParams{
			RequestID:            "usage-query-req-" + status,
			UserID:               userID,
			KeyID:                keyID,
			ProviderID:           providerID,
			ModelID:              modelID,
			RequestStatus:        status,
			InputTokens:          10,
			OutputTokens:         20,
			TotalTokens:          30,
			CacheHitInputTokens:  1,
			CacheMissInputTokens: 9,
			UpstreamCost:         numericForTest(t, "0.10"),
			InternalCost:         numericForTest(t, "0.20"),
			Currency:             "CNY",
			LatencyMs:            100,
			UsageSource:          "upstream",
			IsEstimated:          false,
			ReconciliationStatus: "pending",
			IsStreaming:          false,
			StreamInterrupted:    false,
		})
		require.NoError(t, err)
		_, err = rawDB.Exec(ctx, `UPDATE usage_events SET prompt_content = $1 WHERE id = $2 AND created_at = $3`, "secret prompt", event.ID, event.CreatedAt)
		require.NoError(t, err)
	}
}

func numericForTest(t *testing.T, value string) pgtype.Numeric {
	t.Helper()
	var n pgtype.Numeric
	require.NoError(t, n.Scan(value))
	return n
}
