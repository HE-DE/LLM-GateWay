package exporter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

const (
	defaultDirectory         = "data/exports"
	defaultMaxRows           = 100000
	defaultTaskTimeout       = 30 * time.Minute
	defaultHeartbeatInterval = 15 * time.Second
)

type Store interface {
	FailTimedOutExportTasks(context.Context, pgtype.Timestamptz) error
	ClaimNextExportTask(context.Context) (db.ExportTask, error)
	HeartbeatExportTask(context.Context, pgtype.UUID) error
	CompleteExportTask(context.Context, db.CompleteExportTaskParams) (db.ExportTask, error)
	FailExportTask(context.Context, db.FailExportTaskParams) (db.ExportTask, error)
	GetSystemSetting(context.Context, string) (db.SystemSetting, error)
}

type UsageQuery interface {
	ExportUsage(context.Context, UsageFilters, func(UsageRow) error) error
	ExportUsageEvents(context.Context, UsageFilters, func(UsageEventRow) error) error
	ExportBudgetReport(context.Context, UsageFilters, func(BudgetReportRow) error) error
}

type Config struct {
	Directory         string
	MaxRows           int
	MaxRangeDays      int
	TaskTimeout       time.Duration
	HeartbeatInterval time.Duration
	Now               func() time.Time
}

type Exporter struct {
	store Store
	query UsageQuery
	cfg   Config
}

type DBQuery struct {
	conn repo.DBTX
}

type UsageFilters struct {
	StartAt     time.Time
	EndAt       time.Time
	UserID      *uuid.UUID
	KeyID       *uuid.UUID
	ProviderID  *uuid.UUID
	ModelID     *uuid.UUID
	Status      string
	UsageSource string
	MaxRows     int
}

type taskParams struct {
	Type        string     `json:"type"`
	Preset      string     `json:"preset"`
	StartAt     *time.Time `json:"start_at"`
	EndAt       *time.Time `json:"end_at"`
	UserID      string     `json:"user_id"`
	KeyID       string     `json:"key_id"`
	ProviderID  string     `json:"provider_id"`
	ModelID     string     `json:"model_id"`
	Status      string     `json:"status"`
	UsageSource string     `json:"usage_source"`
	MaxRows     int        `json:"max_rows"`
}

