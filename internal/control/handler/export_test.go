package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/control/auth"
	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

type fakeExportDB struct {
	tasks       map[string]db.ExportTask
	auditLogs   []db.InsertAuditLogParams
	maxRows     []byte
	maxRangeDay []byte
	now         time.Time
}

func newFakeExportDB() *fakeExportDB {
	return &fakeExportDB{
		tasks:       map[string]db.ExportTask{},
		maxRows:     []byte("100000"),
		maxRangeDay: []byte("366"),
		now:         time.Date(2026, 5, 21, 8, 0, 0, 0, time.UTC),
	}
}

func (f *fakeExportDB) Exec(context.Context, string, ...interface{}) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func (f *fakeExportDB) Query(_ context.Context, sql string, args ...interface{}) (pgx.Rows, error) {
	if !strings.Contains(sql, "FROM export_tasks") {
		return nil, errors.New("unexpected query")
	}
	var rows [][]any
	filter := args[0].(pgtype.UUID)
	for _, task := range f.tasks {
		if filter.Valid && task.CreatorID != filter {
			continue
		}
		rows = append(rows, exportTaskValues(task))
	}
	return &fakeExportRows{values: rows}, nil
}

func (f *fakeExportDB) QueryRow(_ context.Context, sql string, args ...interface{}) pgx.Row {
	switch {
	case strings.Contains(sql, "INSERT INTO export_tasks"):
		task := db.ExportTask{
			ID:          repo.ToPgUUID(uuid.New()),
			CreatorID:   args[0].(pgtype.UUID),
			Status:      "pending",
			Params:      append([]byte(nil), args[1].([]byte)...),
			HeartbeatAt: pgtype.Timestamptz{Time: f.now, Valid: true},
			CreatedAt:   pgtype.Timestamptz{Time: f.now, Valid: true},
			UpdatedAt:   pgtype.Timestamptz{Time: f.now, Valid: true},
		}
		f.tasks[repo.ToUUID(task.ID).String()] = task
		return fakeExportRow{values: exportTaskValues(task)}
	case strings.Contains(sql, "SELECT id, creator_id") && strings.Contains(sql, "FROM export_tasks WHERE id"):
		task, ok := f.tasks[repo.ToUUID(args[0].(pgtype.UUID)).String()]
		if !ok {
			return fakeExportRow{err: pgx.ErrNoRows}
		}
		return fakeExportRow{values: exportTaskValues(task)}
	case strings.Contains(sql, "UPDATE export_tasks") && strings.Contains(sql, "status = 'cancelled'"):
		id := repo.ToUUID(args[0].(pgtype.UUID)).String()
		task, ok := f.tasks[id]
		if !ok || (task.Status != "pending" && task.Status != "running") {
			return fakeExportRow{err: pgx.ErrNoRows}
		}
		task.Status = "cancelled"
		task.UpdatedAt = pgtype.Timestamptz{Time: f.now.Add(time.Minute), Valid: true}
		f.tasks[id] = task
		return fakeExportRow{values: exportTaskValues(task)}
	case strings.Contains(sql, "FROM system_settings WHERE config_key"):
		key := args[0].(string)
		value := f.maxRows
		if key == "export.max_range_days" {
			value = f.maxRangeDay
		}
		return fakeExportRow{values: []any{key, value, int32(1), "", pgtype.UUID{}, pgtype.Timestamptz{}, pgtype.Timestamptz{}}}
	case strings.Contains(sql, "INSERT INTO audit_logs"):
		params := db.InsertAuditLogParams{
			ActorID:    args[0].(pgtype.UUID),
			Action:     args[1].(string),
			TargetType: args[2].(string),
			TargetID:   args[3].(pgtype.UUID),
			Detail:     args[4].([]byte),
		}
		if ip, ok := args[5].(*netip.Addr); ok {
			params.IpAddress = ip
		}
		f.auditLogs = append(f.auditLogs, params)
		return fakeExportRow{values: []any{pgtype.UUID{Valid: true}, params.ActorID, params.Action, params.TargetType, params.TargetID, params.Detail, params.IpAddress, pgtype.Timestamptz{Valid: true}}}
	default:
		return fakeExportRow{err: errors.New("unexpected query row")}
	}
}

