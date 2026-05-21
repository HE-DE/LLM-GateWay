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
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/control/auth"
	"github.com/company/llm-gateway/internal/db"
	gatewaymw "github.com/company/llm-gateway/internal/gateway/middleware"
	keycrypto "github.com/company/llm-gateway/internal/pkg/crypto"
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

func TestPhase3ManagementUsersAndKeys(t *testing.T) {
	router, q, rawDB, _ := setupPhase3ManagementRouter(t)
	testutil.SeedUser(t, q.Queries, "root-phase3-management", "password123", "super_admin")
	token := loginSettingsIntegration(t, router, "root-phase3-management", "password123")

	alice := testutil.SeedUser(t, q.Queries, "phase3-alice", "password123", "admin", "user")
	bob := testutil.SeedUser(t, q.Queries, "phase3-bob", "password123", "user")

	listUsers := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/users?limit=1&offset=1", token, nil)
	require.Equal(t, http.StatusOK, listUsers.Code, listUsers.Body.String())
	var users []map[string]any
	require.NoError(t, json.Unmarshal(listUsers.Body.Bytes(), &users))
	require.Len(t, users, 1)
	assert.NotContains(t, listUsers.Body.String(), "password_hash")
	require.Contains(t, users[0], "roles")
	require.NotEmpty(t, users[0]["roles"])

	getAlice := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/users/"+repo.ToUUID(alice.ID).String(), token, nil)
	require.Equal(t, http.StatusOK, getAlice.Code, getAlice.Body.String())
	var aliceBody map[string]any
	require.NoError(t, json.Unmarshal(getAlice.Body.Bytes(), &aliceBody))
	assert.ElementsMatch(t, []any{"admin", "user"}, aliceBody["roles"])

	createKey := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/keys", token, gin.H{
		"user_id": repo.ToUUID(bob.ID).String(),
		"name":    "phase3-bob-key",
	})
	require.Equal(t, http.StatusCreated, createKey.Code, createKey.Body.String())
	var keyBody map[string]any
	require.NoError(t, json.Unmarshal(createKey.Body.Bytes(), &keyBody))
	keyID := keyBody["id"].(string)
	originalPlaintext := keyBody["key"].(string)
	require.NotEmpty(t, originalPlaintext)
	require.NotContains(t, createKey.Body.String(), "key_hash")

	parsedKeyID := uuid.MustParse(keyID)
	originalKey, err := q.GetKeyByID(context.Background(), repo.ToPgUUID(parsedKeyID))
	require.NoError(t, err)
	invalidator := rawDB.Invalidator()

	updatePermissions := performSettingsIntegrationJSON(router, http.MethodPut, "/api/admin/keys/"+keyID+"/permissions", token, gin.H{
		"rpm_limit":         7,
		"tpm_limit":         7000,
		"max_concurrent":    2,
		"max_output_tokens": 512,
		"allow_streaming":   false,
	})
	require.Equal(t, http.StatusOK, updatePermissions.Code, updatePermissions.Body.String())
	permission, err := q.GetKeyPermission(context.Background(), repo.ToPgUUID(parsedKeyID))
	require.NoError(t, err)
	assert.Equal(t, int32(7), permission.RpmLimit)
	assert.Equal(t, int32(7000), permission.TpmLimit)
	assert.Equal(t, int32(2), permission.MaxConcurrent)
	assert.Equal(t, int32(512), permission.MaxOutputTokens)
	assert.False(t, permission.AllowStreaming)
	assert.Contains(t, invalidator.deleted, gatewaymw.KeyAuthCacheKey(originalKey.KeyHash))

	invalidPermissions := performSettingsIntegrationJSON(router, http.MethodPut, "/api/admin/keys/"+keyID+"/permissions", token, gin.H{
		"rpm_limit":         0,
		"tpm_limit":         7000,
		"max_concurrent":    2,
		"max_output_tokens": 512,
		"allow_streaming":   false,
	})
	require.Equal(t, http.StatusBadRequest, invalidPermissions.Code, invalidPermissions.Body.String())
	permissionAfterInvalid, err := q.GetKeyPermission(context.Background(), repo.ToPgUUID(parsedKeyID))
	require.NoError(t, err)
	assert.Equal(t, permission.RpmLimit, permissionAfterInvalid.RpmLimit)

	modelID := seedPhase3ManagementModel(t, q, "phase3-management-model", true)
	disabledModelID := seedPhase3ManagementModel(t, q, "phase3-management-disabled-model", false)
	disabledModelUpdate := performSettingsIntegrationJSON(router, http.MethodPut, "/api/admin/keys/"+keyID+"/models", token, gin.H{
		"model_ids": []string{repo.ToUUID(disabledModelID).String()},
	})
	require.Equal(t, http.StatusBadRequest, disabledModelUpdate.Code, disabledModelUpdate.Body.String())

	updateModels := performSettingsIntegrationJSON(router, http.MethodPut, "/api/admin/keys/"+keyID+"/models", token, gin.H{
		"model_ids": []string{repo.ToUUID(modelID).String()},
	})
	require.Equal(t, http.StatusOK, updateModels.Code, updateModels.Body.String())
	explicitModels, err := q.ListExplicitAllowedModelsForKey(context.Background(), repo.ToPgUUID(parsedKeyID))
	require.NoError(t, err)
	require.Len(t, explicitModels, 1)
	assert.Equal(t, repo.ToUUID(modelID), repo.ToUUID(explicitModels[0]))
	assert.Contains(t, invalidator.deleted, gatewaymw.KeyAuthCacheKey(originalKey.KeyHash))

	replaceWithEmptyModels := performSettingsIntegrationJSON(router, http.MethodPut, "/api/admin/keys/"+keyID+"/models", token, gin.H{
		"model_ids": []string{},
	})
	require.Equal(t, http.StatusOK, replaceWithEmptyModels.Code, replaceWithEmptyModels.Body.String())
	explicitModels, err = q.ListExplicitAllowedModelsForKey(context.Background(), repo.ToPgUUID(parsedKeyID))
	require.NoError(t, err)
	assert.Empty(t, explicitModels)

	updateModels = performSettingsIntegrationJSON(router, http.MethodPut, "/api/admin/keys/"+keyID+"/models", token, gin.H{
		"model_ids": []string{repo.ToUUID(modelID).String()},
	})
	require.Equal(t, http.StatusOK, updateModels.Code, updateModels.Body.String())

	listKeys := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/keys", token, nil)
	require.Equal(t, http.StatusOK, listKeys.Code, listKeys.Body.String())
	assert.False(t, bytes.Contains(listKeys.Body.Bytes(), []byte(originalPlaintext)), "key list exposed original plaintext key")
	assert.False(t, bytes.Contains(listKeys.Body.Bytes(), []byte(originalKey.KeyHash)), "key list exposed original key hash")
	assert.NotContains(t, listKeys.Body.String(), "key_hash")

	rotateKey := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/keys/"+keyID+"/rotate", token, gin.H{
		"name": "phase3-bob-key-rotated-custom",
	})
	require.Equal(t, http.StatusCreated, rotateKey.Code, rotateKey.Body.String())
	var rotatedBody map[string]any
	require.NoError(t, json.Unmarshal(rotateKey.Body.Bytes(), &rotatedBody))
	rotatedPlaintext := rotatedBody["key"].(string)
	require.NotEmpty(t, rotatedPlaintext)
	assert.False(t, rotatedPlaintext == originalPlaintext, "rotated key reused original plaintext key")
	assert.NotContains(t, rotateKey.Body.String(), "key_hash")

	oldKey, err := q.GetKeyByID(context.Background(), repo.ToPgUUID(parsedKeyID))
	require.NoError(t, err)
	assert.Equal(t, "revoked", oldKey.Status)
	assert.Contains(t, invalidator.deleted, gatewaymw.KeyAuthCacheKey(originalKey.KeyHash))

	newKeyID := uuid.MustParse(rotatedBody["id"].(string))
	newKey, err := q.GetKeyByID(context.Background(), repo.ToPgUUID(newKeyID))
	require.NoError(t, err)
	assert.Equal(t, keycrypto.HashKey(rotatedPlaintext), newKey.KeyHash)
	assert.Equal(t, "active", newKey.Status)
	assert.Equal(t, "phase3-bob-key-rotated-custom", newKey.Name)
	newPermission, err := q.GetKeyPermission(context.Background(), repo.ToPgUUID(newKeyID))
	require.NoError(t, err)
	assert.Equal(t, permission.RpmLimit, newPermission.RpmLimit)
	assert.Equal(t, permission.TpmLimit, newPermission.TpmLimit)
	assert.Equal(t, permission.MaxConcurrent, newPermission.MaxConcurrent)
	assert.Equal(t, permission.MaxOutputTokens, newPermission.MaxOutputTokens)
	assert.Equal(t, permission.AllowStreaming, newPermission.AllowStreaming)
	newExplicitModels, err := q.ListExplicitAllowedModelsForKey(context.Background(), repo.ToPgUUID(newKeyID))
	require.NoError(t, err)
	require.Len(t, newExplicitModels, 1)
	assert.Equal(t, repo.ToUUID(modelID), repo.ToUUID(newExplicitModels[0]))

	listKeysAfterRotate := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/keys", token, nil)
	require.Equal(t, http.StatusOK, listKeysAfterRotate.Code, listKeysAfterRotate.Body.String())
	assert.False(t, bytes.Contains(listKeysAfterRotate.Body.Bytes(), []byte(rotatedPlaintext)), "key list exposed rotated plaintext key")
	assert.False(t, bytes.Contains(listKeysAfterRotate.Body.Bytes(), []byte(newKey.KeyHash)), "key list exposed rotated key hash")

	disableRotated := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/keys/"+newKeyID.String()+"/disable", token, nil)
	require.Equal(t, http.StatusOK, disableRotated.Code, disableRotated.Body.String())
	assert.Contains(t, invalidator.deleted, gatewaymw.KeyAuthCacheKey(newKey.KeyHash))
	revokeRotated := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/keys/"+newKeyID.String()+"/revoke", token, nil)
	require.Equal(t, http.StatusOK, revokeRotated.Code, revokeRotated.Body.String())
	assert.Contains(t, invalidator.deleted, gatewaymw.KeyAuthCacheKey(newKey.KeyHash))

	rotateInactive := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/keys/"+newKeyID.String()+"/rotate", token, gin.H{})
	require.Equal(t, http.StatusBadRequest, rotateInactive.Code, rotateInactive.Body.String())

	audit := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/audit", token, nil)
	require.Equal(t, http.StatusOK, audit.Code, audit.Body.String())
	for _, action := range []string{"key.permissions.update", "key.models.update", "key.rotate"} {
		assert.Contains(t, audit.Body.String(), action)
	}
}