func New(store Store, query UsageQuery, cfg Config) *Exporter {
	if cfg.Directory == "" {
		cfg.Directory = defaultDirectory
	}
	if cfg.MaxRows <= 0 {
		cfg.MaxRows = defaultMaxRows
	}
	if cfg.MaxRangeDays <= 0 {
		cfg.MaxRangeDays = 366
	}
	if cfg.TaskTimeout <= 0 {
		cfg.TaskTimeout = defaultTaskTimeout
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = defaultHeartbeatInterval
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Exporter{store: store, query: query, cfg: cfg}
}

func NewDBQuery(conn repo.DBTX) *DBQuery {
	return &DBQuery{conn: conn}
}

func (q *DBQuery) ExportUsage(ctx context.Context, filters UsageFilters, write func(UsageRow) error) error {
	rows, err := q.conn.Query(ctx, `
SELECT
    date_trunc('day', ue.created_at)::date AS date,
    ue.user_id,
    users.username,
    ue.key_id,
    virtual_keys.name,
    virtual_keys.key_prefix,
    providers.name,
    models.platform_name,
    count(*)::bigint AS request_count,
    count(*) FILTER (WHERE ue.request_status = 'success')::bigint AS success_count,
    count(*) FILTER (WHERE ue.request_status <> 'success')::bigint AS error_count,
    coalesce(sum(ue.input_tokens), 0)::bigint AS input_tokens,
    coalesce(sum(ue.output_tokens), 0)::bigint AS output_tokens,
    coalesce(sum(ue.total_tokens), 0)::bigint AS total_tokens,
    coalesce(sum(ue.upstream_cost), 0)::numeric AS upstream_cost,
    coalesce(sum(ue.internal_cost), 0)::numeric AS internal_cost,
    ue.currency,
    coalesce(avg(ue.latency_ms), 0)::bigint AS avg_latency_ms,
    count(*) FILTER (WHERE ue.is_estimated = true)::bigint AS estimated_count
FROM usage_events ue
JOIN users ON users.id = ue.user_id
JOIN virtual_keys ON virtual_keys.id = ue.key_id
JOIN providers ON providers.id = ue.provider_id
JOIN models ON models.id = ue.model_id
WHERE ue.created_at >= $1 AND ue.created_at < $2
  AND ($3::uuid IS NULL OR ue.user_id = $3)
  AND ($4::uuid IS NULL OR ue.key_id = $4)
  AND ($5::uuid IS NULL OR ue.provider_id = $5)
  AND ($6::uuid IS NULL OR ue.model_id = $6)
  AND (NULLIF($7::text, '') IS NULL OR ue.request_status = $7)
  AND (NULLIF($8::text, '') IS NULL OR ue.usage_source = $8)
GROUP BY 1, 2, 3, 4, 5, 6, 7, 8, 17
ORDER BY 1 ASC, 3 ASC, 5 ASC, 7 ASC, 8 ASC
LIMIT $9
`, pgTime(filters.StartAt), pgTime(filters.EndAt), pgUUID(filters.UserID), pgUUID(filters.KeyID), pgUUID(filters.ProviderID), pgUUID(filters.ModelID), filters.Status, filters.UsageSource, filters.MaxRows)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var row UsageRow
		var date pgtype.Date
		var userID, keyID pgtype.UUID
		var upstream, internal pgtype.Numeric
		if err := rows.Scan(
			&date,
			&userID,
			&row.UserName,
			&keyID,
			&row.KeyName,
			&row.KeyPrefix,
			&row.Provider,
			&row.Model,
			&row.RequestCount,
			&row.SuccessCount,
			&row.ErrorCount,
			&row.InputTokens,
			&row.OutputTokens,
			&row.TotalTokens,
			&upstream,
			&internal,
			&row.Currency,
			&row.AvgLatencyMs,
			&row.EstimatedCount,
		); err != nil {
			return err
		}
		row.Date = date.Time
		row.UserID = repo.ToUUID(userID)
		row.KeyID = repo.ToUUID(keyID)
		row.UpstreamCost = numericString(upstream)
		row.InternalCost = numericString(internal)
		if err := write(row); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return nil
}

func (q *DBQuery) ExportUsageEvents(ctx context.Context, filters UsageFilters, write func(UsageEventRow) error) error {
	rows, err := q.conn.Query(ctx, `
SELECT
    ue.created_at,
    ue.request_id,
    ue.user_id,
    users.username,
    ue.key_id,
    virtual_keys.name,
    virtual_keys.key_prefix,
    providers.name,
    models.platform_name,
    ue.request_status,
    coalesce(ue.error_type, ''),
    ue.input_tokens,
    ue.output_tokens,
    ue.total_tokens,
    ue.upstream_cost,
    ue.internal_cost,
    ue.currency,
    ue.latency_ms,
    ue.usage_source,
    ue.is_estimated,
    ue.is_streaming
FROM usage_events ue
JOIN users ON users.id = ue.user_id
JOIN virtual_keys ON virtual_keys.id = ue.key_id
JOIN providers ON providers.id = ue.provider_id
JOIN models ON models.id = ue.model_id
WHERE ue.created_at >= $1 AND ue.created_at < $2
  AND ($3::uuid IS NULL OR ue.user_id = $3)
  AND ($4::uuid IS NULL OR ue.key_id = $4)
  AND ($5::uuid IS NULL OR ue.provider_id = $5)
  AND ($6::uuid IS NULL OR ue.model_id = $6)
  AND (NULLIF($7::text, '') IS NULL OR ue.request_status = $7)
  AND (NULLIF($8::text, '') IS NULL OR ue.usage_source = $8)
ORDER BY ue.created_at ASC, ue.id ASC
LIMIT $9
`, pgTime(filters.StartAt), pgTime(filters.EndAt), pgUUID(filters.UserID), pgUUID(filters.KeyID), pgUUID(filters.ProviderID), pgUUID(filters.ModelID), filters.Status, filters.UsageSource, filters.MaxRows)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var row UsageEventRow
		var userID, keyID pgtype.UUID
		var upstream, internal pgtype.Numeric
		if err := rows.Scan(
			&row.CreatedAt,
			&row.RequestID,
			&userID,
			&row.UserName,
			&keyID,
			&row.KeyName,
			&row.KeyPrefix,
			&row.Provider,
			&row.Model,
			&row.Status,
			&row.ErrorType,
			&row.InputTokens,
			&row.OutputTokens,
			&row.TotalTokens,
			&upstream,
			&internal,
			&row.Currency,
			&row.LatencyMs,
			&row.UsageSource,
			&row.IsEstimated,
			&row.IsStreaming,
		); err != nil {
			return err
		}
		row.UserID = repo.ToUUID(userID)
		row.KeyID = repo.ToUUID(keyID)
		row.UpstreamCost = numericString(upstream)
		row.InternalCost = numericString(internal)
		if err := write(row); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (q *DBQuery) ExportBudgetReport(ctx context.Context, filters UsageFilters, write func(BudgetReportRow) error) error {
	rows, err := q.conn.Query(ctx, `
WITH usage_by_policy AS (
    SELECT
        bp.id AS policy_id,
        coalesce(sum(ue.total_tokens), 0)::bigint AS actual_tokens,
        coalesce(sum(ue.internal_cost), 0)::numeric AS actual_cost,
        coalesce(max(ue.currency), 'CNY') AS currency
    FROM budget_policies bp
    LEFT JOIN usage_events ue ON ue.created_at >= $1 AND ue.created_at < $2
      AND (
          bp.target_type = 'global'
          OR (bp.target_type = 'key' AND ue.key_id = bp.target_id)
          OR (bp.target_type = 'user' AND ue.user_id = bp.target_id)
          OR (bp.target_type = 'model' AND ue.model_id = bp.target_id)
      )
      AND ($3::uuid IS NULL OR ue.user_id = $3)
      AND ($4::uuid IS NULL OR ue.key_id = $4)
      AND ($5::uuid IS NULL OR ue.provider_id = $5)
      AND ($6::uuid IS NULL OR ue.model_id = $6)
      AND (NULLIF($7::text, '') IS NULL OR ue.request_status = $7)
      AND (NULLIF($8::text, '') IS NULL OR ue.usage_source = $8)
    GROUP BY bp.id
)
SELECT
    bp.id,
    bp.name,
    bp.target_type,
    coalesce(bp.target_id::text, ''),
    CASE
        WHEN bp.target_type = 'user' THEN coalesce(users.username, '')
        WHEN bp.target_type = 'key' THEN coalesce(virtual_keys.name, '')
        WHEN bp.target_type = 'model' THEN coalesce(models.platform_name, '')
        ELSE bp.target_type
    END AS target_name,
    bp.budget_type,
    coalesce(bp.limit_tokens::text, ''),
    coalesce(bp.limit_currency::text, ''),
    usage_by_policy.actual_tokens,
    usage_by_policy.actual_cost,
    usage_by_policy.currency,
    bp.action_on_exceed,
    bp.is_active,
    CASE
        WHEN bp.limit_tokens IS NOT NULL AND usage_by_policy.actual_tokens > bp.limit_tokens THEN 'exceeded'
        WHEN bp.limit_currency IS NOT NULL AND usage_by_policy.actual_cost > bp.limit_currency THEN 'exceeded'
        WHEN bp.is_active THEN 'active'
        ELSE 'inactive'
    END AS status
FROM budget_policies bp
JOIN usage_by_policy ON usage_by_policy.policy_id = bp.id
LEFT JOIN users ON bp.target_type = 'user' AND users.id = bp.target_id
LEFT JOIN virtual_keys ON bp.target_type = 'key' AND virtual_keys.id = bp.target_id
LEFT JOIN models ON bp.target_type = 'model' AND models.id = bp.target_id
ORDER BY bp.created_at ASC, bp.id ASC
LIMIT $9
`, pgTime(filters.StartAt), pgTime(filters.EndAt), pgUUID(filters.UserID), pgUUID(filters.KeyID), pgUUID(filters.ProviderID), pgUUID(filters.ModelID), filters.Status, filters.UsageSource, filters.MaxRows)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var row BudgetReportRow
		var policyID pgtype.UUID
		var actualCost pgtype.Numeric
		if err := rows.Scan(
			&policyID,
			&row.Name,
			&row.TargetType,
			&row.TargetID,
			&row.TargetName,
			&row.Period,
			&row.LimitTokens,
			&row.LimitCurrency,
			&row.ActualTokens,
			&actualCost,
			&row.Currency,
			&row.ActionOnExceed,
			&row.IsActive,
			&row.Status,
		); err != nil {
			return err
		}
		row.PolicyID = repo.ToUUID(policyID)
		row.ActualCost = numericString(actualCost)
		if err := write(row); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (e *Exporter) RunOnce(ctx context.Context) (int, error) {
	timeout := e.taskTimeout(ctx)
	if err := e.store.FailTimedOutExportTasks(ctx, pgtype.Timestamptz{Time: e.cfg.Now().Add(-timeout), Valid: true}); err != nil {
		return 0, err
	}
	task, err := e.store.ClaimNextExportTask(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if err := e.runTask(ctx, task); err != nil {
		slog.Warn("export task failed", "task_id", repo.ToUUID(task.ID).String(), "error", safeError(err))
	}
	return 1, nil
}

func (e *Exporter) runTask(ctx context.Context, task db.ExportTask) error {
	if err := os.MkdirAll(e.cfg.Directory, 0o750); err != nil {
		return e.fail(ctx, task.ID, nil, err)
	}
	finalPath := filepath.Join(e.cfg.Directory, "export-"+repo.ToUUID(task.ID).String()+".csv")
	tmp, err := os.CreateTemp(e.cfg.Directory, "export-*.tmp")
	if err != nil {
		return e.fail(ctx, task.ID, nil, err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	recordCount, err := e.writeTask(ctx, task, tmp)
	closeErr := tmp.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return e.fail(ctx, task.ID, &tmpPath, err)
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		return e.fail(ctx, task.ID, &tmpPath, err)
	}
	stat, err := os.Stat(finalPath)
	if err != nil {
		return e.fail(ctx, task.ID, nil, err)
	}
	fileSize := stat.Size()
	records := int32(recordCount)
	_, err = e.store.CompleteExportTask(ctx, db.CompleteExportTaskParams{
		ID:            task.ID,
		FilePath:      &finalPath,
		FileSizeBytes: &fileSize,
		RecordCount:   &records,
	})
	if err != nil {
		_ = os.Remove(finalPath)
		return e.fail(ctx, task.ID, nil, err)
	}
	return nil
}

func (e *Exporter) writeTask(ctx context.Context, task db.ExportTask, file *os.File) (int, error) {
	filters, err := e.filters(ctx, task.Params)
	if err != nil {
		return 0, err
	}
	var params taskParams
	if err := json.Unmarshal(task.Params, &params); err != nil {
		return 0, err
	}
	w := NewCSVWriter(file)
	stopHeartbeat, heartbeatErr := e.startHeartbeat(ctx, task.ID)
	defer stopHeartbeat()
	if err := heartbeatErr(); err != nil {
		return 0, err
	}
	recordCount := 0
	if err := e.writeRows(ctx, task.ID, params.Type, filters, w, &recordCount); err != nil {
		return 0, err
	}
	if err := heartbeatErr(); err != nil {
		return 0, err
	}
	if err := w.Close(); err != nil {
		return 0, err
	}
	return recordCount, nil
}

func (e *Exporter) writeRows(ctx context.Context, taskID pgtype.UUID, exportType string, filters UsageFilters, w *CSVWriter, recordCount *int) error {
	heartbeat := func() error {
		*recordCount = *recordCount + 1
		return e.store.HeartbeatExportTask(ctx, taskID)
	}
	switch exportType {
	case "usage_summary":
		if err := w.WriteUsageSummaryHeader(); err != nil {
			return err
		}
		return e.query.ExportUsage(ctx, filters, func(row UsageRow) error {
			if err := w.WriteUsageSummaryRow(row); err != nil {
				return err
			}
			return heartbeat()
		})
	case "usage_events":
		if err := w.WriteUsageEventsHeader(); err != nil {
			return err
		}
		return e.query.ExportUsageEvents(ctx, filters, func(row UsageEventRow) error {
			if err := w.WriteUsageEventRow(row); err != nil {
				return err
			}
			return heartbeat()
		})
	case "budget_report":
		if err := w.WriteBudgetReportHeader(); err != nil {
			return err
		}
		return e.query.ExportBudgetReport(ctx, filters, func(row BudgetReportRow) error {
			if err := w.WriteBudgetReportRow(row); err != nil {
				return err
			}
			return heartbeat()
		})
	default:
		return errors.New("unsupported_export_type")
	}
}

func (e *Exporter) startHeartbeat(ctx context.Context, taskID pgtype.UUID) (func(), func() error) {
	hbCtx, cancel := context.WithCancel(ctx)
	errCh := make(chan error, 1)
	heartbeat := func() bool {
		if err := e.store.HeartbeatExportTask(hbCtx, taskID); err != nil {
			select {
			case errCh <- err:
			default:
			}
			return false
		}
		return true
	}
	if !heartbeat() {
		cancel()
		return cancel, func() error {
			select {
			case err := <-errCh:
				return err
			default:
				return nil
			}
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(e.cfg.HeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-hbCtx.Done():
				return
			case <-ticker.C:
				if !heartbeat() {
					return
				}
			}
		}
	}()
	stop := func() {
		cancel()
		<-done
	}
	lastErr := func() error {
		select {
		case err := <-errCh:
			return err
		default:
			return nil
		}
	}
	return stop, lastErr
}

func (e *Exporter) filters(ctx context.Context, raw []byte) (UsageFilters, error) {
	var params taskParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return UsageFilters{}, err
	}
	switch params.Type {
	case "usage_summary", "usage_events", "budget_report":
	default:
		return UsageFilters{}, errors.New("unsupported_export_type")
	}
	start, end, err := e.rangeFor(params)
	if err != nil {
		return UsageFilters{}, err
	}
	maxRangeDays := e.maxRangeDays(ctx)
	if end.Sub(start) > time.Duration(maxRangeDays)*24*time.Hour {
		return UsageFilters{}, errors.New("export range exceeds max range days")
	}
	maxRows := params.MaxRows
	maxRowsLimit := e.maxRows(ctx)
	if maxRows <= 0 || maxRows > maxRowsLimit {
		maxRows = maxRowsLimit
	}
	filters := UsageFilters{StartAt: start, EndAt: end, MaxRows: maxRows}
	if filters.UserID, err = optionalUUID(params.UserID); err != nil {
		return UsageFilters{}, err
	}
	if filters.KeyID, err = optionalUUID(params.KeyID); err != nil {
		return UsageFilters{}, err
	}
	if filters.ProviderID, err = optionalUUID(params.ProviderID); err != nil {
		return UsageFilters{}, err
	}
	if filters.ModelID, err = optionalUUID(params.ModelID); err != nil {
		return UsageFilters{}, err
	}
	filters.Status = params.Status
	filters.UsageSource = params.UsageSource
	return filters, nil
}

func (e *Exporter) rangeFor(params taskParams) (time.Time, time.Time, error) {
	now := e.cfg.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	switch params.Preset {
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
		if params.StartAt == nil || params.EndAt == nil || !params.StartAt.Before(*params.EndAt) {
			return time.Time{}, time.Time{}, errors.New("invalid_export_range")
		}
		return params.StartAt.UTC(), params.EndAt.UTC(), nil
	default:
		return time.Time{}, time.Time{}, errors.New("invalid_export_preset")
	}
}

func (e *Exporter) taskTimeout(ctx context.Context) time.Duration {
	setting, err := e.store.GetSystemSetting(ctx, "export.task_timeout_seconds")
	if err != nil {
		return e.cfg.TaskTimeout
	}
	var seconds int
	if err := json.Unmarshal(setting.ConfigValue, &seconds); err != nil || seconds <= 0 {
		return e.cfg.TaskTimeout
	}
	return time.Duration(seconds) * time.Second
}

func (e *Exporter) maxRows(ctx context.Context) int {
	setting, err := e.store.GetSystemSetting(ctx, "export.max_rows")
	if err != nil {
		return e.cfg.MaxRows
	}
	var rows int
	if err := json.Unmarshal(setting.ConfigValue, &rows); err != nil || rows <= 0 {
		return e.cfg.MaxRows
	}
	return rows
}

func (e *Exporter) maxRangeDays(ctx context.Context) int {
	setting, err := e.store.GetSystemSetting(ctx, "export.max_range_days")
	if err != nil {
		return e.cfg.MaxRangeDays
	}
	var days int
	if err := json.Unmarshal(setting.ConfigValue, &days); err != nil || days <= 0 {
		return e.cfg.MaxRangeDays
	}
	return days
}

func (e *Exporter) fail(ctx context.Context, id pgtype.UUID, tmpPath *string, cause error) error {
	if tmpPath != nil {
		_ = os.Remove(*tmpPath)
	}
	message := safeError(cause)
	_, err := e.store.FailExportTask(ctx, db.FailExportTaskParams{
		ID:           id,
		ErrorMessage: &message,
	})
	if err != nil {
		return err
	}
	return cause
}

func safeError(err error) string {
	if err == nil {
		return "export_failed"
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "prompt") || strings.Contains(msg, "response") || strings.Contains(msg, "key") || strings.Contains(msg, "secret") {
		return "export_failed"
	}
	var b strings.Builder
	for _, r := range msg {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == ' ' {
			b.WriteRune(r)
		}
	}
	clean := strings.TrimSpace(b.String())
	if clean == "" {
		clean = "export_failed"
	}
	if len(clean) > 80 {
		clean = clean[:80]
	}
	return clean
}

func optionalUUID(raw string) (*uuid.UUID, error) {
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid uuid")
	}
	return &id, nil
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
