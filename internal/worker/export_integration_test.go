//go:build integration

package worker

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/pkg/crypto"
	"github.com/company/llm-gateway/internal/repo"
	"github.com/company/llm-gateway/internal/testutil"
	"github.com/company/llm-gateway/internal/worker/exporter"
)

func TestExportWorkerWritesSafeUsageCSV(t *testing.T) {
	containers := testutil.StartContainers(t)
	testutil.RunMigrations(t, containers.Pool)
	q := repo.New(containers.Pool)
	seed := seedExportUsage(t, q)
	exportDir := t.TempDir()
	params, err := json.Marshal(map[string]any{
		"type":     "usage_summary",
		"preset":   "custom",
		"start_at": time.Now().Add(-time.Hour).UTC(),
		"end_at":   time.Now().Add(time.Hour).UTC(),
		"max_rows": 100,
	})
	require.NoError(t, err)
	task, err := q.CreateExportTask(context.Background(), db.CreateExportTaskParams{
		CreatorID: seed.user.ID,
		Params:    params,
	})
	require.NoError(t, err)

	exp := exporter.New(q, exporter.NewDBQuery(containers.Pool), exporter.Config{Directory: exportDir})
	processed, err := exp.RunOnce(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, processed)

	task, err = q.GetExportTask(context.Background(), task.ID)
	require.NoError(t, err)
	require.Equal(t, "success", task.Status)
	require.NotNil(t, task.FilePath)
	body, err := os.ReadFile(*task.FilePath)
	require.NoError(t, err)
	text := string(body)
	assert.Contains(t, text, "test...port")
	assert.NotContains(t, text, "test-export")
	assert.NotContains(t, strings.ToLower(text), "prompt")
	assert.NotContains(t, strings.ToLower(text), "response")

	rows, err := csv.NewReader(strings.NewReader(text)).ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, "date", rows[0][0])
	assert.Equal(t, "1", rows[1][8])
	assert.Equal(t, "CNY", rows[1][16])
}

func TestExportWorkerRepairsTimedOutTask(t *testing.T) {
	containers := testutil.StartContainers(t)
	testutil.RunMigrations(t, containers.Pool)
	q := repo.New(containers.Pool)
	user := testutil.SeedUser(t, q.Queries, "export-timeout-user", "password123", "user")
	task, err := q.CreateExportTask(context.Background(), db.CreateExportTaskParams{
		CreatorID: user.ID,
		Params:    []byte(`{"type":"usage_summary","preset":"7d","max_rows":100}`),
	})
	require.NoError(t, err)
	_, err = containers.Pool.Exec(context.Background(), `
UPDATE export_tasks
SET status = 'running', heartbeat_at = now() - interval '2 hours'
WHERE id = $1
`, task.ID)
	require.NoError(t, err)

	exp := exporter.New(q, exporter.NewDBQuery(containers.Pool), exporter.Config{Directory: t.TempDir(), TaskTimeout: time.Hour})
	processed, err := exp.RunOnce(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, processed)

	task, err = q.GetExportTask(context.Background(), task.ID)
	require.NoError(t, err)
	assert.Equal(t, "failed", task.Status)
	require.NotNil(t, task.ErrorMessage)
	assert.Equal(t, "export_timeout", *task.ErrorMessage)
}

type exportSeed struct {
	user db.User
}

func seedExportUsage(t *testing.T, q *repo.Queries) exportSeed {
	t.Helper()
	ctx := context.Background()
	user := testutil.SeedUser(t, q.Queries, "export-user", "password123", "user")
	key, err := q.CreateKey(ctx, db.CreateKeyParams{
		UserID:    user.ID,
		KeyHash:   crypto.HashKey("test-export"),
		KeyPrefix: "test-export",
		Name:      "export-key",
		Status:    "active",
	})
	require.NoError(t, err)
	providerRow, err := q.CreateProvider(ctx, db.CreateProviderParams{
		Name:            "export-provider",
		ProviderType:    "deepseek",
		BaseUrl:         "http://example",
		ApiKeyEncrypted: "provider-fixture",
		IsEnabled:       true,
		CircuitState:    "closed",
	})
	require.NoError(t, err)
	model, err := q.CreateModel(ctx, db.CreateModelParams{
		ProviderID:       providerRow.ID,
		PlatformName:     "export-model",
		UpstreamName:     "deepseek-chat",
		IsEnabled:        true,
		MaxContextTokens: 1000,
		MaxOutputTokens:  100,
	})
	require.NoError(t, err)
	cost := pgtype.Numeric{}
	require.NoError(t, cost.Scan("0.001"))
	_, err = q.InsertUsageEvent(ctx, db.InsertUsageEventParams{
		RequestID:            "export-req",
		UserID:               user.ID,
		KeyID:                key.ID,
		ProviderID:           providerRow.ID,
		ModelID:              model.ID,
		RequestStatus:        "success",
		InputTokens:          4,
		OutputTokens:         2,
		TotalTokens:          6,
		UpstreamCost:         cost,
		InternalCost:         cost,
		Currency:             "CNY",
		LatencyMs:            120,
		UsageSource:          "upstream",
		ReconciliationStatus: "completed",
	})
	require.NoError(t, err)
	return exportSeed{user: user}
}