func TestPhase3ManagementPreInvalidationFailurePreventsMutation(t *testing.T) {
	router, q, rawDB, _ := setupPhase3ManagementRouter(t)
	testutil.SeedUser(t, q.Queries, "root-phase3-cache", "password123", "super_admin")
	token := loginSettingsIntegration(t, router, "root-phase3-cache", "password123")
	user := testutil.SeedUser(t, q.Queries, "phase3-cache-user", "password123", "user")

	createKey := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/keys", token, gin.H{
		"user_id": repo.ToUUID(user.ID).String(),
		"name":    "phase3-cache-key",
	})
	require.Equal(t, http.StatusCreated, createKey.Code, createKey.Body.String())
	var keyBody map[string]any
	require.NoError(t, json.Unmarshal(createKey.Body.Bytes(), &keyBody))
	keyID := keyBody["id"].(string)
	parsedKeyID := uuid.MustParse(keyID)
	modelID := seedPhase3ManagementModel(t, q, "phase3-cache-model", true)
	require.NoError(t, q.AddKeyAllowedModel(context.Background(), db.AddKeyAllowedModelParams{
		KeyID:   repo.ToPgUUID(parsedKeyID),
		ModelID: modelID,
	}))
	permissionBefore, err := q.GetKeyPermission(context.Background(), repo.ToPgUUID(parsedKeyID))
	require.NoError(t, err)

	rawDB.Invalidator().Fail()

	updatePermissions := performSettingsIntegrationJSON(router, http.MethodPut, "/api/admin/keys/"+keyID+"/permissions", token, gin.H{
		"rpm_limit":         3,
		"tpm_limit":         3000,
		"max_concurrent":    1,
		"max_output_tokens": 128,
		"allow_streaming":   false,
	})
	require.Equal(t, http.StatusServiceUnavailable, updatePermissions.Code, updatePermissions.Body.String())
	permissionAfter, err := q.GetKeyPermission(context.Background(), repo.ToPgUUID(parsedKeyID))
	require.NoError(t, err)
	assert.Equal(t, permissionBefore.RpmLimit, permissionAfter.RpmLimit)
	assert.Equal(t, permissionBefore.AllowStreaming, permissionAfter.AllowStreaming)

	updateModels := performSettingsIntegrationJSON(router, http.MethodPut, "/api/admin/keys/"+keyID+"/models", token, gin.H{
		"model_ids": []string{},
	})
	require.Equal(t, http.StatusServiceUnavailable, updateModels.Code, updateModels.Body.String())
	modelsAfter, err := q.ListExplicitAllowedModelsForKey(context.Background(), repo.ToPgUUID(parsedKeyID))
	require.NoError(t, err)
	require.Len(t, modelsAfter, 1)
	assert.Equal(t, repo.ToUUID(modelID), repo.ToUUID(modelsAfter[0]))

	disableKey := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/keys/"+keyID+"/disable", token, nil)
	require.Equal(t, http.StatusServiceUnavailable, disableKey.Code, disableKey.Body.String())
	keyAfterDisable, err := q.GetKeyByID(context.Background(), repo.ToPgUUID(parsedKeyID))
	require.NoError(t, err)
	assert.Equal(t, "active", keyAfterDisable.Status)

	rotateKey := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/keys/"+keyID+"/rotate", token, gin.H{})
	require.Equal(t, http.StatusServiceUnavailable, rotateKey.Code, rotateKey.Body.String())
	keyAfterRotate, err := q.GetKeyByID(context.Background(), repo.ToPgUUID(parsedKeyID))
	require.NoError(t, err)
	assert.Equal(t, "active", keyAfterRotate.Status)
	keys, err := q.ListKeysByUser(context.Background(), db.ListKeysByUserParams{
		UserID: user.ID,
		Limit:  10,
		Offset: 0,
	})
	require.NoError(t, err)
	require.Len(t, keys, 1)
}

