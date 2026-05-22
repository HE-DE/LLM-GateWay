package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

type fakeAuditDB struct {
	query string
	args  []any
}

func (f *fakeAuditDB) Exec(context.Context, string, ...interface{}) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func (f *fakeAuditDB) Query(_ context.Context, sql string, args ...interface{}) (pgx.Rows, error) {
	f.query = sql
	f.args = append([]any(nil), args...)
	return &fakeRows{
		values: [][]any{auditLogValues(db.AuditLog{
			ID:         pgtype.UUID{Bytes: [16]byte{1}, Valid: true},
			ActorID:    repo.ToPgUUID(testAuditActorID),
			Action:     "key.rotate",
			TargetType: "virtual_key",
			TargetID:   pgtype.UUID{Bytes: [16]byte{2}, Valid: true},
			CreatedAt:  pgtype.Timestamptz{Time: time.Date(2026, 5, 21, 9, 0, 0, 0, time.UTC), Valid: true},
		})},
	}, nil
}

func (f *fakeAuditDB) QueryRow(context.Context, string, ...interface{}) pgx.Row {
	return fakeRow{err: errors.New("unexpected query row")}
}

var testAuditActorID = uuid.MustParse("00000000-0000-0000-0000-000000000123")

func TestAuditListPassesQueryFiltersToFilteredQuery(t *testing.T) {
	fakeDB := &fakeAuditDB{}
	router := setupAuditRouter(fakeDB)

	w := performAuditJSON(router, "/api/admin/audit?actor_id=00000000-0000-0000-0000-000000000123&action=key.rotate&target_type=virtual_key&start_at=2026-05-21T08:00:00Z&end_at=2026-05-22T08:00:00Z&limit=25&offset=50")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, fakeDB.query, "WHERE ($1::uuid IS NULL OR actor_id = $1::uuid)")
	require.Len(t, fakeDB.args, 7)
	assert.Equal(t, repo.ToPgUUID(testAuditActorID), fakeDB.args[0])
	assert.Equal(t, "key.rotate", *fakeDB.args[1].(*string))
	assert.Equal(t, "virtual_key", *fakeDB.args[2].(*string))
	assert.Equal(t, time.Date(2026, 5, 21, 8, 0, 0, 0, time.UTC), fakeDB.args[3].(pgtype.Timestamptz).Time)
	assert.Equal(t, time.Date(2026, 5, 22, 8, 0, 0, 0, time.UTC), fakeDB.args[4].(pgtype.Timestamptz).Time)
	assert.Equal(t, int32(50), fakeDB.args[5])
	assert.Equal(t, int32(25), fakeDB.args[6])

	var body []map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body, 1)
	assert.Equal(t, "key.rotate", body[0]["action"])
}

func TestAuditListRejectsInvalidActorID(t *testing.T) {
	router := setupAuditRouter(&fakeAuditDB{})

	w := performAuditJSON(router, "/api/admin/audit?actor_id=not-a-uuid")

	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "invalid actor_id")
}

func auditLogValues(log db.AuditLog) []any {
	return []any{
		log.ID,
		log.ActorID,
		log.Action,
		log.TargetType,
		log.TargetID,
		log.Detail,
		log.IpAddress,
		log.CreatedAt,
	}
}

func setupAuditRouter(dbtx *fakeAuditDB) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/api/admin/audit", NewAuditHandler(repo.New(dbtx)).List)
	return router
}

func performAuditJSON(router http.Handler, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, strings.NewReader(""))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}
