//go:build integration

package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/control/auth"
	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
	"github.com/company/llm-gateway/internal/testutil"
)

func TestExportTaskAPIs(t *testing.T) {
	router, q, rawDB, exportDir := setupExportIntegrationRouter(t)
	root := testutil.SeedUser(t, q.Queries, "root-export", "password123", "super_admin")
	admin := testutil.SeedUser(t, q.Queries, "admin-export", "password123", "admin")
	adminToken := loginSettingsIntegration(t, router, "admin-export", "password123")
	rootToken := loginSettingsIntegration(t, router, "root-export", "password123")

	valid := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/exports", adminToken, gin.H{
		"type":   "usage_summary",
		"preset": "7d",
	})
	require.Equal(t, http.StatusCreated, valid.Code, valid.Body.String())
	var created map[string]any
	require.NoError(t, json.Unmarshal(valid.Body.Bytes(), &created))
	taskID := created["id"].(string)
	assert.Equal(t, "pending", created["status"])
	assert.Equal(t, repo.ToUUID(admin.ID).String(), created["creator_id"])
	assert.NotContains(t, valid.Body.String(), "file_path")

	invalidType := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/exports", adminToken, gin.H{
		"type":   "prompt_dump",
		"preset": "7d",
	})
	require.Equal(t, http.StatusBadRequest, invalidType.Code, invalidType.Body.String())
	invalidFilter := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/exports", adminToken, gin.H{
		"type":    "usage_summary",
		"preset":  "7d",
		"user_id": "not-a-uuid",
	})
	require.Equal(t, http.StatusBadRequest, invalidFilter.Code, invalidFilter.Body.String())
	tooLargeRange := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/exports", adminToken, gin.H{
		"type":     "usage_summary",
		"preset":   "custom",
		"start_at": "2025-01-01T00:00:00Z",
		"end_at":   "2026-05-21T00:00:00Z",
	})
	require.Equal(t, http.StatusBadRequest, tooLargeRange.Code, tooLargeRange.Body.String())

	otherTask, err := q.CreateExportTask(context.Background(), db.CreateExportTaskParams{
		CreatorID: root.ID,
		Params:    []byte(`{"type":"usage_summary","preset":"7d","max_rows":100000}`),
	})
	require.NoError(t, err)

	list := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/exports", adminToken, nil)
	require.Equal(t, http.StatusOK, list.Code, list.Body.String())
	assert.Contains(t, list.Body.String(), taskID)
	assert.NotContains(t, list.Body.String(), repo.ToUUID(otherTask.ID).String())
	assert.NotContains(t, list.Body.String(), "file_path")

	rootList := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/exports", rootToken, nil)
	require.Equal(t, http.StatusOK, rootList.Code, rootList.Body.String())
	assert.Contains(t, rootList.Body.String(), repo.ToUUID(otherTask.ID).String())

	get := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/exports/"+taskID, adminToken, nil)
	require.Equal(t, http.StatusOK, get.Code, get.Body.String())
	assert.Contains(t, get.Body.String(), taskID)
	assert.NotContains(t, get.Body.String(), "file_path")

	pendingDownload := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/exports/"+taskID+"/download", adminToken, nil)
	require.Equal(t, http.StatusConflict, pendingDownload.Code, pendingDownload.Body.String())

	cancel := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/exports/"+taskID+"/cancel", adminToken, nil)
	require.Equal(t, http.StatusOK, cancel.Code, cancel.Body.String())
	assert.Contains(t, cancel.Body.String(), `"status":"cancelled"`)

	failedTask, err := q.CreateExportTask(context.Background(), db.CreateExportTaskParams{
		CreatorID: admin.ID,
		Params:    []byte(`{"type":"usage_summary","preset":"7d","max_rows":100000}`),
	})
	require.NoError(t, err)
	_, err = rawDB.Exec(context.Background(), `UPDATE export_tasks SET status = 'failed', error_message = 'test failure' WHERE id = $1`, failedTask.ID)
	require.NoError(t, err)
	failedDownload := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/exports/"+repo.ToUUID(failedTask.ID).String()+"/download", adminToken, nil)
	require.Equal(t, http.StatusConflict, failedDownload.Code, failedDownload.Body.String())

	filePath := filepath.Join(exportDir, "usage-summary.csv")
	require.NoError(t, os.WriteFile(filePath, []byte("date,total\n2026-05-21,1\n"), 0o600))
	successTask, err := q.CreateExportTask(context.Background(), db.CreateExportTaskParams{
		CreatorID: admin.ID,
		Params:    []byte(`{"type":"usage_summary","preset":"7d","max_rows":100000}`),
	})
	require.NoError(t, err)
	_, err = rawDB.Exec(context.Background(), `UPDATE export_tasks SET status = 'success', file_path = $1 WHERE id = $2`, filePath, successTask.ID)
	require.NoError(t, err)
	download := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/exports/"+repo.ToUUID(successTask.ID).String()+"/download", adminToken, nil)
	require.Equal(t, http.StatusOK, download.Code, download.Body.String())
	assert.Contains(t, download.Body.String(), "date,total")
	assert.NotContains(t, download.Body.String(), filePath)

	var auditCount int
	err = rawDB.QueryRow(context.Background(), `SELECT count(*) FROM audit_logs WHERE actor_id = $1 AND action IN ('export.create', 'export.cancel', 'export.download')`, admin.ID).Scan(&auditCount)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, auditCount, 3)

	var params []byte
	err = rawDB.QueryRow(context.Background(), `SELECT params FROM export_tasks WHERE id = $1`, successTask.ID).Scan(&params)
	require.NoError(t, err)
	lowerParams := strings.ToLower(string(params))
	assert.NotContains(t, lowerParams, "prompt")
	assert.NotContains(t, lowerParams, "response")
	assert.NotContains(t, lowerParams, "api_key")
	assert.NotContains(t, lowerParams, "sk-")
}

func setupExportIntegrationRouter(t *testing.T) (*gin.Engine, *repo.Queries, settingsIntegrationDB, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	containers := testutil.StartContainers(t)
	testutil.RunMigrations(t, containers.Pool)

	q := repo.New(containers.Pool)
	jwtMgr := auth.NewJWTManager("test-secret", time.Hour)
	authHandler := NewAuthHandler(q, jwtMgr, NewRedisLoginLimiter(containers.Redis, 5, 15*time.Minute))
	exportDir := t.TempDir()
	exportHandler := NewExportHandler(q, ExportHandlerConfig{
		Directory:    exportDir,
		MaxRows:      100000,
		MaxRangeDays: 366,
	})

	router := gin.New()
	router.POST("/api/admin/login", authHandler.Login)
	admin := router.Group("/api/admin")
	admin.Use(auth.AuthMiddleware(jwtMgr))
	{
		admin.POST("/exports", auth.RequireRoles("super_admin", "admin"), exportHandler.Create)
		admin.GET("/exports", auth.RequireRoles("super_admin", "admin"), exportHandler.List)
		admin.GET("/exports/:id", auth.RequireRoles("super_admin", "admin"), exportHandler.Get)
		admin.POST("/exports/:id/cancel", auth.RequireRoles("super_admin", "admin"), exportHandler.Cancel)
		admin.GET("/exports/:id/download", auth.RequireRoles("super_admin", "admin"), exportHandler.Download)
	}
	return router, q, containers.Pool, exportDir
}
