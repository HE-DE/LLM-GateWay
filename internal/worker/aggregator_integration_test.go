//go:build integration

package worker

import (
	"context"
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/pkg/crypto"
	"github.com/company/llm-gateway/internal/repo"
	"github.com/company/llm-gateway/internal/testutil"
)

func TestAggregator(t *testing.T) {
	containers := testutil.StartContainers(t)
	testutil.RunMigrations(t, containers.Pool)
	q := repo.New(containers.Pool)
	seed := seedWorkerUsage(t, q)

	agg := NewAggregator(containers.Pool, 100)
	processed, err := agg.RunOnce(context.Background(), time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, 2, processed)

	assertDailyAggregate(t, containers.Pool, seed.user.ID, seed.key.ID, seed.model.ID, seed.provider.ID, 2, 1, 1, 12)

	processed, err = agg.RunOnce(context.Background(), time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, 0, processed)
	assertDailyAggregate(t, containers.Pool, seed.user.ID, seed.key.ID, seed.model.ID, seed.provider.ID, 2, 1, 1, 12)

	var heartbeatCount int
	err = containers.Pool.QueryRow(context.Background(), `SELECT count(*) FROM worker_watermarks WHERE task_name = 'aggregator'`).Scan(&heartbeatCount)
	require.NoError(t, err)
	assert.Equal(t, 1, heartbeatCount)
}

func TestAggregatorSumsCostsAndWeightsAverageLatency(t *testing.T) {
	containers := testutil.StartContainers(t)
	testutil.RunMigrations(t, containers.Pool)
	q := repo.New(containers.Pool)
	seed := seedWorkerUsageWithRows(t, q, []workerUsageRow{
		{requestID: "req-cost-1", status: "success", inputTokens: 3, outputTokens: 2, totalTokens: 5, upstreamCost: "0.001", internalCost: "0.002", latencyMs: 100, estimated: false},
		{requestID: "req-cost-2", status: "success", inputTokens: 7, outputTokens: 4, totalTokens: 11, upstreamCost: "0.003", internalCost: "0.004", latencyMs: 300, estimated: true},
		{requestID: "req-cost-3", status: "error", inputTokens: 1, outputTokens: 0, totalTokens: 1, upstreamCost: "0.005", internalCost: "0.006", latencyMs: 500, estimated: false},
	})

	agg := NewAggregator(containers.Pool, 100)
	processed, err := agg.RunOnce(context.Background(), time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, 3, processed)

	assertDailyAggregateDetailed(t, containers.Pool, seed.user.ID, seed.key.ID, seed.model.ID, seed.provider.ID, dailyAggregateExpectation{
		requests:       3,
		successes:      2,
		errors:         1,
		inputTokens:    11,
		outputTokens:   6,
		totalTokens:    17,
		upstreamCost:   "0.009",
		internalCost:   "0.012",
		avgLatencyMs:   300,
		estimatedCount: 1,
	})

	processed, err = agg.RunOnce(context.Background(), time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, 0, processed)
	assertDailyAggregateDetailed(t, containers.Pool, seed.user.ID, seed.key.ID, seed.model.ID, seed.provider.ID, dailyAggregateExpectation{
		requests:       3,
		successes:      2,
		errors:         1,
		inputTokens:    11,
		outputTokens:   6,
		totalTokens:    17,
		upstreamCost:   "0.009",
		internalCost:   "0.012",
		avgLatencyMs:   300,
		estimatedCount: 1,
	})
}

type workerSeed struct {
	user     db.User
	key      db.VirtualKey
	provider db.Provider
	model    db.Model
}

func seedWorkerUsage(t *testing.T, q *repo.Queries) workerSeed {
	t.Helper()
	return seedWorkerUsageWithRows(t, q, []workerUsageRow{
		{requestID: "req-success", status: "success", inputTokens: 4, outputTokens: 2, totalTokens: 6, upstreamCost: "0.001", internalCost: "0.001", latencyMs: 0, estimated: false},
		{requestID: "req-error", status: "error", inputTokens: 4, outputTokens: 2, totalTokens: 6, upstreamCost: "0.001", internalCost: "0.001", latencyMs: 0, estimated: false},
	})
}

type workerUsageRow struct {
	requestID    string
	status       string
	inputTokens  int32
	outputTokens int32
	totalTokens  int32
	upstreamCost string
	internalCost string
	latencyMs    int32
	estimated    bool
}

