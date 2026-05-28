package usagequery

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

const (
	defaultLimit = int32(50)
	maxLimit     = int32(500)
)

var ErrInvalidFilters = errors.New("invalid usage filters")

type Filters struct {
	Preset      string
	StartAt     time.Time
	EndAt       time.Time
	UserID      *uuid.UUID
	KeyID       *uuid.UUID
	ProviderID  *uuid.UUID
	ModelID     *uuid.UUID
	Status      string
	UsageSource string
	GroupBy     string
	Limit       int32
	Offset      int32
}

type Store interface {
	UsageSummary(context.Context, db.UsageSummaryParams) (db.UsageSummaryRow, error)
	UsageDaily(context.Context, db.UsageDailyParams) ([]db.UsageDailyRow, error)
	UsageBreakdown(context.Context, db.UsageBreakdownParams) ([]db.UsageBreakdownRow, error)
	ListUsageEventsFiltered(context.Context, db.ListUsageEventsFilteredParams) ([]db.ListUsageEventsFilteredRow, error)
	UsageTrend(context.Context, db.UsageTrendParams) ([]db.UsageTrendRow, error)
}

type Service struct {
	q   Store
	now func() time.Time
}

type Totals struct {
	RequestCount   int64  `json:"request_count"`
	SuccessCount   int64  `json:"success_count"`
	ErrorCount     int64  `json:"error_count"`
	InputTokens    int64  `json:"input_tokens"`
	OutputTokens   int64  `json:"output_tokens"`
	TotalTokens    int64  `json:"total_tokens"`
	UpstreamCost   string `json:"upstream_cost"`
	InternalCost   string `json:"internal_cost"`
	EstimatedCount int64  `json:"estimated_count"`
}

type DailyPoint struct {
	Date string `json:"date"`
	Totals
}

type BreakdownItem struct {
	GroupID   string `json:"group_id"`
	GroupName string `json:"group_name"`
	Totals
}

type Event struct {
	ID                   string    `json:"id"`
	RequestID            string    `json:"request_id"`
	UserID               string    `json:"user_id"`
	KeyID                string    `json:"key_id"`
	ProviderID           string    `json:"provider_id"`
	ModelID              string    `json:"model_id"`
	RequestStatus        string    `json:"request_status"`
	ErrorType            *string   `json:"error_type,omitempty"`
	InputTokens          int32     `json:"input_tokens"`
	OutputTokens         int32     `json:"output_tokens"`
	TotalTokens          int32     `json:"total_tokens"`
	CacheHitInputTokens  int32     `json:"cache_hit_input_tokens"`
	CacheMissInputTokens int32     `json:"cache_miss_input_tokens"`
	UpstreamCost         string    `json:"upstream_cost"`
	InternalCost         string    `json:"internal_cost"`
	Currency             string    `json:"currency"`
	LatencyMs            int32     `json:"latency_ms"`
	FirstTokenLatencyMs  *int32    `json:"first_token_latency_ms,omitempty"`
	UsageSource          string    `json:"usage_source"`
	IsEstimated          bool      `json:"is_estimated"`
	ReconciliationStatus string    `json:"reconciliation_status"`
	IsStreaming          bool      `json:"is_streaming"`
	StreamInterrupted    bool      `json:"stream_interrupted"`
	CreatedAt            time.Time `json:"created_at"`
}

type TrendFilters struct {
	Range   string
	GroupBy string
	UserID  *uuid.UUID
	KeyID   *uuid.UUID
	ModelID *uuid.UUID
}

type TrendResponse struct {
	Range   string       `json:"range"`
	Bucket  string       `json:"bucket"`
	GroupBy string       `json:"group_by"`
	StartAt time.Time    `json:"start_at"`
	EndAt   time.Time    `json:"end_at"`
	Points  []TrendPoint `json:"points"`
}

type TrendPoint struct {
	Bucket       string `json:"bucket"`
	GroupID      string `json:"group_id"`
	GroupName    string `json:"group_name"`
	InputTokens  int64  `json:"input_tokens"`
	OutputTokens int64  `json:"output_tokens"`
	TotalTokens  int64  `json:"total_tokens"`
}