type fakeExportRow struct {
	values []any
	err    error
}

func (r fakeExportRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	for i := range dest {
		assignExportScanValue(dest[i], r.values[i])
	}
	return nil
}

type fakeExportRows struct {
	values [][]any
	index  int
}

func (r *fakeExportRows) Close()                                       {}
func (r *fakeExportRows) Err() error                                   { return nil }
func (r *fakeExportRows) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (r *fakeExportRows) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (r *fakeExportRows) Next() bool {
	if r.index >= len(r.values) {
		return false
	}
	r.index++
	return true
}
func (r *fakeExportRows) Scan(dest ...any) error {
	row := fakeExportRow{values: r.values[r.index-1]}
	return row.Scan(dest...)
}
func (r *fakeExportRows) Values() ([]any, error) { return r.values[r.index-1], nil }
func (r *fakeExportRows) RawValues() [][]byte    { return nil }
func (r *fakeExportRows) Conn() *pgx.Conn        { return nil }

func assignExportScanValue(dest any, value any) {
	switch d := dest.(type) {
	case *string:
		*d = value.(string)
	case *[]byte:
		*d = append([]byte(nil), value.([]byte)...)
	case *int32:
		*d = value.(int32)
	case *pgtype.UUID:
		*d = value.(pgtype.UUID)
	case *pgtype.Timestamptz:
		*d = value.(pgtype.Timestamptz)
	case **int64:
		if value == nil {
			*d = nil
			return
		}
		*d = value.(*int64)
	case **int32:
		if value == nil {
			*d = nil
			return
		}
		*d = value.(*int32)
	case **string:
		if value == nil {
			*d = nil
			return
		}
		*d = value.(*string)
	case **netip.Addr:
		if value == nil {
			*d = nil
			return
		}
		*d = value.(*netip.Addr)
	default:
		panic("unsupported scan destination")
	}
}

func exportTaskValues(task db.ExportTask) []any {
	return []any{
		task.ID,
		task.CreatorID,
		task.Status,
		task.FilePath,
		task.FileSizeBytes,
		task.RecordCount,
		task.ErrorMessage,
		task.Params,
		task.HeartbeatAt,
		task.CreatedAt,
		task.UpdatedAt,
	}
}

func setupExportRouter(store *fakeExportDB, roles ...string) (*gin.Engine, string, uuid.UUID) {
	return setupExportRouterWithDir(store, os.TempDir(), roles...)
}

func setupExportRouterWithDir(store *fakeExportDB, dir string, roles ...string) (*gin.Engine, string, uuid.UUID) {
	gin.SetMode(gin.TestMode)
	jwtMgr := auth.NewJWTManager("test-secret", time.Hour)
	userID := uuid.New()
	token, _ := jwtMgr.Generate(userID, "exporter", roles)
	handler := NewExportHandler(repo.New(store), ExportHandlerConfig{Directory: dir, MaxRows: 100000, MaxRangeDays: 366})

	router := gin.New()
	admin := router.Group("/api/admin")
	admin.Use(auth.AuthMiddleware(jwtMgr))
	{
		admin.POST("/exports", auth.RequireRoles("super_admin", "admin"), handler.Create)
		admin.GET("/exports", auth.RequireRoles("super_admin", "admin"), handler.List)
		admin.GET("/exports/:id", auth.RequireRoles("super_admin", "admin"), handler.Get)
		admin.POST("/exports/:id/cancel", auth.RequireRoles("super_admin", "admin"), handler.Cancel)
		admin.GET("/exports/:id/download", auth.RequireRoles("super_admin", "admin"), handler.Download)
	}
	return router, token, userID
}

