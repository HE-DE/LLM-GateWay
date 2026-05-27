package exporter

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

func TestCSVWriterHeaderOrder(t *testing.T) {
	var buf bytes.Buffer
	w := NewCSVWriter(&buf)

	require.NoError(t, w.WriteHeader())
	require.NoError(t, w.Close())

	rows, err := csv.NewReader(strings.NewReader(buf.String())).ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, []string{
		"date", "user_id", "user_name", "key_id", "key_name", "masked_key", "provider", "model",
		"request_count", "success_count", "error_count", "input_tokens", "output_tokens", "total_tokens",
		"upstream_cost", "internal_cost", "currency", "avg_latency_ms", "estimated_count",
	}, rows[0])
}

func TestCSVWriterUsageEventsHeaderOrderAndSensitiveOmissions(t *testing.T) {
	var buf bytes.Buffer
	w := NewCSVWriter(&buf)
	row := UsageEventRow{
		CreatedAt:    time.Date(2026, 5, 21, 10, 0, 0, 0, time.UTC),
		RequestID:    "req-1",
		UserID:       uuid.New(),
		UserName:     "alice",
		KeyID:        uuid.New(),
		KeyName:      "prod",
		KeyPrefix:    "test-key-prefix-0001",
		Provider:     "deepseek",
		Model:        "deepseek-chat",
		Status:       "success",
		InputTokens:  3,
		OutputTokens: 5,
		TotalTokens:  8,
		InternalCost: "0.01",
		UpstreamCost: "0.01",
		Currency:     "CNY",
		LatencyMs:    100,
		UsageSource:  "upstream",
	}

	require.NoError(t, w.WriteUsageEventsHeader())
	require.NoError(t, w.WriteUsageEventRow(row))
	require.NoError(t, w.Close())

	rows, err := csv.NewReader(strings.NewReader(buf.String())).ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, []string{
		"created_at", "request_id", "user_id", "user_name", "key_id", "key_name", "masked_key",
		"provider", "model", "status", "error_type", "input_tokens", "output_tokens", "total_tokens",
		"upstream_cost", "internal_cost", "currency", "latency_ms", "usage_source", "is_estimated", "is_streaming",
	}, rows[0])
	assert.Equal(t, "test...0001", rows[1][6])
	body := buf.String()
	assert.NotContains(t, body, "test-key-prefix-0001")
	assert.NotContains(t, strings.ToLower(body), "prompt")
	assert.NotContains(t, strings.ToLower(body), "response")
	assert.NotContains(t, strings.ToLower(body), "authorization")
	assert.NotContains(t, strings.ToLower(body), "secret")
}

func TestCSVWriterBudgetReportHeaderOrder(t *testing.T) {
	var buf bytes.Buffer
	w := NewCSVWriter(&buf)
	require.NoError(t, w.WriteBudgetReportHeader())
	require.NoError(t, w.WriteBudgetReportRow(BudgetReportRow{
		PolicyID:       uuid.New(),
		Name:           "global",
		TargetType:     "global",
		TargetName:     "global",
		Period:         "daily",
		LimitTokens:    "100",
		LimitCurrency:  "1.00",
		ActualTokens:   20,
		ActualCost:     "0.02",
		Currency:       "CNY",
		ActionOnExceed: "block",
		IsActive:       true,
		Status:         "active",
	}))
	require.NoError(t, w.Close())

	rows, err := csv.NewReader(strings.NewReader(buf.String())).ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, []string{
		"policy_id", "name", "target_type", "target_id", "target_name", "period",
		"limit_tokens", "limit_currency", "actual_tokens", "actual_cost", "currency",
		"action_on_exceed", "is_active", "status",
	}, rows[0])
}

