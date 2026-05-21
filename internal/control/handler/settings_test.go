package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

type fakeSettingsDB struct {
	settings         map[string]db.SystemSetting
	configChanges    []db.InsertConfigChangeParams
	auditLogs        []db.InsertAuditLogParams
	failConfigChange bool
	failAudit        bool

	inTx       bool
	parent     *fakeSettingsDB
	began      bool
	committed  bool
	rolledBack bool
}

func newFakeSettingsDB() *fakeSettingsDB {
	now := pgtype.Timestamptz{Time: time.Date(2026, 5, 21, 8, 0, 0, 0, time.UTC), Valid: true}
	return &fakeSettingsDB{
		settings: map[string]db.SystemSetting{
			"admin.rate_limit_per_minute": {
				ConfigKey:   "admin.rate_limit_per_minute",
				ConfigValue: []byte("120"),
				Version:     1,
				Description: "Default per-admin request limit",
				CreatedAt:   now,
				UpdatedAt:   now,
			},
			"export.max_rows": {
				ConfigKey:   "export.max_rows",
				ConfigValue: []byte("100000"),
				Version:     1,
				Description: "Maximum rows per export task",
				CreatedAt:   now,
				UpdatedAt:   now,
			},
		},
	}
}

func (f *fakeSettingsDB) Exec(context.Context, string, ...interface{}) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func (f *fakeSettingsDB) Begin(context.Context) (pgx.Tx, error) {
	tx := &fakeSettingsDB{
		settings:         cloneSettings(f.settings),
		configChanges:    append([]db.InsertConfigChangeParams(nil), f.configChanges...),
		auditLogs:        append([]db.InsertAuditLogParams(nil), f.auditLogs...),
		failConfigChange: f.failConfigChange,
		failAudit:        f.failAudit,
		inTx:             true,
		parent:           f,
	}
	f.began = true
	return tx, nil
}

func (f *fakeSettingsDB) Commit(context.Context) error {
	if f.parent != nil {
		f.parent.settings = f.settings
		f.parent.configChanges = f.configChanges
		f.parent.auditLogs = f.auditLogs
		f.parent.committed = true
	}
	return nil
}

func (f *fakeSettingsDB) Rollback(context.Context) error {
	if f.parent != nil {
		f.parent.rolledBack = true
	}
	return nil
}

func (f *fakeSettingsDB) BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error) {
	return f.Begin(context.Background())
}
func (f *fakeSettingsDB) CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error) {
	return 0, nil
}
func (f *fakeSettingsDB) SendBatch(context.Context, *pgx.Batch) pgx.BatchResults { return nil }
func (f *fakeSettingsDB) LargeObjects() pgx.LargeObjects                         { return pgx.LargeObjects{} }
func (f *fakeSettingsDB) Prepare(context.Context, string, string) (*pgconn.StatementDescription, error) {
	return nil, nil
}
func (f *fakeSettingsDB) Conn() *pgx.Conn { return nil }

func (f *fakeSettingsDB) Query(_ context.Context, sql string, _ ...interface{}) (pgx.Rows, error) {
	if strings.Contains(sql, "FROM system_settings") {
		return &fakeRows{
			values: [][]any{
				systemSettingValues(f.settings["admin.rate_limit_per_minute"]),
				systemSettingValues(f.settings["export.max_rows"]),
			},
		}, nil
	}
	return nil, errors.New("unexpected query")
}

