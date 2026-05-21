//go:build integration

package worker

import (
	"context"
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

type workerSeed struct {
	user     db.User
	key      db.VirtualKey
	provider db.Provider
	model    db.Model
}

func seedWorkerUsage(t *testing.T, q *repo.Queries) workerSeed {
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
	cost := pgtype.Numeric{}
	require.NoError(t, cost.Scan("0.001"))
	for _, status := range []string{"success", "error"} {
		_, err = q.InsertUsageEvent(ctx, db.InsertUsageEventParams{
			RequestID:            "req-" + status,
			UserID:               user.ID,
			KeyID:                key.ID,
			ProviderID:           providerRow.ID,
			ModelID:              model.ID,
			RequestStatus:        status,
			InputTokens:          4,
			OutputTokens:         2,
			TotalTokens:          6,
			UpstreamCost:         cost,
			InternalCost:         cost,
			Currency:             "CNY",
			UsageSource:          "upstream",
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