func TestCSVWriterMasksKeysAndOmitsPromptAndResponseContent(t *testing.T) {
	var buf bytes.Buffer
	w := NewCSVWriter(&buf)
	row := UsageRow{
		Date:           time.Date(2026, 5, 21, 0, 0, 0, 0, time.UTC),
		UserID:         uuid.New(),
		UserName:       "alice",
		KeyID:          uuid.New(),
		KeyName:        "prod",
		KeyPrefix:      "test-key-prefix-0001",
		Provider:       "deepseek",
		Model:          "deepseek-chat",
		RequestCount:   2,
		SuccessCount:   1,
		ErrorCount:     1,
		InputTokens:    10,
		OutputTokens:   20,
		TotalTokens:    30,
		UpstreamCost:   "0.010000",
		InternalCost:   "0.020000",
		Currency:       "CNY",
		AvgLatencyMs:   123,
		EstimatedCount: 1,
	}

	require.NoError(t, w.WriteHeader())
	require.NoError(t, w.WriteRow(row))
	require.NoError(t, w.Close())

	body := buf.String()
	assert.NotContains(t, body, "test-key-prefix-0001")
	assert.Contains(t, body, "test...0001")
	assert.NotContains(t, strings.ToLower(body), "prompt")
	assert.NotContains(t, strings.ToLower(body), "response")

	rows, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, "test...0001", rows[1][5])
}

func TestCSVWriterEscapesSpreadsheetFormulaFields(t *testing.T) {
	var buf bytes.Buffer
	w := NewCSVWriter(&buf)
	row := UsageRow{
		Date:      time.Date(2026, 5, 21, 0, 0, 0, 0, time.UTC),
		UserID:    uuid.New(),
		UserName:  "=cmd",
		KeyID:     uuid.New(),
		KeyName:   "+prod",
		KeyPrefix: "test-key-prefix-0001",
		Provider:  "@provider",
		Model:     "-model",
		Currency:  "\tCNY",
	}

	require.NoError(t, w.WriteHeader())
	require.NoError(t, w.WriteRow(row))
	require.NoError(t, w.Close())

	rows, err := csv.NewReader(strings.NewReader(buf.String())).ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, "'=cmd", rows[1][2])
	assert.Equal(t, "'+prod", rows[1][4])
	assert.Equal(t, "'@provider", rows[1][6])
	assert.Equal(t, "'-model", rows[1][7])
	assert.Equal(t, "'\tCNY", rows[1][16])
}

func TestExporterClaimsTaskWritesCSVAndCompletesTask(t *testing.T) {
	store := newFakeStore()
	query := &fakeUsageQuery{rows: []UsageRow{{
		Date:           time.Date(2026, 5, 21, 0, 0, 0, 0, time.UTC),
		UserID:         uuid.New(),
		UserName:       "alice",
		KeyID:          uuid.New(),
		KeyName:        "prod",
		KeyPrefix:      "test-key-prefix-0001",
		Provider:       "deepseek",
		Model:          "deepseek-chat",
		RequestCount:   2,
		SuccessCount:   1,
		ErrorCount:     1,
		InputTokens:    10,
		OutputTokens:   20,
		TotalTokens:    30,
		UpstreamCost:   "0.01",
		InternalCost:   "0.02",
		Currency:       "CNY",
		AvgLatencyMs:   123,
		EstimatedCount: 1,
	}}}
	dir := t.TempDir()
	taskID := uuid.New()
	store.claimed = taskForTest(taskID, `{"type":"usage_summary","preset":"custom","start_at":"2026-05-21T00:00:00Z","end_at":"2026-05-22T00:00:00Z","max_rows":100}`)
	exp := New(store, query, Config{Directory: dir, Now: fixedNow})

	processed, err := exp.RunOnce(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, processed)
	assert.True(t, store.repaired)
	require.NotNil(t, store.completed)
	assert.Equal(t, int32(1), *store.completed.RecordCount)
	require.NotNil(t, store.completed.FilePath)
	assert.NotZero(t, store.heartbeats.Load())

	body, err := os.ReadFile(*store.completed.FilePath)
	require.NoError(t, err)
	assert.Contains(t, string(body), "test...0001")
	assert.NotContains(t, string(body), "test-key-prefix-0001")
	assert.Empty(t, findFiles(t, dir, "*.tmp"))
}