func New(q Store, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{q: q, now: now}
}

func (s *Service) Summary(ctx context.Context, filters Filters) (Totals, error) {
	params, err := s.summaryParams(filters)
	if err != nil {
		return Totals{}, err
	}
	row, err := s.q.UsageSummary(ctx, params)
	if err != nil {
		return Totals{}, err
	}
	return totals(row.RequestCount, row.SuccessCount, row.ErrorCount, row.InputTokens, row.OutputTokens, row.TotalTokens, row.UpstreamCost, row.InternalCost, row.EstimatedCount), nil
}

func (s *Service) Daily(ctx context.Context, filters Filters) ([]DailyPoint, error) {
	params, err := s.dailyParams(filters)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.UsageDaily(ctx, params)
	if err != nil {
		return nil, err
	}
	out := make([]DailyPoint, 0, len(rows))
	for _, row := range rows {
		out = append(out, DailyPoint{
			Date:   row.Date.Time.Format("2006-01-02"),
			Totals: totals(row.RequestCount, row.SuccessCount, row.ErrorCount, row.InputTokens, row.OutputTokens, row.TotalTokens, row.UpstreamCost, row.InternalCost, row.EstimatedCount),
		})
	}
	return out, nil
}

func (s *Service) Breakdown(ctx context.Context, filters Filters) ([]BreakdownItem, error) {
	if filters.GroupBy == "" {
		filters.GroupBy = "model"
	}
	if !validGroupBy(filters.GroupBy) {
		return nil, fmt.Errorf("%w: invalid group_by", ErrInvalidFilters)
	}
	start, end, err := s.rangeFor(filters)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.UsageBreakdown(ctx, db.UsageBreakdownParams{
		GroupBy:     filters.GroupBy,
		StartAt:     pgTime(start),
		EndAt:       pgTime(end),
		UserID:      pgUUID(filters.UserID),
		KeyID:       pgUUID(filters.KeyID),
		ProviderID:  pgUUID(filters.ProviderID),
		ModelID:     pgUUID(filters.ModelID),
		Status:      optionalString(filters.Status),
		UsageSource: optionalString(filters.UsageSource),
		LimitRows:   normalizedLimit(filters.Limit),
		OffsetRows:  normalizedOffset(filters.Offset),
	})
	if err != nil {
		return nil, err
	}
	out := make([]BreakdownItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, BreakdownItem{
			GroupID:   fmt.Sprint(row.GroupID),
			GroupName: fmt.Sprint(row.GroupName),
			Totals:    totals(row.RequestCount, row.SuccessCount, row.ErrorCount, row.InputTokens, row.OutputTokens, row.TotalTokens, row.UpstreamCost, row.InternalCost, row.EstimatedCount),
		})
	}
	return out, nil
}

func (s *Service) Events(ctx context.Context, filters Filters) ([]Event, error) {
	params, err := s.eventsParams(filters)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListUsageEventsFiltered(ctx, params)
	if err != nil {
		return nil, err
	}
	out := make([]Event, 0, len(rows))
	for _, row := range rows {
		out = append(out, Event{
			ID:                   repo.ToUUID(row.ID).String(),
			RequestID:            row.RequestID,
			UserID:               repo.ToUUID(row.UserID).String(),
			KeyID:                repo.ToUUID(row.KeyID).String(),
			ProviderID:           repo.ToUUID(row.ProviderID).String(),
			ModelID:              repo.ToUUID(row.ModelID).String(),
			RequestStatus:        row.RequestStatus,
			ErrorType:            row.ErrorType,
			InputTokens:          row.InputTokens,
			OutputTokens:         row.OutputTokens,
			TotalTokens:          row.TotalTokens,
			CacheHitInputTokens:  row.CacheHitInputTokens,
			CacheMissInputTokens: row.CacheMissInputTokens,
			UpstreamCost:         numericString(row.UpstreamCost),
			InternalCost:         numericString(row.InternalCost),
			Currency:             row.Currency,
			LatencyMs:            row.LatencyMs,
			FirstTokenLatencyMs:  row.FirstTokenLatencyMs,
			UsageSource:          row.UsageSource,
			IsEstimated:          row.IsEstimated,
			ReconciliationStatus: row.ReconciliationStatus,
			IsStreaming:          row.IsStreaming,
			StreamInterrupted:    row.StreamInterrupted,
			CreatedAt:            row.CreatedAt.Time,
		})
	}
	return out, nil
}

