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

func TestPhase3UsageQueries(t *testing.T) {
	router, q, rawDB, _ := setupPhase3ManagementRouter(t)
	root := testutil.SeedUser(t, q.Queries, "root-usage-queries", "password123", "super_admin")
	token := loginSettingsIntegration(t, router, "root-usage-queries", "password123")
	provider, model, key := seedUsageQueryData(t, q, root.ID)
	seedUsageQueryEvents(t, q, rawDB, root.ID, key.ID, provider.ID, model.ID)
	now := time.Now().UTC()
	startAt := now.AddDate(0, 0, -1).Format(time.RFC3339)
	endAt := now.AddDate(0, 0, 1).Format(time.RFC3339)
	customRange := "preset=custom&start_at=" + url.QueryEscape(startAt) + "&end_at=" + url.QueryEscape(endAt)
	filterQuery := "&user_id=" + repo.ToUUID(root.ID).String() +
		"&key_id=" + repo.ToUUID(key.ID).String() +
		"&provider_id=" + repo.ToUUID(provider.ID).String() +
		"&model_id=" + repo.ToUUID(model.ID).String()

	summary := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/summary?"+customRange, token, nil)
	require.Equal(t, http.StatusOK, summary.Code, summary.Body.String())
	var summaryBody map[string]any
	require.NoError(t, json.Unmarshal(summary.Body.Bytes(), &summaryBody))
	assert.Equal(t, float64(2), summaryBody["request_count"])
	assert.Equal(t, float64(1), summaryBody["success_count"])
	assert.Equal(t, float64(1), summaryBody["error_count"])
	assert.Equal(t, float64(20), summaryBody["input_tokens"])
	assert.Equal(t, float64(40), summaryBody["output_tokens"])
	assert.Equal(t, float64(60), summaryBody["total_tokens"])
	assert.NotContains(t, strings.ToLower(summary.Body.String()), "prompt")

	filteredSummary := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/summary?"+customRange+"&status=success&usage_source=upstream", token, nil)
	require.Equal(t, http.StatusOK, filteredSummary.Code, filteredSummary.Body.String())
	var filteredSummaryBody map[string]any
	require.NoError(t, json.Unmarshal(filteredSummary.Body.Bytes(), &filteredSummaryBody))
	assert.Equal(t, float64(1), filteredSummaryBody["request_count"])
	assert.Equal(t, float64(1), filteredSummaryBody["success_count"])

	daily := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/daily?"+customRange, token, nil)
	require.Equal(t, http.StatusOK, daily.Code, daily.Body.String())
	var dailyRows []map[string]any
	require.NoError(t, json.Unmarshal(daily.Body.Bytes(), &dailyRows))
	require.Len(t, dailyRows, 1)
	assert.Equal(t, now.Format("2006-01-02"), dailyRows[0]["date"])
	assert.Equal(t, float64(2), dailyRows[0]["request_count"])
	assert.Equal(t, float64(60), dailyRows[0]["total_tokens"])

	filteredDaily := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/daily?"+customRange+filterQuery, token, nil)
	require.Equal(t, http.StatusOK, filteredDaily.Code, filteredDaily.Body.String())
	var filteredDailyRows []map[string]any
	require.NoError(t, json.Unmarshal(filteredDaily.Body.Bytes(), &filteredDailyRows))
	require.Len(t, filteredDailyRows, 1)
	assert.Equal(t, float64(2), filteredDailyRows[0]["request_count"])

	filteredDailyByStatus := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/daily?"+customRange+"&status=error&usage_source=estimated", token, nil)
	require.Equal(t, http.StatusOK, filteredDailyByStatus.Code, filteredDailyByStatus.Body.String())
	var filteredDailyByStatusRows []map[string]any
	require.NoError(t, json.Unmarshal(filteredDailyByStatus.Body.Bytes(), &filteredDailyByStatusRows))
	require.Len(t, filteredDailyByStatusRows, 1)
	assert.Equal(t, float64(1), filteredDailyByStatusRows[0]["request_count"])

	breakdown := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/breakdown?"+customRange+"&group_by=model", token, nil)
	require.Equal(t, http.StatusOK, breakdown.Code, breakdown.Body.String())
	var breakdownRows []map[string]any
	require.NoError(t, json.Unmarshal(breakdown.Body.Bytes(), &breakdownRows))
	require.Len(t, breakdownRows, 1)
	assert.Equal(t, model.PlatformName, breakdownRows[0]["group_name"])
	assert.Equal(t, repo.ToUUID(model.ID).String(), breakdownRows[0]["group_id"])
	assert.Equal(t, float64(2), breakdownRows[0]["request_count"])

	filteredBreakdown := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/breakdown?"+customRange+"&group_by=provider"+filterQuery, token, nil)
	require.Equal(t, http.StatusOK, filteredBreakdown.Code, filteredBreakdown.Body.String())
	var filteredBreakdownRows []map[string]any
	require.NoError(t, json.Unmarshal(filteredBreakdown.Body.Bytes(), &filteredBreakdownRows))
	require.Len(t, filteredBreakdownRows, 1)
	assert.Equal(t, provider.Name, filteredBreakdownRows[0]["group_name"])
	assert.Equal(t, float64(2), filteredBreakdownRows[0]["request_count"])

	filteredBreakdownByStatus := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/breakdown?"+customRange+"&group_by=status&status=error&usage_source=estimated", token, nil)
	require.Equal(t, http.StatusOK, filteredBreakdownByStatus.Code, filteredBreakdownByStatus.Body.String())
	var filteredBreakdownByStatusRows []map[string]any
	require.NoError(t, json.Unmarshal(filteredBreakdownByStatus.Body.Bytes(), &filteredBreakdownByStatusRows))
	require.Len(t, filteredBreakdownByStatusRows, 1)
	assert.Equal(t, "error", filteredBreakdownByStatusRows[0]["group_name"])
	assert.Equal(t, float64(1), filteredBreakdownByStatusRows[0]["request_count"])

	invalidBreakdown := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/breakdown?group_by=prompt", token, nil)
	require.Equal(t, http.StatusBadRequest, invalidBreakdown.Code, invalidBreakdown.Body.String())
	invalidStatus := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/events?status=bad", token, nil)
	require.Equal(t, http.StatusBadRequest, invalidStatus.Code, invalidStatus.Body.String())
	invalidUsageSource := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/events?usage_source=prompt", token, nil)
	require.Equal(t, http.StatusBadRequest, invalidUsageSource.Code, invalidUsageSource.Body.String())

	events := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/events?"+customRange+filterQuery+"&limit=999", token, nil)
	require.Equal(t, http.StatusOK, events.Code, events.Body.String())
	assert.NotContains(t, strings.ToLower(events.Body.String()), "prompt")
	assert.NotContains(t, events.Body.String(), key.KeyHash)
	assert.NotContains(t, events.Body.String(), "sk-full")

	var eventRows []map[string]any
	require.NoError(t, json.Unmarshal(events.Body.Bytes(), &eventRows))
	require.Len(t, eventRows, 2)
	for _, row := range eventRows {
		assert.Equal(t, repo.ToUUID(root.ID).String(), row["user_id"])
		assert.Equal(t, repo.ToUUID(key.ID).String(), row["key_id"])
		assert.Equal(t, repo.ToUUID(provider.ID).String(), row["provider_id"])
		assert.Equal(t, repo.ToUUID(model.ID).String(), row["model_id"])
	}

	filteredEvents := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/events?"+customRange+"&status=error&usage_source=estimated", token, nil)
	require.Equal(t, http.StatusOK, filteredEvents.Code, filteredEvents.Body.String())
	var filteredEventRows []map[string]any
	require.NoError(t, json.Unmarshal(filteredEvents.Body.Bytes(), &filteredEventRows))
	require.Len(t, filteredEventRows, 1)
	assert.Equal(t, "error", filteredEventRows[0]["request_status"])
	assert.Equal(t, "estimated", filteredEventRows[0]["usage_source"])

	trend := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/trend?range=24h&group_by=user", token, nil)
	require.Equal(t, http.StatusOK, trend.Code, trend.Body.String())
	var trendBody map[string]any
	require.NoError(t, json.Unmarshal(trend.Body.Bytes(), &trendBody))
	assert.Equal(t, "24h", trendBody["range"])
	assert.Equal(t, "minute", trendBody["bucket"])
	assert.Equal(t, "user", trendBody["group_by"])
	points, ok := trendBody["points"].([]any)
	require.True(t, ok)
	require.NotEmpty(t, points)
	assert.NotContains(t, strings.ToLower(trend.Body.String()), "prompt")

	invalidTrendRange := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/trend?range=year&group_by=model", token, nil)
	require.Equal(t, http.StatusBadRequest, invalidTrendRange.Code, invalidTrendRange.Body.String())
}

