//go:build integration

package worker

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/testutil"
)

func TestPartition(t *testing.T) {
	containers := testutil.StartContainers(t)
	testutil.RunMigrations(t, containers.Pool)
	now := time.Date(2026, 5, 21, 10, 0, 0, 0, time.UTC)
	manager := NewPartitionManager(containers.Pool, 7, now)

	require.NoError(t, manager.RunOnce(context.Background()))
	require.NoError(t, manager.RunOnce(context.Background()))

	for i := 0; i < 7; i++ {
		day := now.AddDate(0, 0, i)
		var exists bool
		err := containers.Pool.QueryRow(context.Background(), `
			SELECT EXISTS (
				SELECT 1 FROM information_schema.tables
				WHERE table_schema = 'public' AND table_name = $1
			)
		`, fmt.Sprintf("usage_events_%s", day.Format("20060102"))).Scan(&exists)
		require.NoError(t, err)
		assert.True(t, exists, day.Format("2006-01-02"))
	}
}
