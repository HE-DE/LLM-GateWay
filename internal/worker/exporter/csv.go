package exporter

import (
	"encoding/csv"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
)

var csvHeader = []string{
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
	return w.w.Write(csvHeader)
}

func (w *CSVWriter) WriteRow(row UsageRow) error {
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