func TestOrdinaryUserCanReadOnlyOwnUsage(t *testing.T) {
	router, q, rawDB, _ := setupPhase3ManagementRouter(t)
	alice := testutil.SeedUser(t, q.Queries, "usage-alice", "password123", "user")
	bob := testutil.SeedUser(t, q.Queries, "usage-bob", "password123", "user")
	token := loginSettingsIntegration(t, router, "usage-alice", "password123")
	provider, model, aliceKey := seedUsageQueryData(t, q, alice.ID)
	_, _, bobKey := seedUsageQueryData(t, q, bob.ID)
	seedUsageQueryEvents(t, q, rawDB, alice.ID, aliceKey.ID, provider.ID, model.ID)
	seedUsageQueryEvents(t, q, rawDB, bob.ID, bobKey.ID, provider.ID, model.ID)
	now := time.Now().UTC()
	startAt := now.AddDate(0, 0, -1).Format(time.RFC3339)
	endAt := now.AddDate(0, 0, 1).Format(time.RFC3339)
	customRange := "preset=custom&start_at=" + url.QueryEscape(startAt) + "&end_at=" + url.QueryEscape(endAt)
	bobFilter := "&user_id=" + repo.ToUUID(bob.ID).String()

	summary := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/summary?"+customRange+bobFilter, token, nil)
	require.Equal(t, http.StatusOK, summary.Code, summary.Body.String())
	var summaryBody map[string]any
	require.NoError(t, json.Unmarshal(summary.Body.Bytes(), &summaryBody))
	assert.Equal(t, float64(2), summaryBody["request_count"])
	assert.Equal(t, float64(60), summaryBody["total_tokens"])

	events := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/events?"+customRange+bobFilter+"&limit=10", token, nil)
	require.Equal(t, http.StatusOK, events.Code, events.Body.String())
	var eventRows []map[string]any
	require.NoError(t, json.Unmarshal(events.Body.Bytes(), &eventRows))
	require.Len(t, eventRows, 2)
	for _, row := range eventRows {
		assert.Equal(t, repo.ToUUID(alice.ID).String(), row["user_id"])
	}

	today := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/today", token, nil)
	require.Equal(t, http.StatusOK, today.Code, today.Body.String())
	var todayBody map[string]any
	require.NoError(t, json.Unmarshal(today.Body.Bytes(), &todayBody))
	assert.Equal(t, float64(2), todayBody["request_count"])

	users := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/users", token, nil)
	require.Equal(t, http.StatusForbidden, users.Code, users.Body.String())

	trend := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/trend?range=7d&group_by=model"+bobFilter, token, nil)
	require.Equal(t, http.StatusOK, trend.Code, trend.Body.String())
	var trendBody map[string]any
	require.NoError(t, json.Unmarshal(trend.Body.Bytes(), &trendBody))
	points, ok := trendBody["points"].([]any)
	require.True(t, ok)
	require.NotEmpty(t, points)
	for _, rawPoint := range points {
		point := rawPoint.(map[string]any)
		assert.Equal(t, model.PlatformName, point["group_name"])
	}

	userTrend := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/usage/trend?range=7d&group_by=user", token, nil)
	require.Equal(t, http.StatusBadRequest, userTrend.Code, userTrend.Body.String())
}

