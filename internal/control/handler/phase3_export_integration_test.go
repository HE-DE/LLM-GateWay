//go:build integration

package handler

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/control/auth"
	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
	"github.com/company/llm-gateway/internal/testutil"
	"github.com/company/llm-gateway/internal/worker/exporter"
)

func TestPhase3ExportTaskAPIs(t *testing.T) {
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
	usageEventsType := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/exports", adminToken, gin.H{
		"type":   "usage_events",
		"preset": "7d",
	})
	require.Equal(t, http.StatusCreated, usageEventsType.Code, usageEventsType.Body.String())
	var usageEventsTypeBody map[string]any
	require.NoError(t, json.Unmarshal(usageEventsType.Body.Bytes(), &usageEventsTypeBody))
	cancelUsageEventsType := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/exports/"+usageEventsTypeBody["id"].(string)+"/cancel", adminToken, nil)
	require.Equal(t, http.StatusOK, cancelUsageEventsType.Code, cancelUsageEventsType.Body.String())
	budgetReportType := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/exports", adminToken, gin.H{
		"type":   "budget_report",
		"preset": "7d",
	})
	require.Equal(t, http.StatusCreated, budgetReportType.Code, budgetReportType.Body.String())
	var budgetReportTypeBody map[string]any
	require.NoError(t, json.Unmarshal(budgetReportType.Body.Bytes(), &budgetReportTypeBody))
	cancelBudgetReportType := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/exports/"+budgetReportTypeBody["id"].(string)+"/cancel", adminToken, nil)
	require.Equal(t, http.StatusOK, cancelBudgetReportType.Code, cancelBudgetReportType.Body.String())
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
	_, err = rawDB.Exec(context.Background(), `UPDATE export_tasks SET status = 'cancelled' WHERE id = $1`, otherTask.ID)
	require.NoError(t, err)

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

	seed := seedPhase3ExportUsage(t, q, rawDB, admin.ID)
	workerTask := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/exports", adminToken, gin.H{
		"type":   "usage_summary",
		"preset": "7d",
	})
	require.Equal(t, http.StatusCreated, workerTask.Code, workerTask.Body.String())
	var workerTaskBody map[string]any
	require.NoError(t, json.Unmarshal(workerTask.Body.Bytes(), &workerTaskBody))
	workerTaskID := workerTaskBody["id"].(string)

	exp := exporter.New(q, exporter.NewDBQuery(rawDB), exporter.Config{Directory: exportDir})
	processed, err := exp.RunOnce(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, processed)

	download := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/exports/"+workerTaskID+"/download", adminToken, nil)
	require.Equal(t, http.StatusOK, download.Code, download.Body.String())
	text := download.Body.String()
	assert.Contains(t, text, "date,user_id,user_name")
	assert.Contains(t, text, "sk-p...abcd")
	assert.NotContains(t, text, seed.keyHash)
	assert.NotContains(t, text, "sk-phase3-abcd")
	assert.NotContains(t, strings.ToLower(text), "prompt")
	assert.NotContains(t, strings.ToLower(text), "response")
	assert.NotContains(t, text, "provider-export-secret")
	assert.NotContains(t, text, exportDir)

	rows, err := csv.NewReader(strings.NewReader(text)).ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, "1", rows[1][8])
	assert.Equal(t, "6", rows[1][13])

	usageEventsTask := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/exports", adminToken, gin.H{
		"type":         "usage_events",
		"preset":       "7d",
		"status":       "success",
		"usage_source": "upstream",
	})
	require.Equal(t, http.StatusCreated, usageEventsTask.Code, usageEventsTask.Body.String())
	var usageEventsTaskBody map[string]any
	require.NoError(t, json.Unmarshal(usageEventsTask.Body.Bytes(), &usageEventsTaskBody))
	usageEventsTaskID := usageEventsTaskBody["id"].(string)
	processed, err = exp.RunOnce(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, processed)
	usageEventsDownload := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/exports/"+usageEventsTaskID+"/download", adminToken, nil)
	require.Equal(t, http.StatusOK, usageEventsDownload.Code, usageEventsDownload.Body.String())
	usageEventsText := usageEventsDownload.Body.String()
	assert.Contains(t, usageEventsText, "created_at,request_id,user_id")
	assert.Contains(t, usageEventsText, "phase3-export-req")
	assert.Contains(t, usageEventsText, "sk-p...abcd")
	assert.NotContains(t, usageEventsText, seed.keyHash)
	assert.NotContains(t, usageEventsText, "sk-phase3-abcd")
	assert.NotContains(t, strings.ToLower(usageEventsText), "prompt")
	assert.NotContains(t, strings.ToLower(usageEventsText), "response")
	assert.NotContains(t, strings.ToLower(usageEventsText), "authorization")
	assert.NotContains(t, usageEventsText, "provider-export-secret")

	budgetReportTask := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/exports", adminToken, gin.H{
		"type":   "budget_report",
		"preset": "7d",
	})
	require.Equal(t, http.StatusCreated, budgetReportTask.Code, budgetReportTask.Body.String())
	var budgetReportTaskBody map[string]any
	require.NoError(t, json.Unmarshal(budgetReportTask.Body.Bytes(), &budgetReportTaskBody))
	budgetReportTaskID := budgetReportTaskBody["id"].(string)
	processed, err = exp.RunOnce(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, processed)
	budgetReportDownload := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/exports/"+budgetReportTaskID+"/download", adminToken, nil)
	require.Equal(t, http.StatusOK, budgetReportDownload.Code, budgetReportDownload.Body.String())
	budgetReportText := budgetReportDownload.Body.String()
	assert.Contains(t, budgetReportText, "policy_id,name,target_type")
	assert.Contains(t, budgetReportText, "phase3-export-budget")
	assert.Contains(t, budgetReportText, "key")
	assert.Contains(t, budgetReportText, "6")
	assert.NotContains(t, strings.ToLower(budgetReportText), "redis")

	var auditCount int
	err = rawDB.QueryRow(context.Background(), `SELECT count(*) FROM audit_logs WHERE actor_id = $1 AND action IN ('export.create', 'export.cancel', 'export.download')`, admin.ID).Scan(&auditCount)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, auditCount, 3)

	var params []byte
	err = rawDB.QueryRow(context.Background(), `SELECT params FROM export_tasks WHERE id = $1`, repo.ToPgUUID(uuid.MustParse(workerTaskID))).Scan(&params)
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

