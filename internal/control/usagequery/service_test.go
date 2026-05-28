package usagequery

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

type fakeUsageQueries struct {
	summaryParams db.UsageSummaryParams
	eventsParams  db.ListUsageEventsFilteredParams
	trendParams   db.UsageTrendParams
}

func (f *fakeUsageQueries) UsageSummary(ctx context.Context, arg db.UsageSummaryParams) (db.UsageSummaryRow, error) {
	f.summaryParams = arg
	return db.UsageSummaryRow{RequestCount: 3, TotalTokens: 42}, nil
}

func (f *fakeUsageQueries) ListUsageEventsFiltered(ctx context.Context, arg db.ListUsageEventsFilteredParams) ([]db.ListUsageEventsFilteredRow, error) {
	f.eventsParams = arg
	return []db.ListUsageEventsFilteredRow{{
		ID:            repo.ToPgUUID(uuid.New()),
		RequestID:     "req_123",
		UserID:        repo.ToPgUUID(uuid.New()),
		KeyID:         repo.ToPgUUID(uuid.New()),
		ProviderID:    repo.ToPgUUID(uuid.New()),
		ModelID:       repo.ToPgUUID(uuid.New()),
		RequestStatus: "success",
		TotalTokens:   42,
		Currency:      "CNY",
		CreatedAt:     pgtype.Timestamptz{Time: time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC), Valid: true},
	}}, nil
}

func (f *fakeUsageQueries) UsageDaily(ctx context.Context, arg db.UsageDailyParams) ([]db.UsageDailyRow, error) {
	return nil, nil
}

func (f *fakeUsageQueries) UsageBreakdown(ctx context.Context, arg db.UsageBreakdownParams) ([]db.UsageBreakdownRow, error) {
	return nil, nil
}

func (f *fakeUsageQueries) UsageTrend(ctx context.Context, arg db.UsageTrendParams) ([]db.UsageTrendRow, error) {
	f.trendParams = arg
	return []db.UsageTrendRow{{
		BucketAt:     pgtype.Timestamptz{Time: time.Date(2026, 5, 21, 15, 0, 0, 0, time.UTC), Valid: true},
		GroupID:      "model-1",
		GroupName:    "deepseek-chat",
		InputTokens:  10,
		OutputTokens: 20,
		TotalTokens:  30,
	}}, nil
}

func TestSummaryParsesPresetRanges(t *testing.T) {
	now := time.Date(2026, 5, 21, 15, 30, 0, 0, time.UTC)
	q := &fakeUsageQueries{}
	svc := New(q, func() time.Time { return now })

	_, err := svc.Summary(context.Background(), Filters{Preset: "today"})
	require.NoError(t, err)

	assert.Equal(t, time.Date(2026, 5, 21, 0, 0, 0, 0, time.UTC), q.summaryParams.CreatedAt.Time)
	assert.Equal(t, time.Date(2026, 5, 22, 0, 0, 0, 0, time.UTC), q.summaryParams.CreatedAt_2.Time)
}

func TestCustomRangeValidation(t *testing.T) {
	svc := New(&fakeUsageQueries{}, func() time.Time { return time.Date(2026, 5, 21, 0, 0, 0, 0, time.UTC) })

	_, err := svc.Summary(context.Background(), Filters{Preset: "custom", StartAt: time.Now()})
	require.ErrorIs(t, err, ErrInvalidFilters)

	_, err = svc.Summary(context.Background(), Filters{
		Preset:  "custom",
		StartAt: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		EndAt:   time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC),
	})
	require.ErrorIs(t, err, ErrInvalidFilters)
}

func TestInvalidGroupByRejected(t *testing.T) {
	svc := New(&fakeUsageQueries{}, func() time.Time { return time.Date(2026, 5, 21, 0, 0, 0, 0, time.UTC) })

	_, err := svc.Breakdown(context.Background(), Filters{Preset: "7d", GroupBy: "prompt"})

	require.ErrorIs(t, err, ErrInvalidFilters)
}

func TestEventsLimitMaxEnforced(t *testing.T) {
	q := &fakeUsageQueries{}
	svc := New(q, func() time.Time { return time.Date(2026, 5, 21, 0, 0, 0, 0, time.UTC) })

	_, err := svc.Events(context.Background(), Filters{Preset: "7d", Limit: 999})
	require.NoError(t, err)

	assert.Equal(t, int32(500), q.eventsParams.Limit)
}

func TestUsageFiltersIncludeStatusAndUsageSource(t *testing.T) {
	q := &fakeUsageQueries{}
	svc := New(q, func() time.Time { return time.Date(2026, 5, 21, 0, 0, 0, 0, time.UTC) })

	_, err := svc.Events(context.Background(), Filters{Preset: "7d", Status: "success", UsageSource: "estimated"})
	require.NoError(t, err)

	assert.Equal(t, "success", q.eventsParams.Column7)
	assert.Equal(t, "estimated", q.eventsParams.Column8)
}

func TestEventsResponseExcludesPromptAndFullKey(t *testing.T) {
	svc := New(&fakeUsageQueries{}, func() time.Time { return time.Date(2026, 5, 21, 0, 0, 0, 0, time.UTC) })

	events, err := svc.Events(context.Background(), Filters{Preset: "7d"})
	require.NoError(t, err)
	body, err := json.Marshal(events)
	require.NoError(t, err)

	assert.NotContains(t, string(body), "prompt")
	assert.NotContains(t, string(body), "key_hash")
	assert.NotContains(t, string(body), "sk-full")
}

func TestTrendUsesMinuteBucketForLast24Hours(t *testing.T) {
	now := time.Date(2026, 5, 21, 15, 30, 0, 0, time.UTC)
	q := &fakeUsageQueries{}
	svc := New(q, func() time.Time { return now })

	trend, err := svc.Trend(context.Background(), TrendFilters{Range: "24h", GroupBy: "model"})

	require.NoError(t, err)
	require.Len(t, trend.Points, 1)
	assert.Equal(t, "minute", q.trendParams.Bucket)
	assert.Equal(t, "model", q.trendParams.GroupBy)
	assert.Equal(t, now.Add(-24*time.Hour), q.trendParams.StartAt.Time)
	assert.Equal(t, now, q.trendParams.EndAt.Time)
	assert.Equal(t, "2026-05-21T15:00:00Z", trend.Points[0].Bucket)
	assert.Equal(t, int64(30), trend.Points[0].TotalTokens)
}

func TestTrendRejectsInvalidRangeAndGroup(t *testing.T) {
	svc := New(&fakeUsageQueries{}, func() time.Time { return time.Date(2026, 5, 21, 0, 0, 0, 0, time.UTC) })

	_, err := svc.Trend(context.Background(), TrendFilters{Range: "year", GroupBy: "model"})
	require.ErrorIs(t, err, ErrInvalidFilters)

	_, err = svc.Trend(context.Background(), TrendFilters{Range: "7d", GroupBy: "provider"})
	require.ErrorIs(t, err, ErrInvalidFilters)
}