func (f *fakeSettingsDB) QueryRow(_ context.Context, sql string, args ...interface{}) pgx.Row {
	switch {
	case strings.Contains(sql, "FROM system_settings WHERE config_key"):
		setting, ok := f.settings[args[0].(string)]
		if !ok {
			return fakeRow{err: pgx.ErrNoRows}
		}
		return fakeRow{values: systemSettingValues(setting)}
	case strings.Contains(sql, "UPDATE system_settings"):
		key := args[0].(string)
		value := append([]byte(nil), args[1].([]byte)...)
		updatedBy := args[2].(pgtype.UUID)
		expectedVersion := args[3].(int32)
		setting, ok := f.settings[key]
		if !ok || setting.Version != expectedVersion {
			return fakeRow{err: pgx.ErrNoRows}
		}
		setting.ConfigValue = value
		setting.UpdatedBy = updatedBy
		setting.Version++
		setting.UpdatedAt = pgtype.Timestamptz{Time: time.Date(2026, 5, 21, 8, 1, 0, 0, time.UTC), Valid: true}
		f.settings[key] = setting
		return fakeRow{values: systemSettingValues(setting)}
	case strings.Contains(sql, "INSERT INTO config_changes"):
		if f.failConfigChange {
			return fakeRow{err: errors.New("config change insert failed")}
		}
		oldValue := args[2].(*string)
		newValue := args[3].(*string)
		params := db.InsertConfigChangeParams{
			ActorID:   args[0].(pgtype.UUID),
			ConfigKey: args[1].(string),
			OldValue:  oldValue,
			NewValue:  newValue,
			Reason:    args[4].(string),
		}
		f.configChanges = append(f.configChanges, params)
		return fakeRow{values: []any{pgtype.UUID{Valid: true}, params.ActorID, params.ConfigKey, oldValue, newValue, params.Reason, pgtype.Timestamptz{Valid: true}}}
	case strings.Contains(sql, "INSERT INTO audit_logs"):
		if f.failAudit {
			return fakeRow{err: errors.New("audit insert failed")}
		}
		params := db.InsertAuditLogParams{
			ActorID:    args[0].(pgtype.UUID),
			Action:     args[1].(string),
			TargetType: args[2].(string),
			TargetID:   args[3].(pgtype.UUID),
			Detail:     args[4].([]byte),
			IpAddress:  nil,
		}
		f.auditLogs = append(f.auditLogs, params)
		return fakeRow{values: []any{pgtype.UUID{Valid: true}, params.ActorID, params.Action, params.TargetType, params.TargetID, params.Detail, params.IpAddress, pgtype.Timestamptz{Valid: true}}}
	default:
		return fakeRow{err: errors.New("unexpected query row")}
	}
}

type fakeRow struct {
	values []any
	err    error
}

func (r fakeRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	for i := range dest {
		assignScanValue(dest[i], r.values[i])
	}
	return nil
}

type fakeRows struct {
	values [][]any
	index  int
}

func (r *fakeRows) Close()                                       {}
func (r *fakeRows) Err() error                                   { return nil }
func (r *fakeRows) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (r *fakeRows) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (r *fakeRows) Next() bool {
	if r.index >= len(r.values) {
		return false
	}
	r.index++
	return true
}
func (r *fakeRows) Scan(dest ...any) error {
	row := fakeRow{values: r.values[r.index-1]}
	return row.Scan(dest...)
}
func (r *fakeRows) Values() ([]any, error) { return r.values[r.index-1], nil }
func (r *fakeRows) RawValues() [][]byte    { return nil }
func (r *fakeRows) Conn() *pgx.Conn        { return nil }

func systemSettingValues(setting db.SystemSetting) []any {
	return []any{
		setting.ConfigKey,
		setting.ConfigValue,
		setting.Version,
		setting.Description,
		setting.UpdatedBy,
		setting.CreatedAt,
		setting.UpdatedAt,
	}
}

func cloneSettings(settings map[string]db.SystemSetting) map[string]db.SystemSetting {
	cloned := make(map[string]db.SystemSetting, len(settings))
	for key, setting := range settings {
		setting.ConfigValue = append([]byte(nil), setting.ConfigValue...)
		cloned[key] = setting
	}
	return cloned
}

func assignScanValue(dest any, value any) {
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
	case **string:
		*d = value.(*string)
	case **netip.Addr:
		*d = nil
	default:
		panic("unsupported scan destination")
	}
}

func setupSettingsRouter(dbtx *fakeSettingsDB) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	handler := NewSettingsHandler(repo.New(dbtx))
	router.GET("/api/admin/settings", handler.List)
	router.PUT("/api/admin/settings/:key", handler.Update)
	return router
}