func (s *Service) Trend(ctx context.Context, filters TrendFilters) (TrendResponse, error) {
	if filters.GroupBy == "" {
		filters.GroupBy = "model"
	}
	if !validTrendGroupBy(filters.GroupBy) {
		return TrendResponse{}, fmt.Errorf("%w: invalid group_by", ErrInvalidFilters)
	}
	start, end, bucket, normalizedRange, err := s.trendRange(filters.Range)
	if err != nil {
		return TrendResponse{}, err
	}
	rows, err := s.q.UsageTrend(ctx, db.UsageTrendParams{
		Bucket:  bucket,
		GroupBy: filters.GroupBy,
		StartAt: pgTime(start),
		EndAt:   pgTime(end),
		UserID:  pgUUID(filters.UserID),
		KeyID:   pgUUID(filters.KeyID),
		ModelID: pgUUID(filters.ModelID),
	})
	if err != nil {
		return TrendResponse{}, err
	}
	points := make([]TrendPoint, 0, len(rows))
	for _, row := range rows {
		points = append(points, TrendPoint{
			Bucket:       row.BucketAt.Time.UTC().Format(time.RFC3339),
			GroupID:      fmt.Sprint(row.GroupID),
			GroupName:    fmt.Sprint(row.GroupName),
			InputTokens:  row.InputTokens,
			OutputTokens: row.OutputTokens,
			TotalTokens:  row.TotalTokens,
		})
	}
	return TrendResponse{
		Range:   normalizedRange,
		Bucket:  bucket,
		GroupBy: filters.GroupBy,
		StartAt: start,
		EndAt:   end,
		Points:  points,
	}, nil
}

func (s *Service) summaryParams(filters Filters) (db.UsageSummaryParams, error) {
	start, end, err := s.rangeFor(filters)
	if err != nil {
		return db.UsageSummaryParams{}, err
	}
	return db.UsageSummaryParams{
		CreatedAt:   pgTime(start),
		CreatedAt_2: pgTime(end),
		Column3:     pgUUID(filters.UserID),
		Column4:     pgUUID(filters.KeyID),
		Column5:     pgUUID(filters.ProviderID),
		Column6:     pgUUID(filters.ModelID),
		Column7:     filters.Status,
		Column8:     filters.UsageSource,
	}, nil
}

func (s *Service) dailyParams(filters Filters) (db.UsageDailyParams, error) {
	start, end, err := s.rangeFor(filters)
	if err != nil {
		return db.UsageDailyParams{}, err
	}
	return db.UsageDailyParams{
		CreatedAt:   pgTime(start),
		CreatedAt_2: pgTime(end),
		Column3:     pgUUID(filters.UserID),
		Column4:     pgUUID(filters.KeyID),
		Column5:     pgUUID(filters.ProviderID),
		Column6:     pgUUID(filters.ModelID),
		Column7:     filters.Status,
		Column8:     filters.UsageSource,
	}, nil
}

func (s *Service) eventsParams(filters Filters) (db.ListUsageEventsFilteredParams, error) {
	start, end, err := s.rangeFor(filters)
	if err != nil {
		return db.ListUsageEventsFilteredParams{}, err
	}
	return db.ListUsageEventsFilteredParams{
		CreatedAt:   pgTime(start),
		CreatedAt_2: pgTime(end),
		Column3:     pgUUID(filters.UserID),
		Column4:     pgUUID(filters.KeyID),
		Column5:     pgUUID(filters.ProviderID),
		Column6:     pgUUID(filters.ModelID),
		Column7:     filters.Status,
		Column8:     filters.UsageSource,
		Limit:       normalizedLimit(filters.Limit),
		Offset:      normalizedOffset(filters.Offset),
	}, nil
}

