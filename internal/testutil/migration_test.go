//go:build integration

package testutil

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInitialMigrationCreatesPhase1Baseline(t *testing.T) {
	containers := StartContainers(t)
	RunMigrations(t, containers.Pool)

	ctx := context.Background()
	requiredTables := []string{
		"users",
		"roles",
		"user_roles",
		"virtual_keys",
		"key_permissions",
		"audit_logs",
		"usage_events",
		"key_allowed_models",
		"budget_reservations",
		"gateway_request_logs",
		"provider_health_events",
		"usage_aggregation_marks",
		"system_settings",
		"export_download_tokens",
	}
	for _, table := range requiredTables {
		var exists bool
		err := containers.Pool.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1
				FROM information_schema.tables
				WHERE table_schema = 'public' AND table_name = $1
			)
		`, table).Scan(&exists)
		require.NoError(t, err)
		assert.True(t, exists, table)
	}

	for _, role := range []string{"super_admin", "admin", "user"} {
		var count int
		err := containers.Pool.QueryRow(ctx, `SELECT count(*) FROM roles WHERE name = $1`, role).Scan(&count)
		require.NoError(t, err)
		assert.Equal(t, 1, count, role)
	}
}