func TestExporterWritesUsageEventsCSV(t *testing.T) {
	store := newFakeStore()
	query := &fakeUsageQuery{eventRows: []UsageEventRow{{
		CreatedAt:    time.Date(2026, 5, 21, 10, 0, 0, 0, time.UTC),
		RequestID:    "req-usage-event",
		UserID:       uuid.New(),
		UserName:     "alice",
		KeyID:        uuid.New(),
		KeyName:      "prod",
		KeyPrefix:    "test-key-prefix-0001",
		Provider:     "deepseek",
		Model:        "deepseek-chat",
		Status:       "success",
		InputTokens:  3,
		OutputTokens: 5,
		TotalTokens:  8,
		UpstreamCost: "0.01",
		InternalCost: "0.02",
		Currency:     "CNY",
		LatencyMs:    120,
		UsageSource:  "upstream",
	}}}
	dir := t.TempDir()
	store.claimed = taskForTest(uuid.New(), `{"type":"usage_events","preset":"custom","start_at":"2026-05-21T00:00:00Z","end_at":"2026-05-22T00:00:00Z","status":"success","usage_source":"upstream","max_rows":100}`)
	exp := New(store, query, Config{Directory: dir, Now: fixedNow})

	processed, err := exp.RunOnce(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, processed)
	require.NotNil(t, store.completed)
	assert.Equal(t, int32(1), *store.completed.RecordCount)
	assert.Equal(t, "success", query.filters.Status)
	assert.Equal(t, "upstream", query.filters.UsageSource)

	body, err := os.ReadFile(*store.completed.FilePath)
	require.NoError(t, err)
	assert.Contains(t, string(body), "created_at,request_id,user_id")
	assert.Contains(t, string(body), "test...0001")
	assert.NotContains(t, string(body), "test-key-prefix-0001")
	assert.NotContains(t, strings.ToLower(string(body)), "prompt")
	assert.NotContains(t, strings.ToLower(string(body)), "response")
}

func TestExporterWritesBudgetReportCSV(t *testing.T) {
	store := newFakeStore()
	query := &fakeUsageQuery{budgetRows: []BudgetReportRow{{
		PolicyID:       uuid.New(),
		Name:           "key budget",
		TargetType:     "key",
		TargetID:       uuid.NewString(),
		TargetName:     "prod",
		Period:         "daily",
		LimitTokens:    "1000",
		LimitCurrency:  "1.00",
		ActualTokens:   12,
		ActualCost:     "0.02",
		Currency:       "CNY",
		ActionOnExceed: "block",
		IsActive:       true,
		Status:         "active",
	}}}
	dir := t.TempDir()
	store.claimed = taskForTest(uuid.New(), `{"type":"budget_report","preset":"custom","start_at":"2026-05-21T00:00:00Z","end_at":"2026-05-22T00:00:00Z","max_rows":100}`)
	exp := New(store, query, Config{Directory: dir, Now: fixedNow})

	processed, err := exp.RunOnce(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, processed)
	require.NotNil(t, store.completed)
	assert.Equal(t, int32(1), *store.completed.RecordCount)

	body, err := os.ReadFile(*store.completed.FilePath)
	require.NoError(t, err)
	assert.Contains(t, string(body), "policy_id,name,target_type")
	assert.Contains(t, string(body), "key budget")
	assert.NotContains(t, strings.ToLower(string(body)), "redis")
}