func (s *Service) rangeFor(filters Filters) (time.Time, time.Time, error) {
	preset := filters.Preset
	if preset == "" {
		preset = "7d"
	}
	now := s.now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	switch preset {
	case "today":
		return today, today.AddDate(0, 0, 1), nil
	case "7d":
		return today.AddDate(0, 0, -6), today.AddDate(0, 0, 1), nil
	case "15d":
		return today.AddDate(0, 0, -14), today.AddDate(0, 0, 1), nil
	case "month":
		return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC), today.AddDate(0, 0, 1), nil
	case "year":
		return time.Date(now.Year(), 1, 1, 0, 0, 0, 0, time.UTC), today.AddDate(0, 0, 1), nil
	case "custom":
		if filters.StartAt.IsZero() || filters.EndAt.IsZero() {
			return time.Time{}, time.Time{}, fmt.Errorf("%w: custom range requires start_at and end_at", ErrInvalidFilters)
		}
		start := filters.StartAt.UTC()
		end := filters.EndAt.UTC()
		if !start.Before(end) {
			return time.Time{}, time.Time{}, fmt.Errorf("%w: start_at must be before end_at", ErrInvalidFilters)
		}
		if end.Sub(start) > 366*24*time.Hour {
			return time.Time{}, time.Time{}, fmt.Errorf("%w: custom range exceeds 366 days", ErrInvalidFilters)
		}
		return start, end, nil
	default:
		return time.Time{}, time.Time{}, fmt.Errorf("%w: invalid preset", ErrInvalidFilters)
	}
}

func (s *Service) trendRange(rawRange string) (time.Time, time.Time, string, string, error) {
	if rawRange == "" {
		rawRange = "7d"
	}
	now := s.now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	switch rawRange {
	case "24h":
		return now.Add(-24 * time.Hour), now, "minute", rawRange, nil
	case "7d":
		return today.AddDate(0, 0, -6), today.AddDate(0, 0, 1), "day", rawRange, nil
	case "month":
		return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC), today.AddDate(0, 0, 1), "day", rawRange, nil
	default:
		return time.Time{}, time.Time{}, "", "", fmt.Errorf("%w: invalid range", ErrInvalidFilters)
	}
}

func totals(requests, successes, errors, input, output, totalTokens int64, upstream, internal pgtype.Numeric, estimated int64) Totals {
	return Totals{
		RequestCount:   requests,
		SuccessCount:   successes,
		ErrorCount:     errors,
		InputTokens:    input,
		OutputTokens:   output,
		TotalTokens:    totalTokens,
		UpstreamCost:   numericString(upstream),
		InternalCost:   numericString(internal),
		EstimatedCount: estimated,
	}
}

func numericString(n pgtype.Numeric) string {
	if !n.Valid {
		return "0"
	}
	b, err := n.MarshalJSON()
	if err != nil {
		return "0"
	}
	value, err := strconv.Unquote(string(b))
	if err == nil {
		return value
	}
	return string(b)
}

func normalizedLimit(limit int32) int32 {
	if limit <= 0 {
		return defaultLimit
	}
	if limit > maxLimit {
		return maxLimit
	}
	return limit
}

func normalizedOffset(offset int32) int32 {
	if offset < 0 {
		return 0
	}
	return offset
}

func validGroupBy(value string) bool {
	switch value {
	case "user", "key", "provider", "model", "status":
		return true
	default:
		return false
	}
}

func validTrendGroupBy(value string) bool {
	switch value {
	case "user", "key", "model":
		return true
	default:
		return false
	}
}

func ValidateStatus(value string) bool {
	switch value {
	case "", "success", "error", "interrupted", "timeout", "rejected":
		return true
	default:
		return false
	}
}

func ValidateUsageSource(value string) bool {
	switch value {
	case "", "upstream", "estimated", "manual":
		return true
	default:
		return false
	}
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func pgTime(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: true}
}

func pgUUID(id *uuid.UUID) pgtype.UUID {
	if id == nil {
		return pgtype.UUID{}
	}
	return repo.ToPgUUID(*id)
}
