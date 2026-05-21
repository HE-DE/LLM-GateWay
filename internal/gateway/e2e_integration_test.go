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