func seedWorkerUsageWithRows(t *testing.T, q *repo.Queries, rows []workerUsageRow) workerSeed {
	t.Helper()
	ctx := context.Background()
	user := testutil.SeedUser(t, q.Queries, "worker-user", "password123", "user")
	key, err := q.CreateKey(ctx, db.CreateKeyParams{
		UserID:    user.ID,
		KeyHash:   crypto.HashKey("sk-worker"),
		KeyPrefix: crypto.PrefixKey("sk-worker"),
		Name:      "worker",
		Status:    "active",
	})
	require.NoError(t, err)
	providerRow, err := q.CreateProvider(ctx, db.CreateProviderParams{
		Name:            "worker-provider",
		ProviderType:    "deepseek",
		BaseUrl:         "http://example",
		ApiKeyEncrypted: "test",
		IsEnabled:       true,
		CircuitState:    "closed",
	})
	require.NoError(t, err)
	model, err := q.CreateModel(ctx, db.CreateModelParams{
		ProviderID:       providerRow.ID,
		PlatformName:     "worker-model",
		UpstreamName:     "worker-model",
		IsEnabled:        true,
		MaxContextTokens: 1000,
		MaxOutputTokens:  100,
	})
	require.NoError(t, err)
	for i, row := range rows {
		upstreamCost := pgtype.Numeric{}
		require.NoError(t, upstreamCost.Scan(row.upstreamCost))
		internalCost := pgtype.Numeric{}
		require.NoError(t, internalCost.Scan(row.internalCost))
		requestID := row.requestID
		if requestID == "" {
			requestID = fmt.Sprintf("req-%d", i)
		}
		source := "upstream"
		if row.estimated {
			source = "estimated"
		}
		_, err = q.InsertUsageEvent(ctx, db.InsertUsageEventParams{
			RequestID:            requestID,
			UserID:               user.ID,
			KeyID:                key.ID,
			ProviderID:           providerRow.ID,
			ModelID:              model.ID,
			RequestStatus:        row.status,
			InputTokens:          row.inputTokens,
			OutputTokens:         row.outputTokens,
			TotalTokens:          row.totalTokens,
			UpstreamCost:         upstreamCost,
			InternalCost:         internalCost,
			Currency:             "CNY",
			LatencyMs:            row.latencyMs,
			UsageSource:          source,
			IsEstimated:          row.estimated,
			ReconciliationStatus: "completed",
		})
		require.NoError(t, err)
	}
	return workerSeed{user: user, key: key, provider: providerRow, model: model}
}

func assertDailyAggregate(t *testing.T, pool db.DBTX, userID, keyID, modelID, providerID pgtype.UUID, requests, successes, errors, tokens int64) {
	t.Helper()
	var gotRequests, gotSuccesses, gotErrors, gotTokens int64
	err := pool.QueryRow(context.Background(), `
		SELECT request_count, success_count, error_count, total_tokens
		FROM daily_aggregates
		WHERE user_id = $1 AND key_id = $2 AND model_id = $3 AND provider_id = $4
	`, userID, keyID, modelID, providerID).Scan(&gotRequests, &gotSuccesses, &gotErrors, &gotTokens)
	require.NoError(t, err)
	assert.Equal(t, requests, gotRequests)
	assert.Equal(t, successes, gotSuccesses)
	assert.Equal(t, errors, gotErrors)
	assert.Equal(t, tokens, gotTokens)
}

type dailyAggregateExpectation struct {
	requests       int64
	successes      int64
	errors         int64
	inputTokens    int64
	outputTokens   int64
	totalTokens    int64
	upstreamCost   string
	internalCost   string
	avgLatencyMs   int64
	estimatedCount int64
}

func assertDailyAggregateDetailed(t *testing.T, pool db.DBTX, userID, keyID, modelID, providerID pgtype.UUID, want dailyAggregateExpectation) {
	t.Helper()
	var gotRequests, gotSuccesses, gotErrors, gotInputTokens, gotOutputTokens, gotTotalTokens, gotAvgLatency, gotEstimated int64
	var gotUpstreamCost, gotInternalCost string
	err := pool.QueryRow(context.Background(), `
		SELECT request_count, success_count, error_count, input_tokens, output_tokens, total_tokens,
		       upstream_cost::text, internal_cost::text, avg_latency_ms, estimated_count
		FROM daily_aggregates
		WHERE user_id = $1 AND key_id = $2 AND model_id = $3 AND provider_id = $4
	`, userID, keyID, modelID, providerID).Scan(
		&gotRequests, &gotSuccesses, &gotErrors, &gotInputTokens, &gotOutputTokens, &gotTotalTokens,
		&gotUpstreamCost, &gotInternalCost, &gotAvgLatency, &gotEstimated,
	)
	require.NoError(t, err)
	assert.Equal(t, want.requests, gotRequests)
	assert.Equal(t, want.successes, gotSuccesses)
	assert.Equal(t, want.errors, gotErrors)
	assert.Equal(t, want.inputTokens, gotInputTokens)
	assert.Equal(t, want.outputTokens, gotOutputTokens)
	assert.Equal(t, want.totalTokens, gotTotalTokens)
	assertNumericEqual(t, want.upstreamCost, gotUpstreamCost)
	assertNumericEqual(t, want.internalCost, gotInternalCost)
	assert.Equal(t, want.avgLatencyMs, gotAvgLatency)
	assert.Equal(t, want.estimatedCount, gotEstimated)
}

func assertNumericEqual(t *testing.T, want string, got string) {
	t.Helper()
	wantRat := new(big.Rat)
	gotRat := new(big.Rat)
	require.NotNil(t, wantRat)
	_, ok := wantRat.SetString(want)
	require.True(t, ok)
	_, ok = gotRat.SetString(got)
	require.True(t, ok)
	assert.Equal(t, 0, wantRat.Cmp(gotRat))
}
