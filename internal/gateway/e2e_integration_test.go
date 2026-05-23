//go:build integration

package gateway

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/testutil"
)

func TestE2ENonStreamingSuccessRecordsUsageBudgetAndStats(t *testing.T) {
	router, ctx := setupGatewayRouter(t, testutil.DeepSeekScenarioNonStreamingSuccess)

	w := performGatewayChat(router, ctx.PlaintextKey, "req-e2e-success", false, nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	usage := getUsageByRequestID(t, ctx, "req-e2e-success")
	assert.EqualValues(t, 8, usage.TotalTokens)
	reservation, err := ctx.Repo.GetBudgetReservation(context.Background(), "req-e2e-success")
	require.NoError(t, err)
	assert.Equal(t, "finalized", reservation.Status)

	stats, err := ctx.Redis.HGetAll(context.Background(), "stats:today:global").Result()
	require.NoError(t, err)
	assert.Equal(t, "1", stats["request_count"])
	assert.Equal(t, "8", stats["total_tokens"])
}

func TestE2EBudgetExceededDoesNotCallProvider(t *testing.T) {
	router, ctx := setupGatewayRouterWithOptions(t, testutil.DeepSeekScenarioNonStreamingSuccess, gatewaySetupOptions{TokenLimit: 1})

	w := performGatewayChat(router, ctx.PlaintextKey, "req-e2e-budget", false, nil)

	require.Equal(t, http.StatusPaymentRequired, w.Code, w.Body.String())
	assert.Equal(t, 0, ctx.Mock.Calls())
	assert.NotContains(t, w.Body.String(), ctx.PlaintextKey)
}

func TestE2ETPMExceededBeforeProviderCall(t *testing.T) {
	router, ctx := setupGatewayRouterWithOptions(t, testutil.DeepSeekScenarioNonStreamingSuccess, gatewaySetupOptions{TPMLimit: 1})

	w := performGatewayChat(router, ctx.PlaintextKey, "req-e2e-tpm", false, nil)

	require.Equal(t, http.StatusTooManyRequests, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "token_rate_limited")
	assert.Equal(t, 0, ctx.Mock.Calls())
	assert.Equal(t, 1, countGatewayLogs(t, ctx, "req-e2e-tpm", "token_rate_limited"))
}

func TestE2ECurrencyBudgetExceededDoesNotCallProvider(t *testing.T) {
	router, ctx := setupGatewayRouterWithOptions(t, testutil.DeepSeekScenarioNonStreamingSuccess, gatewaySetupOptions{
		TokenLimit:    1000,
		CurrencyLimit: "0.000001",
	})

	w := performGatewayChat(router, ctx.PlaintextKey, "req-e2e-currency-budget", false, nil)

	require.Equal(t, http.StatusPaymentRequired, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "budget_exceeded")
	assert.Equal(t, 0, ctx.Mock.Calls())
	assert.EqualValues(t, 0, currentTPM(t, ctx))
}

func TestE2ERejectedRequestWritesGatewayRequestLog(t *testing.T) {
	router, ctx := setupGatewayRouterWithOptions(t, testutil.DeepSeekScenarioNonStreamingSuccess, gatewaySetupOptions{CurrencyLimit: "0.000001"})

	w := performGatewayChat(router, ctx.PlaintextKey, "req-e2e-rejected-log", false, nil)

	require.Equal(t, http.StatusPaymentRequired, w.Code, w.Body.String())
	assert.Equal(t, 0, ctx.Mock.Calls())
	assert.Equal(t, 1, countGatewayLogs(t, ctx, "req-e2e-rejected-log", "budget_exceeded"))
	assert.NotContains(t, w.Body.String(), ctx.PlaintextKey)
	assert.NotContains(t, w.Body.String(), "Authorization")
	assert.NotContains(t, w.Body.String(), "hello")
	assert.NotContains(t, w.Body.String(), "test-upstream-key")
}

func TestE2EAlertOnlyBudgetDoesNotBlock(t *testing.T) {
	router, ctx := setupGatewayRouterWithOptions(t, testutil.DeepSeekScenarioNonStreamingSuccess, gatewaySetupOptions{
		CurrencyLimit:  "0.000001",
		ActionOnExceed: "alert_only",
	})

	w := performGatewayChat(router, ctx.PlaintextKey, "req-e2e-alert-only-budget", false, nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, 1, ctx.Mock.Calls())
	assert.Equal(t, 0, countGatewayLogs(t, ctx, "req-e2e-alert-only-budget", "budget_exceeded"))
}

func TestE2EReduceRateBudgetBlocksLikeHardLimit(t *testing.T) {
	router, ctx := setupGatewayRouterWithOptions(t, testutil.DeepSeekScenarioNonStreamingSuccess, gatewaySetupOptions{
		CurrencyLimit:  "0.000001",
		ActionOnExceed: "reduce_rate",
	})

	w := performGatewayChat(router, ctx.PlaintextKey, "req-e2e-reduce-rate-budget", false, nil)

	require.Equal(t, http.StatusPaymentRequired, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "budget_exceeded")
	assert.Equal(t, 0, ctx.Mock.Calls())
}

func TestE2ECircuitBreakerStopsProviderCalls(t *testing.T) {
	router, ctx := setupGatewayRouterWithOptions(t, testutil.DeepSeekScenario500, gatewaySetupOptions{
		FailureThreshold: 2,
		OpenDuration:     time.Minute,
	})

	first := performGatewayChat(router, ctx.PlaintextKey, "req-e2e-circuit-1", false, nil)
	second := performGatewayChat(router, ctx.PlaintextKey, "req-e2e-circuit-2", false, nil)
	require.Equal(t, http.StatusBadGateway, first.Code)
	require.Equal(t, http.StatusBadGateway, second.Code)
	ctx.Mock.ResetCalls()

	third := performGatewayChat(router, ctx.PlaintextKey, "req-e2e-circuit-3", false, nil)

	require.Equal(t, http.StatusServiceUnavailable, third.Code, third.Body.String())
	assert.Equal(t, 0, ctx.Mock.Calls())
	assert.NotContains(t, third.Body.String(), "provider error")
}

func countGatewayLogs(t *testing.T, ctx gatewayTestContext, requestID string, errorCode string) int {
	t.Helper()
	var count int
	err := ctx.Pool.QueryRow(context.Background(), `
		SELECT count(*)
		FROM gateway_request_logs
		WHERE request_id = $1 AND error_code = $2
	`, requestID, errorCode).Scan(&count)
	require.NoError(t, err)
	return count
}

func currentTPM(t *testing.T, ctx gatewayTestContext) int64 {
	t.Helper()
	keys, err := ctx.Redis.Keys(context.Background(), "ratelimit:key:*:tpm:*").Result()
	require.NoError(t, err)
	var total int64
	for _, key := range keys {
		value, err := ctx.Redis.Get(context.Background(), key).Int64()
		require.NoError(t, err)
		total += value
	}
	return total
}
