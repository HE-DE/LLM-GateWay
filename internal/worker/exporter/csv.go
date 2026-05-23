package exporter

import (
	"encoding/csv"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
)

var usageSummaryCSVHeader = []string{
	"date",
	"user_id",
	"user_name",
	"key_id",
	"key_name",
	"masked_key",
	"provider",
	"model",
	"request_count",
	"success_count",
	"error_count",
	"input_tokens",
	"output_tokens",
	"total_tokens",
	"upstream_cost",
	"internal_cost",
	"currency",
	"avg_latency_ms",
	"estimated_count",
}

var usageEventsCSVHeader = []string{
	"created_at",
	"request_id",
	"user_id",
	"user_name",
	"key_id",
	"key_name",
	"masked_key",
	"provider",
	"model",
	"status",
	"error_type",
	"input_tokens",
	"output_tokens",
	"total_tokens",
	"upstream_cost",
	"internal_cost",
	"currency",
	"latency_ms",
	"usage_source",
	"is_estimated",
	"is_streaming",
}

var budgetReportCSVHeader = []string{
	"policy_id",
	"name",
	"target_type",
	"target_id",
	"target_name",
	"period",
	"limit_tokens",
	"limit_currency",
	"actual_tokens",
	"actual_cost",
	"currency",
	"action_on_exceed",
	"is_active",
	"status",
}

type UsageRow struct {
	Date           time.Time
	UserID         uuid.UUID
	UserName       string
	KeyID          uuid.UUID
	KeyName        string
	KeyPrefix      string
	Provider       string
	Model          string
	RequestCount   int64
	SuccessCount   int64
	ErrorCount     int64
	InputTokens    int64
	OutputTokens   int64
	TotalTokens    int64
	UpstreamCost   string
	InternalCost   string
	Currency       string
	AvgLatencyMs   int64
	EstimatedCount int64
}

type CSVWriter struct {
	w *csv.Writer
}

func NewCSVWriter(out io.Writer) *CSVWriter {
	return &CSVWriter{w: csv.NewWriter(out)}
}

func (w *CSVWriter) WriteHeader() error {
	return w.WriteUsageSummaryHeader()
}

func (w *CSVWriter) WriteUsageSummaryHeader() error {
	return w.w.Write(usageSummaryCSVHeader)
}

func (w *CSVWriter) WriteUsageEventsHeader() error {
	return w.w.Write(usageEventsCSVHeader)
}

func (w *CSVWriter) WriteBudgetReportHeader() error {
	return w.w.Write(budgetReportCSVHeader)
}

func (w *CSVWriter) WriteRow(row UsageRow) error {
	return w.WriteUsageSummaryRow(row)
}

func (w *CSVWriter) WriteUsageSummaryRow(row UsageRow) error {
	return w.w.Write([]string{
		row.Date.Format("2006-01-02"),
		row.UserID.String(),
		csvSafe(row.UserName),
		row.KeyID.String(),
		csvSafe(row.KeyName),
		maskKey(row.KeyPrefix),
		csvSafe(row.Provider),
		csvSafe(row.Model),
		fmt.Sprint(row.RequestCount),
		fmt.Sprint(row.SuccessCount),
		fmt.Sprint(row.ErrorCount),
		fmt.Sprint(row.InputTokens),
		fmt.Sprint(row.OutputTokens),
		fmt.Sprint(row.TotalTokens),
		row.UpstreamCost,
		row.InternalCost,
		csvSafe(row.Currency),
		fmt.Sprint(row.AvgLatencyMs),
		fmt.Sprint(row.EstimatedCount),
	})
}

type UsageEventRow struct {
	CreatedAt    time.Time
	RequestID    string
	UserID       uuid.UUID
	UserName     string
	KeyID        uuid.UUID
	KeyName      string
	KeyPrefix    string
	Provider     string
	Model        string
	Status       string
	ErrorType    string
	InputTokens  int64
	OutputTokens int64
	TotalTokens  int64
	UpstreamCost string
	InternalCost string
	Currency     string
	LatencyMs    int64
	UsageSource  string
	IsEstimated  bool
	IsStreaming  bool
}

func (w *CSVWriter) WriteUsageEventRow(row UsageEventRow) error {
	return w.w.Write([]string{
		row.CreatedAt.UTC().Format(time.RFC3339),
		csvSafe(row.RequestID),
		row.UserID.String(),
		csvSafe(row.UserName),
		row.KeyID.String(),
		csvSafe(row.KeyName),
		maskKey(row.KeyPrefix),
		csvSafe(row.Provider),
		csvSafe(row.Model),
		csvSafe(row.Status),
		csvSafe(row.ErrorType),
		fmt.Sprint(row.InputTokens),
		fmt.Sprint(row.OutputTokens),
		fmt.Sprint(row.TotalTokens),
		row.UpstreamCost,
		row.InternalCost,
		csvSafe(row.Currency),
		fmt.Sprint(row.LatencyMs),
		csvSafe(row.UsageSource),
		fmt.Sprint(row.IsEstimated),
		fmt.Sprint(row.IsStreaming),
	})
}

type BudgetReportRow struct {
	PolicyID       uuid.UUID
	Name           string
	TargetType     string
	TargetID       string
	TargetName     string
	Period         string
	LimitTokens    string
	LimitCurrency  string
	ActualTokens   int64
	ActualCost     string
	Currency       string
	ActionOnExceed string
	IsActive       bool
	Status         string
}

func (w *CSVWriter) WriteBudgetReportRow(row BudgetReportRow) error {
	return w.w.Write([]string{
		row.PolicyID.String(),
		csvSafe(row.Name),
		csvSafe(row.TargetType),
		csvSafe(row.TargetID),
		csvSafe(row.TargetName),
		csvSafe(row.Period),
		row.LimitTokens,
		row.LimitCurrency,
		fmt.Sprint(row.ActualTokens),
		row.ActualCost,
		csvSafe(row.Currency),
		csvSafe(row.ActionOnExceed),
		fmt.Sprint(row.IsActive),
		csvSafe(row.Status),
	})
}

func (w *CSVWriter) Close() error {
	w.w.Flush()
	return w.w.Error()
}

func maskKey(prefix string) string {
	if len(prefix) <= 8 {
		return prefix
	}
	return prefix[:4] + "..." + prefix[len(prefix)-4:]
}

func csvSafe(value string) string {
	if value == "" {
		return value
	}
	switch value[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + value
	default:
		return value
	}
}