type settingsIntegrationDB interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

type phase3ManagementDB struct {
	settingsIntegrationDB
	invalidator *fakeKeyCacheInvalidator
}

func (db phase3ManagementDB) Invalidator() *fakeKeyCacheInvalidator {
	return db.invalidator
}

func setupPhase3ManagementRouter(t *testing.T) (*gin.Engine, *repo.Queries, phase3ManagementDB, *auth.JWTManager) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	containers := testutil.StartContainers(t)
	testutil.RunMigrations(t, containers.Pool)

	q := repo.New(containers.Pool)
	jwtMgr := auth.NewJWTManager("test-secret", time.Hour)
	authHandler := NewAuthHandler(q, jwtMgr, NewRedisLoginLimiter(containers.Redis, 5, 15*time.Minute))
	userHandler := NewUserHandler(q)
	roleHandler := NewRoleHandler(q)
	invalidator := &fakeKeyCacheInvalidator{}
	keyHandler := NewKeyHandler(q, invalidator)
	auditHandler := NewAuditHandler(q)

	router := gin.New()
	router.POST("/api/admin/login", authHandler.Login)
	admin := router.Group("/api/admin")
	admin.Use(auth.AuthMiddleware(jwtMgr))
	{
		admin.GET("/users", auth.RequireRoles("super_admin", "admin"), userHandler.List)
		admin.GET("/users/:id", auth.RequireRoles("super_admin", "admin"), userHandler.Get)
		admin.PUT("/users/:id/roles", auth.RequireRoles("super_admin"), roleHandler.ReplaceUserRoles)
		admin.POST("/keys", auth.RequireRoles("super_admin", "admin"), keyHandler.Create)
		admin.GET("/keys", auth.RequireRoles("super_admin", "admin"), keyHandler.List)
		admin.PUT("/keys/:id/permissions", auth.RequireRoles("super_admin", "admin"), keyHandler.UpdatePermissions)
		admin.PUT("/keys/:id/models", auth.RequireRoles("super_admin", "admin"), keyHandler.UpdateModels)
		admin.POST("/keys/:id/rotate", auth.RequireRoles("super_admin", "admin"), keyHandler.Rotate)
		admin.POST("/keys/:id/disable", auth.RequireRoles("super_admin", "admin"), keyHandler.Disable)
		admin.POST("/keys/:id/revoke", auth.RequireRoles("super_admin", "admin"), keyHandler.Revoke)
		admin.GET("/audit", auth.RequireRoles("super_admin", "admin"), auditHandler.List)
	}

	return router, q, phase3ManagementDB{settingsIntegrationDB: containers.Pool, invalidator: invalidator}, jwtMgr
}

func seedPhase3ManagementModel(t *testing.T, q *repo.Queries, platformName string, enabled bool) pgtype.UUID {
	t.Helper()
	provider, err := q.CreateProvider(context.Background(), db.CreateProviderParams{
		Name:            platformName + "-provider",
		ProviderType:    "deepseek",
		BaseUrl:         "https://deepseek.example",
		ApiKeyEncrypted: "placeholder",
		IsEnabled:       true,
		CircuitState:    "closed",
	})
	require.NoError(t, err)
	model, err := q.CreateModel(context.Background(), db.CreateModelParams{
		ProviderID:       provider.ID,
		PlatformName:     platformName,
		UpstreamName:     "deepseek-chat",
		IsEnabled:        enabled,
		MaxContextTokens: 4096,
		MaxOutputTokens:  1024,
	})
	require.NoError(t, err)
	return model.ID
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
