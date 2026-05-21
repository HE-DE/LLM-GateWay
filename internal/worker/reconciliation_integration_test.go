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
	"github.com/company/llm-gateway/internal/gateway/budget"
	"github.com/company/llm-gateway/internal/pkg/crypto"
	"github.com/company/llm-gateway/internal/repo"
	"github.com/company/llm-gateway/internal/testutil"
)

func TestReconciliation(t *testing.T) {
	containers := testutil.StartContainers(t)
	testutil.RunMigrations(t, containers.Pool)
	q := repo.New(containers.Pool)
	seed := seedReconciliationUsage(t, q)

	budgetService := budget.NewRuntimeService(q, containers.Redis)
	_, err := budgetService.Reserve(context.Background(), budget.ReserveInput{
		RequestID:           "req-reconcile",
		KeyID:               repo.ToUUID(seed.key.ID),
		UserID:              repo.ToUUID(seed.user.ID),
		EstimatedTokens:     20,
		EstimatedCostMicros: 0,
		Policies: []budget.PolicyReservation{{
			PolicyID:        repo.ToUUID(seed.policy.ID),
			PeriodKey:       budget.PeriodKey("daily", time.Now()),
			LimitTokens:     100,
			EstimatedTokens: 20,
		}},
	})
	require.NoError(t, err)

	reconciler := NewReconciler(containers.Pool, budgetService, 100)
	processed, err := reconciler.RunOnce(context.Background(), time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, 1, processed)

	usage := getUsageStatus(t, containers.Pool, "req-reconcile")
	assert.Equal(t, "completed", usage)
	reservation, err := q.GetBudgetReservation(context.Background(), "req-reconcile")
	require.NoError(t, err)
	assert.Equal(t, "finalized", reservation.Status)

	processed, err = reconciler.RunOnce(context.Background(), time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, 0, processed)
}

type reconciliationSeed struct {
	user   db.User
	key    db.VirtualKey
	model  db.Model
	policy db.BudgetPolicy
}

func seedReconciliationUsage(t *testing.T, q *repo.Queries) reconciliationSeed {
	t.Helper()
	ctx := context.Background()
	user := testutil.SeedUser(t, q.Queries, "recon-user", "password123", "user")
	key, err := q.CreateKey(ctx, db.CreateKeyParams{
		UserID:    user.ID,
		KeyHash:   crypto.HashKey("sk-recon"),
		KeyPrefix: crypto.PrefixKey("sk-recon"),
		Name:      "recon",
		Status:    "active",
	})
	require.NoError(t, err)
	providerRow, err := q.CreateProvider(ctx, db.CreateProviderParams{
		Name:            "recon-provider",
		ProviderType:    "deepseek",
		BaseUrl:         "http://example",
		ApiKeyEncrypted: "test",
		IsEnabled:       true,
		CircuitState:    "closed",
	})
	require.NoError(t, err)
	model, err := q.CreateModel(ctx, db.CreateModelParams{
		ProviderID:       providerRow.ID,
		PlatformName:     "recon-model",
		UpstreamName:     "recon-model",
		IsEnabled:        true,
		MaxContextTokens: 1000,
		MaxOutputTokens:  100,
	})
	require.NoError(t, err)
	limitTokens := int64(100)
	policy, err := q.CreateBudgetPolicy(ctx, db.CreateBudgetPolicyParams{
		Name:           "recon policy",
		TargetType:     "key",
		TargetID:       key.ID,
		BudgetType:     "daily",
		LimitTokens:    &limitTokens,
		ActionOnExceed: "block",
		IsActive:       true,
	})
	require.NoError(t, err)
	cost := pgtype.Numeric{}
	require.NoError(t, cost.Scan("0.001"))
	_, err = q.InsertUsageEvent(ctx, db.InsertUsageEventParams{
		RequestID:            "req-reconcile",
		UserID:               user.ID,
		KeyID:                key.ID,
		ProviderID:           providerRow.ID,
		ModelID:              model.ID,
		RequestStatus:        "success",
		InputTokens:          6,
		OutputTokens:         4,
		TotalTokens:          10,
		UpstreamCost:         cost,
		InternalCost:         cost,
		Currency:             "CNY",
		UsageSource:          "upstream",
		ReconciliationStatus: "pending",
	})
	require.NoError(t, err)
	return reconciliationSeed{user: user, key: key, model: model, policy: policy}
}

func getUsageStatus(t *testing.T, pool db.DBTX, requestID string) string {
	t.Helper()
	var status string
	err := pool.QueryRow(context.Background(), `SELECT reconciliation_status FROM usage_events WHERE request_id = $1`, requestID).Scan(&status)
	require.NoError(t, err)
	return status
}