func performExportJSON(router http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestExportCreateValidatesRequest(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{name: "type", body: `{"type":"prompt_dump","preset":"7d"}`},
		{name: "preset", body: `{"type":"usage_summary","preset":"all_time"}`},
		{name: "filters", body: `{"type":"usage_summary","preset":"7d","user_id":"bad"}`},
		{name: "status", body: `{"type":"usage_events","preset":"7d","status":"bad"}`},
		{name: "usage_source", body: `{"type":"usage_events","preset":"7d","usage_source":"prompt"}`},
		{name: "range days", body: `{"type":"usage_summary","preset":"custom","start_at":"2025-01-01T00:00:00Z","end_at":"2026-05-21T00:00:00Z"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router, token, _ := setupExportRouter(newFakeExportDB(), "admin")
			w := performExportJSON(router, http.MethodPost, "/api/admin/exports", token, tc.body)
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		})
	}

	store := newFakeExportDB()
	store.maxRows = []byte("0")
	router, token, _ := setupExportRouter(store, "admin")
	w := performExportJSON(router, http.MethodPost, "/api/admin/exports", token, `{"type":"usage_summary","preset":"7d"}`)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())

	store = newFakeExportDB()
	store.maxRangeDay = []byte("30")
	router, token, _ = setupExportRouter(store, "admin")
	w = performExportJSON(router, http.MethodPost, "/api/admin/exports", token, `{"type":"usage_summary","preset":"year"}`)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
}

func TestExportCreateAcceptsAllSupportedTypes(t *testing.T) {
	for _, exportType := range []string{"usage_summary", "usage_events", "budget_report"} {
		t.Run(exportType, func(t *testing.T) {
			store := newFakeExportDB()
			router, token, _ := setupExportRouter(store, "admin")

			w := performExportJSON(router, http.MethodPost, "/api/admin/exports", token, `{"type":"`+exportType+`","preset":"7d","status":"success","usage_source":"upstream"}`)

			require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
			assert.Contains(t, w.Body.String(), `"type":"`+exportType+`"`)
			assert.Contains(t, w.Body.String(), `"status":"success"`)
			assert.Contains(t, w.Body.String(), `"usage_source":"upstream"`)
		})
	}
}

func TestExportListAndGetReturnCreatorTaskMetadata(t *testing.T) {
	store := newFakeExportDB()
	router, token, userID := setupExportRouter(store, "admin")
	create := performExportJSON(router, http.MethodPost, "/api/admin/exports", token, `{"type":"usage_summary","preset":"7d"}`)
	require.Equal(t, http.StatusCreated, create.Code, create.Body.String())
	var created map[string]any
	require.NoError(t, json.Unmarshal(create.Body.Bytes(), &created))
	id := created["id"].(string)

	list := performExportJSON(router, http.MethodGet, "/api/admin/exports", token, "")
	require.Equal(t, http.StatusOK, list.Code, list.Body.String())
	assert.Contains(t, list.Body.String(), id)
	assert.Contains(t, list.Body.String(), userID.String())
	assert.NotContains(t, list.Body.String(), "file_path")

	get := performExportJSON(router, http.MethodGet, "/api/admin/exports/"+id, token, "")
	require.Equal(t, http.StatusOK, get.Code, get.Body.String())
	assert.Contains(t, get.Body.String(), id)
	assert.Contains(t, get.Body.String(), `"params"`)
	assert.NotContains(t, get.Body.String(), "file_path")
}

func TestExportCancelWorksForPendingAndRunning(t *testing.T) {
	store := newFakeExportDB()
	router, token, userID := setupExportRouter(store, "admin")
	create := performExportJSON(router, http.MethodPost, "/api/admin/exports", token, `{"type":"usage_summary","preset":"7d"}`)
	require.Equal(t, http.StatusCreated, create.Code, create.Body.String())
	var created map[string]any
	require.NoError(t, json.Unmarshal(create.Body.Bytes(), &created))

	cancel := performExportJSON(router, http.MethodPost, "/api/admin/exports/"+created["id"].(string)+"/cancel", token, "")
	require.Equal(t, http.StatusOK, cancel.Code, cancel.Body.String())
	assert.Contains(t, cancel.Body.String(), `"status":"cancelled"`)
	assert.Equal(t, "export.cancel", store.auditLogs[len(store.auditLogs)-1].Action)

	running := exportTaskForTest(repo.ToPgUUID(uuid.New()), repo.ToPgUUID(userID), "running")
	store.tasks[repo.ToUUID(running.ID).String()] = running
	cancelRunning := performExportJSON(router, http.MethodPost, "/api/admin/exports/"+repo.ToUUID(running.ID).String()+"/cancel", token, "")
	require.Equal(t, http.StatusOK, cancelRunning.Code, cancelRunning.Body.String())
}

func TestExportDownloadRejectsPendingAndFailedTasks(t *testing.T) {
	store := newFakeExportDB()
	router, token, userID := setupExportRouter(store, "admin")
	for _, status := range []string{"pending", "failed"} {
		task := exportTaskForTest(repo.ToPgUUID(uuid.New()), repo.ToPgUUID(userID), status)
		store.tasks[repo.ToUUID(task.ID).String()] = task
		w := performExportJSON(router, http.MethodGet, "/api/admin/exports/"+repo.ToUUID(task.ID).String()+"/download", token, "")
		require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	}
}

func TestExportDownloadNeverReturnsRawFilePath(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "export.csv")
	require.NoError(t, os.WriteFile(file, []byte("id,total\n1,2\n"), 0o600))
	store := newFakeExportDB()
	router, token, userID := setupExportRouter(store, "admin")
	task := exportTaskForTest(repo.ToPgUUID(uuid.New()), repo.ToPgUUID(userID), "success")
	task.FilePath = &file
	store.tasks[repo.ToUUID(task.ID).String()] = task

	w := performExportJSON(router, http.MethodGet, "/api/admin/exports/"+repo.ToUUID(task.ID).String()+"/download", token, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.NotContains(t, w.Body.String(), file)
	assert.Equal(t, "export.download", store.auditLogs[len(store.auditLogs)-1].Action)
}

func TestExportDownloadRejectsSymlinkOutsideExportDirectory(t *testing.T) {
	exportDir := t.TempDir()
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "outside.csv")
	require.NoError(t, os.WriteFile(outsideFile, []byte("outside-secret\n"), 0o600))
	linkPath := filepath.Join(exportDir, "link.csv")
	if err := os.Symlink(outsideFile, linkPath); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}

	store := newFakeExportDB()
	router, token, userID := setupExportRouterWithDir(store, exportDir, "admin")
	task := exportTaskForTest(repo.ToPgUUID(uuid.New()), repo.ToPgUUID(userID), "success")
	task.FilePath = &linkPath
	store.tasks[repo.ToUUID(task.ID).String()] = task

	w := performExportJSON(router, http.MethodGet, "/api/admin/exports/"+repo.ToUUID(task.ID).String()+"/download", token, "")
	require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
	assert.NotContains(t, w.Body.String(), "outside-secret")
	assert.NotContains(t, w.Body.String(), linkPath)
}

func exportTaskForTest(id, creatorID pgtype.UUID, status string) db.ExportTask {
	now := pgtype.Timestamptz{Time: time.Date(2026, 5, 21, 8, 0, 0, 0, time.UTC), Valid: true}
	return db.ExportTask{
		ID:          id,
		CreatorID:   creatorID,
		Status:      status,
		Params:      []byte(`{"type":"usage_summary","preset":"7d"}`),
		HeartbeatAt: now,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
}