func TestExporterMarksTaskFailedWithShortError(t *testing.T) {
	store := newFakeStore()
	store.claimed = taskForTest(uuid.New(), `{"type":"usage_summary","preset":"7d","max_rows":100}`)
	query := &fakeUsageQuery{err: errors.New("database exploded with sensitive test-key-prefix-0001 and payload text that must not be stored")}
	exp := New(store, query, Config{Directory: t.TempDir(), Now: fixedNow})

	processed, err := exp.RunOnce(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, processed)
	require.NotNil(t, store.failed)
	require.NotNil(t, store.failed.ErrorMessage)
	assert.LessOrEqual(t, len(*store.failed.ErrorMessage), 80)
	assert.NotContains(t, *store.failed.ErrorMessage, "test-key-prefix-0001")
	assert.NotContains(t, strings.ToLower(*store.failed.ErrorMessage), "prompt")
}

func TestExporterRepairsTimedOutTasksBeforeClaiming(t *testing.T) {
	store := newFakeStore()
	store.claimErr = pgx.ErrNoRows
	exp := New(store, &fakeUsageQuery{}, Config{Directory: t.TempDir(), Now: fixedNow, TaskTimeout: 30 * time.Minute})

	processed, err := exp.RunOnce(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, processed)
	assert.True(t, store.repaired)
	require.True(t, store.repairBefore.Valid)
	assert.Equal(t, fixedNow().Add(-30*time.Minute), store.repairBefore.Time)
}

func TestExporterStreamsRowsIncrementally(t *testing.T) {
	store := newFakeStore()
	store.claimed = taskForTest(uuid.New(), `{"type":"usage_summary","preset":"7d","max_rows":100}`)
	query := &fakeUsageQuery{
		rows: []UsageRow{
			{Date: time.Date(2026, 5, 20, 0, 0, 0, 0, time.UTC), UserID: uuid.New(), UserName: "alice", KeyID: uuid.New(), KeyName: "prod", KeyPrefix: "test-key-prefix-0001", Provider: "deepseek", Model: "deepseek-chat", Currency: "CNY"},
			{Date: time.Date(2026, 5, 21, 0, 0, 0, 0, time.UTC), UserID: uuid.New(), UserName: "bob", KeyID: uuid.New(), KeyName: "dev", KeyPrefix: "test-key-prefix-0002", Provider: "deepseek", Model: "deepseek-reasoner", Currency: "CNY"},
		},
		checkAfterFirstRow: func() {
			assert.NotZero(t, store.heartbeats.Load())
		},
	}
	exp := New(store, query, Config{Directory: t.TempDir(), Now: fixedNow})

	processed, err := exp.RunOnce(context.Background())

	require.NoError(t, err)
	assert.Equal(t, 1, processed)
	assert.True(t, query.checkedAfterFirstRow)
	require.NotNil(t, store.completed)
	assert.Equal(t, int32(2), *store.completed.RecordCount)
}

func TestExporterHeartbeatsWhileWaitingForFirstRow(t *testing.T) {
	store := newFakeStore()
	store.claimed = taskForTest(uuid.New(), `{"type":"usage_summary","preset":"7d","max_rows":100}`)
	releaseQuery := make(chan struct{})
	queryStarted := make(chan struct{})
	query := &fakeUsageQuery{
		beforeRows: func() {
			close(queryStarted)
			<-releaseQuery
		},
	}
	exp := New(store, query, Config{
		Directory:         t.TempDir(),
		Now:               fixedNow,
		HeartbeatInterval: time.Millisecond,
	})
	done := make(chan error, 1)
	go func() {
		_, err := exp.RunOnce(context.Background())
		done <- err
	}()

	<-queryStarted
	require.Eventually(t, func() bool {
		return store.heartbeatCount() >= 2
	}, time.Second, 10*time.Millisecond)
	close(releaseQuery)
	require.NoError(t, <-done)
}

