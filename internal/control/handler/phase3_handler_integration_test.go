//go:build integration

package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/control/auth"
	"github.com/company/llm-gateway/internal/repo"
	"github.com/company/llm-gateway/internal/testutil"
)

func TestSettingsHandlers(t *testing.T) {
	router, q, rawDB, jwtMgr := setupSettingsIntegrationRouter(t)
	root := testutil.SeedUser(t, q.Queries, "root-settings", "password123", "super_admin")
	testutil.SeedUser(t, q.Queries, "settings-admin", "password123", "admin")
	token := loginSettingsIntegration(t, router, "root-settings", "password123")
	adminToken := loginSettingsIntegration(t, router, "settings-admin", "password123")

	list := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/settings", token, nil)
	require.Equal(t, http.StatusOK, list.Code, list.Body.String())
	assert.Contains(t, list.Body.String(), "export.max_rows")

	adminList := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/settings", adminToken, nil)
	require.Equal(t, http.StatusOK, adminList.Code, adminList.Body.String())

	var settings []map[string]any
	require.NoError(t, json.Unmarshal(list.Body.Bytes(), &settings))
	var exportMaxRows map[string]any
	for _, setting := range settings {
		if setting["config_key"] == "export.max_rows" {
			exportMaxRows = setting
			break
		}
	}
	require.NotNil(t, exportMaxRows)
	expectedVersion := int32(exportMaxRows["version"].(float64))

	update := performSettingsIntegrationJSON(router, http.MethodPut, "/api/admin/settings/export.max_rows", token, gin.H{
		"config_value":     200000,
		"expected_version": expectedVersion,
		"reason":           "increase export limit",
	})
	require.Equal(t, http.StatusOK, update.Code, update.Body.String())
	var updated map[string]any
	require.NoError(t, json.Unmarshal(update.Body.Bytes(), &updated))
	assert.Equal(t, float64(expectedVersion+1), updated["version"])

	stale := performSettingsIntegrationJSON(router, http.MethodPut, "/api/admin/settings/export.max_rows", token, gin.H{
		"config_value":     300000,
		"expected_version": expectedVersion,
		"reason":           "stale update",
	})
	require.Equal(t, http.StatusConflict, stale.Code, stale.Body.String())
	assert.Contains(t, stale.Body.String(), "setting_version_conflict")

	missingReason := performSettingsIntegrationJSON(router, http.MethodPut, "/api/admin/settings/export.max_rows", token, gin.H{
		"config_value":     300000,
		"expected_version": expectedVersion + 1,
	})
	require.Equal(t, http.StatusBadRequest, missingReason.Code, missingReason.Body.String())

	adminUpdate := performSettingsIntegrationJSON(router, http.MethodPut, "/api/admin/settings/export.max_rows", adminToken, gin.H{
		"config_value":     300000,
		"expected_version": expectedVersion + 1,
		"reason":           "admin update should be forbidden",
	})
	require.Equal(t, http.StatusForbidden, adminUpdate.Code, adminUpdate.Body.String())

	var changeCount int
	err := rawDB.QueryRow(context.Background(), `SELECT count(*) FROM config_changes WHERE config_key = 'export.max_rows' AND old_value = '100000' AND new_value = '200000' AND reason = 'increase export limit' AND actor_id = $1`, root.ID).Scan(&changeCount)
	require.NoError(t, err)
	assert.Equal(t, 1, changeCount)

	var auditCount int
	err = rawDB.QueryRow(context.Background(), `SELECT count(*) FROM audit_logs WHERE action = 'setting.update' AND target_type = 'system_setting' AND actor_id = $1`, root.ID).Scan(&auditCount)
	require.NoError(t, err)
	assert.Equal(t, 1, auditCount)

	var updatedByCount int
	err = rawDB.QueryRow(context.Background(), `SELECT count(*) FROM system_settings WHERE config_key = 'export.max_rows' AND updated_by = $1`, root.ID).Scan(&updatedByCount)
	require.NoError(t, err)
	assert.Equal(t, 1, updatedByCount)

	var auditDetail []byte
	err = rawDB.QueryRow(context.Background(), `SELECT detail FROM audit_logs WHERE action = 'setting.update' AND target_type = 'system_setting' AND actor_id = $1`, root.ID).Scan(&auditDetail)
	require.NoError(t, err)
	var detail map[string]any
	require.NoError(t, json.Unmarshal(auditDetail, &detail))
	assert.Equal(t, "export.max_rows", detail["config_key"])
	assert.Equal(t, "100000", detail["old_value"])
	assert.Equal(t, "200000", detail["new_value"])
	assert.Equal(t, "increase export limit", detail["reason"])
	assert.Equal(t, float64(expectedVersion), detail["expected_version"])
	assert.Equal(t, float64(expectedVersion+1), detail["version"])

	claims, err := jwtMgr.Validate(token)
	require.NoError(t, err)
	assert.Contains(t, claims.Roles, "super_admin")
}

type settingsIntegrationDB interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func setupSettingsIntegrationRouter(t *testing.T) (*gin.Engine, *repo.Queries, settingsIntegrationDB, *auth.JWTManager) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	containers := testutil.StartContainers(t)
	testutil.RunMigrations(t, containers.Pool)

	q := repo.New(containers.Pool)
	jwtMgr := auth.NewJWTManager("test-secret", time.Hour)
	authHandler := NewAuthHandler(q, jwtMgr, NewRedisLoginLimiter(containers.Redis, 5, 15*time.Minute))
	settingsHandler := NewSettingsHandler(q)

	router := gin.New()
	router.POST("/api/admin/login", authHandler.Login)
	admin := router.Group("/api/admin")
	admin.Use(auth.AuthMiddleware(jwtMgr))
	{
		admin.GET("/settings", auth.RequireRoles("super_admin", "admin"), settingsHandler.List)
		admin.PUT("/settings/:key", auth.RequireRoles("super_admin"), settingsHandler.Update)
	}

	return router, q, containers.Pool, jwtMgr
}

func loginSettingsIntegration(t *testing.T, router http.Handler, username, password string) string {
	t.Helper()
	w := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/login", "", gin.H{
		"username": username,
		"password": password,
	})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body LoginResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.NotEmpty(t, body.Token)
	return body.Token
}

func performSettingsIntegrationJSON(router http.Handler, method, path string, token string, body any) *httptest.ResponseRecorder {
	var reqBody bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&reqBody).Encode(body)
	}
	req := httptest.NewRequest(method, path, &reqBody)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}
