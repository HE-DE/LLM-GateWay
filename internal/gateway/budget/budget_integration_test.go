//go:build integration

package budget

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/pkg/crypto"
	"github.com/company/llm-gateway/internal/repo"
	"github.com/company/llm-gateway/internal/testutil"
)

func TestBudgetReservationPersistsInPostgreSQL(t *testing.T) {
	containers := testutil.StartContainers(t)
	testutil.RunMigrations(t, containers.Pool)

	q := repo.New(containers.Pool)
	user := testutil.SeedUser(t, q.Queries, "budget-user", "password123", "user")
	key, err := q.CreateKey(context.Background(), db.CreateKeyParams{
		UserID:    user.ID,
		KeyHash:   crypto.HashKey("sk-budget"),
		KeyPrefix: crypto.PrefixKey("sk-budget"),
		Name:      "budget",
		Status:    "active",
	})
	require.NoError(t, err)

	service := NewService(q, containers.Redis, fixedBudgetTime())
	_, err = service.Reserve(context.Background(), ReserveInput{
		RequestID:       "req-integration",
		KeyID:           repo.ToUUID(key.ID),
		UserID:          repo.ToUUID(user.ID),
		EstimatedTokens: 10,
		Policies: []PolicyReservation{{
			PolicyID:        uuid.New(),
			PeriodKey:       "20260521",
			LimitTokens:     100,
			EstimatedTokens: 10,
		}},
	})
	require.NoError(t, err)

	stored, err := q.GetBudgetReservation(context.Background(), "req-integration")
	require.NoError(t, err)
	require.Equal(t, "reserved", stored.Status)
	require.EqualValues(t, 10, stored.EstimatedTokens)
}