func performSettingsJSON(router http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestSettingsListReturnsSeededSettings(t *testing.T) {
	router := setupSettingsRouter(newFakeSettingsDB())

	w := performSettingsJSON(router, http.MethodGet, "/api/admin/settings", "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body []map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body, 2)
	assert.Equal(t, "admin.rate_limit_per_minute", body[0]["config_key"])
	assert.Equal(t, float64(120), body[0]["config_value"])
	assert.Equal(t, float64(1), body[0]["version"])
	assert.Equal(t, "Default per-admin request limit", body[0]["description"])
	assert.Equal(t, "export.max_rows", body[1]["config_key"])
}

func TestSettingsUpdateWithMatchingVersionReturnsIncrementedVersion(t *testing.T) {
	router := setupSettingsRouter(newFakeSettingsDB())

	w := performSettingsJSON(router, http.MethodPut, "/api/admin/settings/export.max_rows", `{
		"config_value": 200000,
		"expected_version": 1,
		"reason": "increase export limit"
	}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "export.max_rows", body["config_key"])
	assert.Equal(t, float64(200000), body["config_value"])
	assert.Equal(t, float64(2), body["version"])
}

func TestSettingsUpdateWithStaleVersionReturnsConflict(t *testing.T) {
	router := setupSettingsRouter(newFakeSettingsDB())

	w := performSettingsJSON(router, http.MethodPut, "/api/admin/settings/export.max_rows", `{
		"config_value": 200000,
		"expected_version": 2,
		"reason": "increase export limit"
	}`)

	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "setting_version_conflict")
}

func TestSettingsUpdateUnknownKeyReturnsNotFound(t *testing.T) {
	router := setupSettingsRouter(newFakeSettingsDB())

	w := performSettingsJSON(router, http.MethodPut, "/api/admin/settings/missing.setting", `{
		"config_value": 200000,
		"expected_version": 1,
		"reason": "update missing setting"
	}`)

	require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
}

func TestSettingsUpdateMissingReasonReturnsBadRequest(t *testing.T) {
	router := setupSettingsRouter(newFakeSettingsDB())

	w := performSettingsJSON(router, http.MethodPut, "/api/admin/settings/export.max_rows", `{
		"config_value": 200000,
		"expected_version": 1
	}`)

	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
}

func TestSettingsUpdateWritesConfigChangeAndAuditLog(t *testing.T) {
	fakeDB := newFakeSettingsDB()
	router := setupSettingsRouter(fakeDB)

	w := performSettingsJSON(router, http.MethodPut, "/api/admin/settings/export.max_rows", `{
		"config_value": 200000,
		"expected_version": 1,
		"reason": "increase export limit"
	}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Len(t, fakeDB.configChanges, 1)
	assert.Equal(t, "export.max_rows", fakeDB.configChanges[0].ConfigKey)
	assert.Equal(t, "100000", *fakeDB.configChanges[0].OldValue)
	assert.Equal(t, "200000", *fakeDB.configChanges[0].NewValue)
	assert.Equal(t, "increase export limit", fakeDB.configChanges[0].Reason)
	require.Len(t, fakeDB.auditLogs, 1)
	assert.Equal(t, "setting.update", fakeDB.auditLogs[0].Action)
	assert.Equal(t, "system_setting", fakeDB.auditLogs[0].TargetType)
	var detail map[string]any
	require.NoError(t, json.Unmarshal(fakeDB.auditLogs[0].Detail, &detail))
	assert.Equal(t, "export.max_rows", detail["config_key"])
	assert.Equal(t, "100000", detail["old_value"])
	assert.Equal(t, "200000", detail["new_value"])
	assert.Equal(t, "increase export limit", detail["reason"])
	assert.Equal(t, float64(1), detail["expected_version"])
	assert.Equal(t, float64(2), detail["version"])
}

func TestSettingsUpdateRollsBackWhenConfigChangeInsertFails(t *testing.T) {
	fakeDB := newFakeSettingsDB()
	fakeDB.failConfigChange = true
	router := setupSettingsRouter(fakeDB)

	w := performSettingsJSON(router, http.MethodPut, "/api/admin/settings/export.max_rows", `{
		"config_value": 200000,
		"expected_version": 1,
		"reason": "increase export limit"
	}`)

	require.Equal(t, http.StatusInternalServerError, w.Code, w.Body.String())
	assert.True(t, fakeDB.rolledBack)
	assert.False(t, fakeDB.committed)
	assert.Equal(t, []byte("100000"), fakeDB.settings["export.max_rows"].ConfigValue)
	assert.Equal(t, int32(1), fakeDB.settings["export.max_rows"].Version)
	assert.Empty(t, fakeDB.configChanges)
	assert.Empty(t, fakeDB.auditLogs)
}

func TestSettingsUpdateRollsBackWhenAuditInsertFails(t *testing.T) {
	fakeDB := newFakeSettingsDB()
	fakeDB.failAudit = true
	router := setupSettingsRouter(fakeDB)

	w := performSettingsJSON(router, http.MethodPut, "/api/admin/settings/export.max_rows", `{
		"config_value": 200000,
		"expected_version": 1,
		"reason": "increase export limit"
	}`)

	require.Equal(t, http.StatusInternalServerError, w.Code, w.Body.String())
	assert.True(t, fakeDB.rolledBack)
	assert.False(t, fakeDB.committed)
	assert.Equal(t, []byte("100000"), fakeDB.settings["export.max_rows"].ConfigValue)
	assert.Equal(t, int32(1), fakeDB.settings["export.max_rows"].Version)
	assert.Empty(t, fakeDB.configChanges)
	assert.Empty(t, fakeDB.auditLogs)
}