func seedUsageQueryData(t *testing.T, q *repo.Queries, userID pgtype.UUID) (db.Provider, db.Model, db.VirtualKey) {
	t.Helper()
	suffix := uuid.NewString()[:8]
	provider, err := q.CreateProvider(context.Background(), db.CreateProviderParams{
		Name:            "usage-query-provider-" + suffix,
		ProviderType:    "deepseek",
		BaseUrl:         "https://deepseek.example",
		ApiKeyEncrypted: "placeholder",
		IsEnabled:       true,
		CircuitState:    "closed",
	})
	require.NoError(t, err)
	model, err := q.CreateModel(context.Background(), db.CreateModelParams{
		ProviderID:       provider.ID,
		PlatformName:     "usage-query-model-" + suffix,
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
		Name:      "usage-query-key-" + suffix,
		Status:    "active",
	})
	require.NoError(t, err)
	return provider, model, key
}

func seedUsageQueryEvents(t *testing.T, q *repo.Queries, rawDB settingsIntegrationDB, userID, keyID, providerID, modelID pgtype.UUID) {
	t.Helper()
	ctx := context.Background()
	for _, row := range []struct {
		status      string
		source      string
		isEstimated bool
	}{
		{status: "success", source: "upstream", isEstimated: false},
		{status: "error", source: "estimated", isEstimated: true},
	} {
		event, err := q.InsertUsageEvent(ctx, db.InsertUsageEventParams{
			RequestID:            "usage-query-req-" + row.status,
			UserID:               userID,
			KeyID:                keyID,
			ProviderID:           providerID,
			ModelID:              modelID,
			RequestStatus:        row.status,
			InputTokens:          10,
			OutputTokens:         20,
			TotalTokens:          30,
			CacheHitInputTokens:  1,
			CacheMissInputTokens: 9,
			UpstreamCost:         numericForTest(t, "0.10"),
			InternalCost:         numericForTest(t, "0.20"),
			Currency:             "CNY",
			LatencyMs:            100,
			UsageSource:          row.source,
			IsEstimated:          row.isEstimated,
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
