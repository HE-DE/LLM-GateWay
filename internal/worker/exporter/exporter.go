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
	StartAt    time.Time
	EndAt      time.Time
	UserID     *uuid.UUID
	KeyID      *uuid.UUID
	ProviderID *uuid.UUID
	ModelID    *uuid.UUID
	MaxRows    int
}

type taskParams struct {
	Type       string     `json:"type"`
	Preset     string     `json:"preset"`
	StartAt    *time.Time `json:"start_at"`
	EndAt      *time.Time `json:"end_at"`
	UserID     string     `json:"user_id"`
	KeyID      string     `json:"key_id"`
	ProviderID string     `json:"provider_id"`
	ModelID    string     `json:"model_id"`
	MaxRows    int        `json:"max_rows"`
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
GROUP BY 1, 2, 3, 4, 5, 6, 7, 8, 17
ORDER BY 1 ASC, 3 ASC, 5 ASC, 7 ASC, 8 ASC
LIMIT $7
`, pgTime(filters.StartAt), pgTime(filters.EndAt), pgUUID(filters.UserID), pgUUID(filters.KeyID), pgUUID(filters.ProviderID), pgUUID(filters.ModelID), filters.MaxRows)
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
	filters, err := e.filters(task.Params)
	if err != nil {
		return 0, err
	}
	w := NewCSVWriter(file)
	if err := w.WriteHeader(); err != nil {
		return 0, err
	}
	stopHeartbeat, heartbeatErr := e.startHeartbeat(ctx, task.ID)
	defer stopHeartbeat()
	if err := heartbeatErr(); err != nil {
		return 0, err
	}
	recordCount := 0
	if err := e.query.ExportUsage(ctx, filters, func(row UsageRow) error {
		if err := w.WriteRow(row); err != nil {
			return err
		}
		recordCount++
		if err := e.store.HeartbeatExportTask(ctx, task.ID); err != nil {
			return err
		}
		return nil
	}); err != nil {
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

func (e *Exporter) filters(raw []byte) (UsageFilters, error) {
	var params taskParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return UsageFilters{}, err
	}
	if params.Type != "usage_summary" {
		return UsageFilters{}, errors.New("unsupported_export_type")
	}
	start, end, err := e.rangeFor(params)
	if err != nil {
		return UsageFilters{}, err
	}
	if end.Sub(start) > time.Duration(e.cfg.MaxRangeDays)*24*time.Hour {
		return UsageFilters{}, errors.New("export range exceeds max range days")
	}
	maxRows := params.MaxRows
	if maxRows <= 0 || maxRows > e.cfg.MaxRows {
		maxRows = e.cfg.MaxRows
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