type phase3ExportSeed struct {
	keyHash string
}

func seedPhase3ExportUsage(t *testing.T, q *repo.Queries, rawDB settingsIntegrationDB, userID pgtype.UUID) phase3ExportSeed {
	t.Helper()
	ctx := context.Background()
	keyHash := strings.ReplaceAll(uuid.NewString(), "-", "") + strings.ReplaceAll(uuid.NewString(), "-", "")
	key, err := q.CreateKey(ctx, db.CreateKeyParams{
		UserID:    userID,
		KeyHash:   keyHash,
		KeyPrefix: "sk-phase3-abcd",
		Name:      "phase3-export-key",
		Status:    "active",
	})
	require.NoError(t, err)
	provider, err := q.CreateProvider(ctx, db.CreateProviderParams{
		Name:            "phase3-export-provider",
		ProviderType:    "deepseek",
		BaseUrl:         "https://export.example",
		ApiKeyEncrypted: "provider-export-secret",
		IsEnabled:       true,
		CircuitState:    "closed",
	})
	require.NoError(t, err)
	model, err := q.CreateModel(ctx, db.CreateModelParams{
		ProviderID:       provider.ID,
		PlatformName:     "phase3-export-model",
		UpstreamName:     "deepseek-chat",
		IsEnabled:        true,
		MaxContextTokens: 4096,
		MaxOutputTokens:  1024,
	})
	require.NoError(t, err)
	event, err := q.InsertUsageEvent(ctx, db.InsertUsageEventParams{
		RequestID:            "phase3-export-req",
		UserID:               userID,
		KeyID:                key.ID,
		ProviderID:           provider.ID,
		ModelID:              model.ID,
		RequestStatus:        "success",
		InputTokens:          4,
		OutputTokens:         2,
		TotalTokens:          6,
		UpstreamCost:         numericForTest(t, "0.01"),
		InternalCost:         numericForTest(t, "0.02"),
		Currency:             "CNY",
		LatencyMs:            120,
		UsageSource:          "upstream",
		ReconciliationStatus: "completed",
	})
	require.NoError(t, err)
	_, err = rawDB.Exec(ctx, `UPDATE usage_events SET prompt_content = $1 WHERE id = $2 AND created_at = $3`, "secret prompt", event.ID, event.CreatedAt)
	require.NoError(t, err)
	limitTokens := int64(100)
	_, err = q.CreateBudgetPolicy(ctx, db.CreateBudgetPolicyParams{
		Name:           "phase3-export-budget",
		TargetType:     "key",
		TargetID:       key.ID,
		BudgetType:     "daily",
		LimitCurrency:  numericForTest(t, "1.00"),
		LimitTokens:    &limitTokens,
		ActionOnExceed: "block",
		IsActive:       true,
	})
	require.NoError(t, err)
	return phase3ExportSeed{keyHash: keyHash}
}