func TestExporterRejectsCustomRangeOverMaxRangeDays(t *testing.T) {
	store := newFakeStore()
	store.claimed = taskForTest(uuid.New(), `{"type":"usage_summary","preset":"custom","start_at":"2025-01-01T00:00:00Z","end_at":"2026-05-21T00:00:00Z","max_rows":100}`)
	exp := New(store, &fakeUsageQuery{}, Config{Directory: t.TempDir(), Now: fixedNow, MaxRangeDays: 366})

	processed, err := exp.RunOnce(context.Background())

	require.NoError(t, err)
	assert.Equal(t, 1, processed)
	require.NotNil(t, store.failed)
	require.NotNil(t, store.failed.ErrorMessage)
	assert.Equal(t, "export range exceeds max range days", *store.failed.ErrorMessage)
}

type fakeStore struct {
	claimed      db.ExportTask
	claimErr     error
	completed    *db.CompleteExportTaskParams
	failed       *db.FailExportTaskParams
	repaired     bool
	repairBefore pgtype.Timestamptz
	heartbeats   atomic.Int32
}

func newFakeStore() *fakeStore {
	return &fakeStore{}
}

func (f *fakeStore) FailTimedOutExportTasks(_ context.Context, heartbeatAt pgtype.Timestamptz) error {
	f.repaired = true
	f.repairBefore = heartbeatAt
	return nil
}

func (f *fakeStore) ClaimNextExportTask(context.Context) (db.ExportTask, error) {
	if f.claimErr != nil {
		return db.ExportTask{}, f.claimErr
	}
	return f.claimed, nil
}

func (f *fakeStore) CompleteExportTask(_ context.Context, arg db.CompleteExportTaskParams) (db.ExportTask, error) {
	f.completed = &arg
	return db.ExportTask{ID: arg.ID, Status: "success"}, nil
}

func (f *fakeStore) FailExportTask(_ context.Context, arg db.FailExportTaskParams) (db.ExportTask, error) {
	f.failed = &arg
	return db.ExportTask{ID: arg.ID, Status: "failed"}, nil
}

func (f *fakeStore) HeartbeatExportTask(context.Context, pgtype.UUID) error {
	f.heartbeats.Add(1)
	return nil
}

func (f *fakeStore) heartbeatCount() int {
	return int(f.heartbeats.Load())
}

func (f *fakeStore) GetSystemSetting(context.Context, string) (db.SystemSetting, error) {
	return db.SystemSetting{}, pgx.ErrNoRows
}

type fakeUsageQuery struct {
	rows                 []UsageRow
	eventRows            []UsageEventRow
	budgetRows           []BudgetReportRow
	err                  error
	filters              UsageFilters
	beforeRows           func()
	checkAfterFirstRow   func()
	checkedAfterFirstRow bool
}

func (f *fakeUsageQuery) ExportUsage(_ context.Context, filters UsageFilters, write func(UsageRow) error) error {
	f.filters = filters
	if f.err != nil {
		return f.err
	}
	if f.beforeRows != nil {
		f.beforeRows()
	}
	for i, row := range f.rows {
		if err := write(row); err != nil {
			return err
		}
		if i == 0 && f.checkAfterFirstRow != nil {
			f.checkAfterFirstRow()
			f.checkedAfterFirstRow = true
		}
	}
	return nil
}

func (f *fakeUsageQuery) ExportUsageEvents(_ context.Context, filters UsageFilters, write func(UsageEventRow) error) error {
	f.filters = filters
	if f.err != nil {
		return f.err
	}
	for _, row := range f.eventRows {
		if err := write(row); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeUsageQuery) ExportBudgetReport(_ context.Context, filters UsageFilters, write func(BudgetReportRow) error) error {
	f.filters = filters
	if f.err != nil {
		return f.err
	}
	for _, row := range f.budgetRows {
		if err := write(row); err != nil {
			return err
		}
	}
	return nil
}

func taskForTest(id uuid.UUID, params string) db.ExportTask {
	return db.ExportTask{
		ID:     repo.ToPgUUID(id),
		Status: "running",
		Params: []byte(params),
	}
}

func fixedNow() time.Time {
	return time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC)
}

func findFiles(t *testing.T, dir, pattern string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, pattern))
	require.NoError(t, err)
	return files
}
