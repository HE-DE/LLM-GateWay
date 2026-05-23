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
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/control/auth"
	controlmw "github.com/company/llm-gateway/internal/control/middleware"
	"github.com/company/llm-gateway/internal/db"
	gatewaymw "github.com/company/llm-gateway/internal/gateway/middleware"
	gatewayratelimit "github.com/company/llm-gateway/internal/gateway/ratelimit"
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

	apiUser := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/users", token, gin.H{
		"username":     "phase3-api-user",
		"email":        "phase3-api-user@example.com",
		"password":     "password123",
		"display_name": "Phase3 API User",
	})
	require.Equal(t, http.StatusCreated, apiUser.Code, apiUser.Body.String())
	require.NotContains(t, apiUser.Body.String(), "password")
	require.NotContains(t, apiUser.Body.String(), "password_hash")
	var apiUserBody map[string]any
	require.NoError(t, json.Unmarshal(apiUser.Body.Bytes(), &apiUserBody))
	assert.Equal(t, "phase3-api-user", apiUserBody["username"])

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
	var listedKeys []map[string]any
	require.NoError(t, json.Unmarshal(listKeys.Body.Bytes(), &listedKeys))
	var listedOriginal map[string]any
	for _, item := range listedKeys {
		if item["id"] == keyID {
			listedOriginal = item
			break
		}
	}
	require.NotNil(t, listedOriginal)
	permissions := listedOriginal["permissions"].(map[string]any)
	assert.Equal(t, float64(7), permissions["rpm_limit"])
	assert.Equal(t, float64(7000), permissions["tpm_limit"])
	assert.Equal(t, false, permissions["allow_streaming"])
	assert.Equal(t, []any{repo.ToUUID(modelID).String()}, listedOriginal["model_ids"])
	assert.Equal(t, false, listedOriginal["allows_all_enabled_models"])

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
	for _, action := range []string{"user.create", "key.permissions.update", "key.models.update", "key.rotate"} {
		assert.Contains(t, audit.Body.String(), action)
	}
}

func TestPhase3ManagementProviderModelPriceBudgetAPIs(t *testing.T) {
	router, q, rawDB, _ := setupPhase3ManagementRouter(t)
	testutil.SeedUser(t, q.Queries, "root-phase3-management-apis", "password123", "super_admin")
	token := loginSettingsIntegration(t, router, "root-phase3-management-apis", "password123")
	secretCodec := keycrypto.NewSecretCodec("test-secret-material")

	provider := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/providers", token, gin.H{
		"name":              "phase3-provider",
		"provider_type":     "deepseek",
		"base_url":          "https://deepseek.example",
		"api_key_encrypted": "encrypted-provider-secret",
		"is_enabled":        true,
		"circuit_state":     "closed",
	})
	require.Equal(t, http.StatusCreated, provider.Code, provider.Body.String())
	require.NotContains(t, provider.Body.String(), "api_key_encrypted")
	require.NotContains(t, provider.Body.String(), "encrypted-provider-secret")
	var providerBody map[string]any
	require.NoError(t, json.Unmarshal(provider.Body.Bytes(), &providerBody))
	assert.Equal(t, true, providerBody["has_api_key"])
	providerID := providerBody["id"].(string)

	updateProvider := performSettingsIntegrationJSON(router, http.MethodPut, "/api/admin/providers/"+providerID, token, gin.H{
		"name":          "phase3-provider-renamed",
		"provider_type": "deepseek",
		"base_url":      "https://deepseek-renamed.example",
		"is_enabled":    false,
		"circuit_state": "open",
	})
	require.Equal(t, http.StatusOK, updateProvider.Code, updateProvider.Body.String())
	require.NotContains(t, updateProvider.Body.String(), "api_key_encrypted")
	require.NotContains(t, updateProvider.Body.String(), "encrypted-provider-secret")
	storedProvider, err := q.GetProviderByID(context.Background(), repo.ToPgUUID(uuid.MustParse(providerID)))
	require.NoError(t, err)
	assert.NotEqual(t, "encrypted-provider-secret", storedProvider.ApiKeyEncrypted)
	assert.NotContains(t, storedProvider.ApiKeyEncrypted, "encrypted-provider-secret")
	decryptedProviderSecret, err := secretCodec.Decrypt(storedProvider.ApiKeyEncrypted)
	require.NoError(t, err)
	assert.Equal(t, "encrypted-provider-secret", decryptedProviderSecret)

	updateProviderEmptySecret := performSettingsIntegrationJSON(router, http.MethodPut, "/api/admin/providers/"+providerID, token, gin.H{
		"name":              "phase3-provider-empty-secret",
		"provider_type":     "deepseek",
		"base_url":          "https://deepseek-renamed.example",
		"api_key_encrypted": "",
		"is_enabled":        false,
		"circuit_state":     "open",
	})
	require.Equal(t, http.StatusOK, updateProviderEmptySecret.Code, updateProviderEmptySecret.Body.String())
	storedProvider, err = q.GetProviderByID(context.Background(), repo.ToPgUUID(uuid.MustParse(providerID)))
	require.NoError(t, err)
	decryptedProviderSecret, err = secretCodec.Decrypt(storedProvider.ApiKeyEncrypted)
	require.NoError(t, err)
	assert.Equal(t, "encrypted-provider-secret", decryptedProviderSecret)

	listProviders := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/providers", token, nil)
	require.Equal(t, http.StatusOK, listProviders.Code, listProviders.Body.String())
	require.NotContains(t, listProviders.Body.String(), "api_key_encrypted")
	require.NotContains(t, listProviders.Body.String(), "encrypted-provider-secret")

	enabledModel := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/models", token, gin.H{
		"provider_id":        providerID,
		"platform_name":      "phase3-enabled-model",
		"upstream_name":      "deepseek-chat",
		"is_enabled":         true,
		"max_context_tokens": 4096,
		"max_output_tokens":  1024,
	})
	require.Equal(t, http.StatusCreated, enabledModel.Code, enabledModel.Body.String())
	var enabledModelBody map[string]any
	require.NoError(t, json.Unmarshal(enabledModel.Body.Bytes(), &enabledModelBody))
	modelID := enabledModelBody["id"].(string)

	disabledModel := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/models", token, gin.H{
		"provider_id":        providerID,
		"platform_name":      "phase3-disabled-model-api",
		"upstream_name":      "deepseek-chat",
		"is_enabled":         false,
		"max_context_tokens": 4096,
		"max_output_tokens":  1024,
	})
	require.Equal(t, http.StatusCreated, disabledModel.Code, disabledModel.Body.String())

	listDisabledModels := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/models?enabled=false", token, nil)
	require.Equal(t, http.StatusOK, listDisabledModels.Code, listDisabledModels.Body.String())
	assert.Contains(t, listDisabledModels.Body.String(), "phase3-disabled-model-api")
	assert.NotContains(t, listDisabledModels.Body.String(), "phase3-enabled-model")

	listAllModels := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/models?enabled=all", token, nil)
	require.Equal(t, http.StatusOK, listAllModels.Code, listAllModels.Body.String())
	assert.Contains(t, listAllModels.Body.String(), "phase3-enabled-model")
	assert.Contains(t, listAllModels.Body.String(), "phase3-disabled-model-api")

	invalidPrice := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/prices", token, gin.H{
		"model_id":            modelID,
		"input_price_per_1k":  "invalid",
		"output_price_per_1k": "0.002",
		"currency":            "CNY",
		"effective_from":      "2026-05-20T00:00:00Z",
		"version":             1,
	})
	require.Equal(t, http.StatusBadRequest, invalidPrice.Code, invalidPrice.Body.String())

	negativePrice := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/prices", token, gin.H{
		"model_id":            modelID,
		"input_price_per_1k":  "-0.001",
		"output_price_per_1k": "0.002",
		"currency":            "CNY",
		"effective_from":      "2026-05-20T00:00:00Z",
		"version":             1,
	})
	require.Equal(t, http.StatusBadRequest, negativePrice.Code, negativePrice.Body.String())

	firstPrice := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/prices", token, gin.H{
		"model_id":            modelID,
		"input_price_per_1k":  "0.001",
		"output_price_per_1k": "0.002",
		"currency":            "CNY",
		"effective_from":      "2026-05-21T00:00:00Z",
		"version":             1,
	})
	require.Equal(t, http.StatusCreated, firstPrice.Code, firstPrice.Body.String())
	var firstPriceBody map[string]any
	require.NoError(t, json.Unmarshal(firstPrice.Body.Bytes(), &firstPriceBody))
	firstPriceID := uuid.MustParse(firstPriceBody["id"].(string))
	assert.Contains(t, firstPriceBody, "cache_miss_price_per_1k")
	assert.Equal(t, "2026-05-21T00:00:00Z", firstPriceBody["effective_from"])
	assert.Nil(t, firstPriceBody["effective_until"])

	secondPrice := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/prices", token, gin.H{
		"model_id":            modelID,
		"input_price_per_1k":  "0.003",
		"output_price_per_1k": "0.004",
		"currency":            "CNY",
		"effective_from":      "2026-06-01T00:00:00Z",
		"version":             2,
		"close_previous":      true,
	})
	require.Equal(t, http.StatusCreated, secondPrice.Code, secondPrice.Body.String())
	var closedUntil time.Time
	err = rawDB.QueryRow(context.Background(), `SELECT effective_until FROM model_prices WHERE id = $1`, repo.ToPgUUID(firstPriceID)).Scan(&closedUntil)
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), closedUntil.UTC())

	overlappingPrice := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/prices", token, gin.H{
		"model_id":            modelID,
		"input_price_per_1k":  "0.005",
		"output_price_per_1k": "0.006",
		"currency":            "CNY",
		"effective_from":      "2026-05-25T00:00:00Z",
		"effective_until":     "2026-06-10T00:00:00Z",
		"version":             3,
		"close_previous":      true,
	})
	require.Equal(t, http.StatusBadRequest, overlappingPrice.Code, overlappingPrice.Body.String())

	listModelPrices := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/prices?model_id="+modelID, token, nil)
	require.Equal(t, http.StatusOK, listModelPrices.Code, listModelPrices.Body.String())
	assert.Contains(t, listModelPrices.Body.String(), modelID)
	assert.Contains(t, listModelPrices.Body.String(), "effective_from")
	assert.Contains(t, listModelPrices.Body.String(), "effective_until")

	invalidBudgetCurrency := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/budgets", token, gin.H{
		"name":             "phase3-invalid-budget-currency",
		"target_type":      "global",
		"budget_type":      "daily",
		"limit_currency":   "invalid",
		"action_on_exceed": "block",
		"is_active":        true,
	})
	require.Equal(t, http.StatusBadRequest, invalidBudgetCurrency.Code, invalidBudgetCurrency.Body.String())

	negativeBudgetCurrency := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/budgets", token, gin.H{
		"name":             "phase3-negative-budget-currency",
		"target_type":      "global",
		"budget_type":      "daily",
		"limit_currency":   "-1",
		"action_on_exceed": "block",
		"is_active":        true,
	})
	require.Equal(t, http.StatusBadRequest, negativeBudgetCurrency.Code, negativeBudgetCurrency.Body.String())

	globalBudget := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/budgets", token, gin.H{
		"name":             "phase3-global-budget",
		"target_type":      "global",
		"budget_type":      "daily",
		"limit_currency":   "10.50",
		"action_on_exceed": "block",
		"is_active":        true,
	})
	require.Equal(t, http.StatusCreated, globalBudget.Code, globalBudget.Body.String())
	var globalBudgetBody map[string]any
	require.NoError(t, json.Unmarshal(globalBudget.Body.Bytes(), &globalBudgetBody))
	assert.Nil(t, globalBudgetBody["target_id"])
	assert.Contains(t, globalBudgetBody, "limit_currency")

	limitTokens := int64(1000)
	budget := performSettingsIntegrationJSON(router, http.MethodPost, "/api/admin/budgets", token, gin.H{
		"name":             "phase3-model-budget",
		"target_type":      "model",
		"target_id":        modelID,
		"budget_type":      "daily",
		"limit_tokens":     limitTokens,
		"action_on_exceed": "block",
		"is_active":        true,
	})
	require.Equal(t, http.StatusCreated, budget.Code, budget.Body.String())
	var budgetBody map[string]any
	require.NoError(t, json.Unmarshal(budget.Body.Bytes(), &budgetBody))
	budgetID := budgetBody["id"].(string)

	updateBudget := performSettingsIntegrationJSON(router, http.MethodPut, "/api/admin/budgets/"+budgetID, token, gin.H{
		"is_active":    false,
		"limit_tokens": int64(2000),
	})
	require.Equal(t, http.StatusOK, updateBudget.Code, updateBudget.Body.String())
	var storedLimitTokens int64
	var storedBudgetActive bool
	err = rawDB.QueryRow(context.Background(), `SELECT limit_tokens, is_active FROM budget_policies WHERE id = $1`, repo.ToPgUUID(uuid.MustParse(budgetID))).Scan(&storedLimitTokens, &storedBudgetActive)
	require.NoError(t, err)
	assert.Equal(t, int64(1000), storedLimitTokens)
	assert.False(t, storedBudgetActive)

	updateMissingBudget := performSettingsIntegrationJSON(router, http.MethodPut, "/api/admin/budgets/"+uuid.NewString(), token, gin.H{
		"is_active": false,
	})
	require.Equal(t, http.StatusNotFound, updateMissingBudget.Code, updateMissingBudget.Body.String())

	filterBudgets := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/budgets?target_type=model&target_id="+modelID+"&is_active=false", token, nil)
	require.Equal(t, http.StatusOK, filterBudgets.Code, filterBudgets.Body.String())
	assert.Contains(t, filterBudgets.Body.String(), "phase3-model-budget")

	assertAuditActions(t, rawDB, []string{
		"provider.create",
		"provider.update",
		"model.create",
		"price.create",
		"budget.create",
		"budget.update",
	})
}

func TestPhase3ManagementModelUpdatePlatformNameAndDelete(t *testing.T) {
	router, q, rawDB, _ := setupPhase3ManagementRouter(t)
	testutil.SeedUser(t, q.Queries, "root-phase3-model-edit", "password123", "super_admin")
	token := loginSettingsIntegration(t, router, "root-phase3-model-edit", "password123")

	provider, err := q.CreateProvider(context.Background(), db.CreateProviderParams{
		Name:            "phase3-model-edit-provider",
		ProviderType:    "deepseek",
		BaseUrl:         "https://deepseek.example",
		ApiKeyEncrypted: "placeholder",
		IsEnabled:       true,
		CircuitState:    "closed",
	})
	require.NoError(t, err)
	model, err := q.CreateModel(context.Background(), db.CreateModelParams{
		ProviderID:       provider.ID,
		PlatformName:     "phase3-model-before",
		UpstreamName:     "deepseek-chat",
		IsEnabled:        true,
		MaxContextTokens: 4096,
		MaxOutputTokens:  1024,
	})
	require.NoError(t, err)
	modelID := repo.ToUUID(model.ID).String()

	updateModel := performSettingsIntegrationJSON(router, http.MethodPut, "/api/admin/models/"+modelID, token, gin.H{
		"provider_id":        repo.ToUUID(provider.ID).String(),
		"platform_name":      "phase3-model-after",
		"upstream_name":      "deepseek-reasoner",
		"is_enabled":         true,
		"max_context_tokens": 8192,
		"max_output_tokens":  2048,
	})
	require.Equal(t, http.StatusOK, updateModel.Code, updateModel.Body.String())
	assert.Contains(t, updateModel.Body.String(), "phase3-model-after")
	storedModel, err := q.GetModelByID(context.Background(), model.ID)
	require.NoError(t, err)
	assert.Equal(t, "phase3-model-after", storedModel.PlatformName)
	assert.Equal(t, "deepseek-reasoner", storedModel.UpstreamName)

	deleteModel := performSettingsIntegrationJSON(router, http.MethodDelete, "/api/admin/models/"+modelID, token, nil)
	require.Equal(t, http.StatusNoContent, deleteModel.Code, deleteModel.Body.String())
	_, err = q.GetModelByID(context.Background(), model.ID)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	assertAuditActions(t, rawDB, []string{"model.update", "model.delete"})
}

func TestPhase3ManagementDeleteModelInUseReturnsConflict(t *testing.T) {
	router, q, _, _ := setupPhase3ManagementRouter(t)
	testutil.SeedUser(t, q.Queries, "root-phase3-model-delete-conflict", "password123", "super_admin")
	token := loginSettingsIntegration(t, router, "root-phase3-model-delete-conflict", "password123")
	user := testutil.SeedUser(t, q.Queries, "phase3-model-delete-conflict-user", "password123", "user")

	provider, err := q.CreateProvider(context.Background(), db.CreateProviderParams{
		Name:            "phase3-model-delete-conflict-provider",
		ProviderType:    "deepseek",
		BaseUrl:         "https://deepseek.example",
		ApiKeyEncrypted: "placeholder",
		IsEnabled:       true,
		CircuitState:    "closed",
	})
	require.NoError(t, err)
	model, err := q.CreateModel(context.Background(), db.CreateModelParams{
		ProviderID:       provider.ID,
		PlatformName:     "phase3-model-delete-conflict",
		UpstreamName:     "deepseek-chat",
		IsEnabled:        true,
		MaxContextTokens: 4096,
		MaxOutputTokens:  1024,
	})
	require.NoError(t, err)
	key, err := q.CreateKey(context.Background(), db.CreateKeyParams{
		UserID:    user.ID,
		KeyHash:   "phase3-model-delete-conflict-key-hash",
		KeyPrefix: "sk-test",
		Name:      "phase3-model-delete-conflict-key",
		Status:    "active",
		ExpiresAt: pgtype.Timestamptz{},
	})
	require.NoError(t, err)
	_, err = q.InsertGatewayRequestLog(context.Background(), db.InsertGatewayRequestLogParams{
		RequestID:  "phase3-model-delete-conflict-request",
		UserID:     user.ID,
		KeyID:      key.ID,
		ProviderID: provider.ID,
		ModelID:    model.ID,
		Status:     "rejected",
		ErrorCode:  "test",
		HttpStatus: 403,
	})
	require.NoError(t, err)

	deleteModel := performSettingsIntegrationJSON(router, http.MethodDelete, "/api/admin/models/"+repo.ToUUID(model.ID).String(), token, nil)
	require.Equal(t, http.StatusConflict, deleteModel.Code, deleteModel.Body.String())
	assert.Contains(t, deleteModel.Body.String(), "model_in_use")
	_, err = q.GetModelByID(context.Background(), model.ID)
	require.NoError(t, err)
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

func TestPhase3AdminRateLimitUsesRealRedisWithoutGatewayPrefix(t *testing.T) {
	limits := phase3ManagementRouterLimits{AdminPerMinute: 2}
	router, q, rawDB, _ := setupPhase3ManagementRouterWithLimits(t, limits)
	user := testutil.SeedUser(t, q.Queries, "root-phase3-rate-limit", "password123", "super_admin")
	_, err := rawDB.Exec(context.Background(), `UPDATE system_settings SET config_value = '2'::jsonb WHERE config_key = 'admin.rate_limit_per_minute'`)
	require.NoError(t, err)
	token := loginSettingsIntegration(t, router, "root-phase3-rate-limit", "password123")

	first := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/users", token, nil)
	require.Equal(t, http.StatusOK, first.Code, first.Body.String())
	second := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/users", token, nil)
	require.Equal(t, http.StatusOK, second.Code, second.Body.String())
	limited := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/users", token, nil)
	require.Equal(t, http.StatusTooManyRequests, limited.Code, limited.Body.String())
	assert.JSONEq(t, `{"error":"admin_rate_limited"}`, limited.Body.String())

	adminPattern := "admin:ratelimit:user:" + repo.ToUUID(user.ID).String() + ":*"
	adminKeys, err := rawDB.RedisKeys(context.Background(), adminPattern)
	require.NoError(t, err)
	require.Len(t, adminKeys, 1)

	gatewayKeyID := "phase3-rate-limit-key"
	gatewayAllowed, err := rawDB.AllowGatewayRPM(context.Background(), gatewayKeyID, 1)
	require.NoError(t, err)
	assert.True(t, gatewayAllowed)
	gatewayAllowed, err = rawDB.AllowGatewayRPM(context.Background(), gatewayKeyID, 1)
	require.NoError(t, err)
	assert.False(t, gatewayAllowed)

	gatewayKeys, err := rawDB.RedisKeys(context.Background(), "ratelimit:key:"+gatewayKeyID+":*")
	require.NoError(t, err)
	require.Len(t, gatewayKeys, 1)
	assert.NotEqual(t, adminKeys[0], gatewayKeys[0])
}

func TestPhase3RuntimeSettingsAffectAdminRateLimitAndNewLoginTokens(t *testing.T) {
	limits := phase3ManagementRouterLimits{AdminPerMinute: 5, SessionTimeout: time.Hour}
	router, q, rawDB, jwtMgr := setupPhase3ManagementRouterWithLimits(t, limits)
	user := testutil.SeedUser(t, q.Queries, "root-phase3-runtime-settings", "password123", "super_admin")
	_, err := rawDB.Exec(context.Background(), `UPDATE system_settings SET config_value = '1'::jsonb WHERE config_key = 'admin.rate_limit_per_minute'`)
	require.NoError(t, err)
	_, err = rawDB.Exec(context.Background(), `UPDATE system_settings SET config_value = '2'::jsonb WHERE config_key = 'web.session_timeout_minutes'`)
	require.NoError(t, err)

	token := loginSettingsIntegration(t, router, "root-phase3-runtime-settings", "password123")
	claims, err := jwtMgr.Validate(token)
	require.NoError(t, err)
	require.NotNil(t, claims.ExpiresAt)
	assert.WithinDuration(t, time.Now().Add(2*time.Minute), claims.ExpiresAt.Time, 10*time.Second)

	first := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/users", token, nil)
	require.Equal(t, http.StatusOK, first.Code, first.Body.String())
	limited := performSettingsIntegrationJSON(router, http.MethodGet, "/api/admin/users", token, nil)
	require.Equal(t, http.StatusTooManyRequests, limited.Code, limited.Body.String())

	adminPattern := "admin:ratelimit:user:" + repo.ToUUID(user.ID).String() + ":*"
	adminKeys, err := rawDB.RedisKeys(context.Background(), adminPattern)
	require.NoError(t, err)
	require.Len(t, adminKeys, 1)
}

type settingsIntegrationDB interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type phase3ManagementDB struct {
	settingsIntegrationDB
	invalidator     *fakeKeyCacheInvalidator
	redisKeys       func(context.Context, string) ([]string, error)
	allowGatewayRPM func(context.Context, string, int32) (bool, error)
}

func (db phase3ManagementDB) Invalidator() *fakeKeyCacheInvalidator {
	return db.invalidator
}

func (db phase3ManagementDB) RedisKeys(ctx context.Context, pattern string) ([]string, error) {
	return db.redisKeys(ctx, pattern)
}

func (db phase3ManagementDB) AllowGatewayRPM(ctx context.Context, keyID string, limit int32) (bool, error) {
	return db.allowGatewayRPM(ctx, keyID, limit)
}

type phase3ManagementRouterLimits struct {
	AdminPerMinute int64
	SessionTimeout time.Duration
}

func fixedPhase3RateLimitTime() time.Time {
	return time.Date(2026, 5, 21, 10, 2, 0, 0, time.UTC)
}

func setupPhase3ManagementRouter(t *testing.T) (*gin.Engine, *repo.Queries, phase3ManagementDB, *auth.JWTManager) {
	return setupPhase3ManagementRouterWithLimits(t, phase3ManagementRouterLimits{})
}

func setupPhase3ManagementRouterWithLimits(t *testing.T, limits phase3ManagementRouterLimits) (*gin.Engine, *repo.Queries, phase3ManagementDB, *auth.JWTManager) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	containers := testutil.StartContainers(t)
	testutil.RunMigrations(t, containers.Pool)

	q := repo.New(containers.Pool)
	sessionTimeout := limits.SessionTimeout
	if sessionTimeout == 0 {
		sessionTimeout = time.Hour
	}
	jwtMgr := auth.NewJWTManager("test-secret", sessionTimeout)
	authHandler := NewAuthHandler(q, jwtMgr, NewRedisLoginLimiter(containers.Redis, 5, 15*time.Minute)).
		WithSessionTimeout(SessionTimeoutFromSetting(q, sessionTimeout))
	userHandler := NewUserHandler(q)
	roleHandler := NewRoleHandler(q)
	invalidator := &fakeKeyCacheInvalidator{}
	keyHandler := NewKeyHandler(q, invalidator)
	auditHandler := NewAuditHandler(q)
	secretCodec := keycrypto.NewSecretCodec("test-secret-material")
	providerHandler := NewProviderHandler(q, secretCodec)
	modelHandler := NewModelHandler(q)
	priceHandler := NewPriceHandler(q)
	budgetHandler := NewBudgetHandler(q)
	usageHandler := NewUsageQueryHandler(containers.Redis, q)
	adminPerMinute := limits.AdminPerMinute
	if adminPerMinute == 0 {
		adminPerMinute = 120
	}
	adminLimiter := controlmw.NewAdminRateLimiter(containers.Redis, controlmw.AdminRateLimitConfig{
		LimitPerMinute: adminPerMinute,
		Now:            fixedPhase3RateLimitTime,
		LimitProvider: func(ctx context.Context) (int64, error) {
			setting, err := q.GetSystemSetting(ctx, "admin.rate_limit_per_minute")
			if err != nil {
				return 0, err
			}
			return controlmw.JSONInt(setting.ConfigValue)
		},
	})
	gatewayLimiter := gatewayratelimit.NewLimiter(containers.Redis, fixedPhase3RateLimitTime())

	router := gin.New()
	router.POST("/api/admin/login", authHandler.Login)
	admin := router.Group("/api/admin")
	admin.Use(auth.AuthMiddleware(jwtMgr))
	admin.Use(adminLimiter.Require("user"))
	{
		admin.POST("/users", auth.RequireRoles("super_admin", "admin"), userHandler.Create)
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
		admin.GET("/providers", auth.RequireRoles("super_admin", "admin"), providerHandler.List)
		admin.POST("/providers", auth.RequireRoles("super_admin", "admin"), providerHandler.Create)
		admin.PUT("/providers/:id", auth.RequireRoles("super_admin", "admin"), providerHandler.Update)
		admin.GET("/models", auth.RequireRoles("super_admin", "admin"), modelHandler.List)
		admin.POST("/models", auth.RequireRoles("super_admin", "admin"), modelHandler.Create)
		admin.PUT("/models/:id", auth.RequireRoles("super_admin", "admin"), modelHandler.Update)
		admin.DELETE("/models/:id", auth.RequireRoles("super_admin", "admin"), modelHandler.Delete)
		admin.GET("/prices", auth.RequireRoles("super_admin", "admin"), priceHandler.List)
		admin.POST("/prices", auth.RequireRoles("super_admin", "admin"), priceHandler.Create)
		admin.GET("/budgets", auth.RequireRoles("super_admin", "admin"), budgetHandler.List)
		admin.POST("/budgets", auth.RequireRoles("super_admin", "admin"), budgetHandler.Create)
		admin.PUT("/budgets/:id", auth.RequireRoles("super_admin", "admin"), budgetHandler.Update)
		admin.GET("/usage/today", auth.RequireRoles("super_admin", "admin", "user"), usageHandler.Today)
		admin.GET("/usage/summary", auth.RequireRoles("super_admin", "admin", "user"), usageHandler.Summary)
		admin.GET("/usage/daily", auth.RequireRoles("super_admin", "admin", "user"), usageHandler.Daily)
		admin.GET("/usage/breakdown", auth.RequireRoles("super_admin", "admin", "user"), usageHandler.Breakdown)
		admin.GET("/usage/events", auth.RequireRoles("super_admin", "admin", "user"), usageHandler.Events)
		admin.GET("/usage/trend", auth.RequireRoles("super_admin", "admin", "user"), usageHandler.Trend)
	}

	return router, q, phase3ManagementDB{
		settingsIntegrationDB: containers.Pool,
		invalidator:           invalidator,
		redisKeys: func(ctx context.Context, pattern string) ([]string, error) {
			return containers.Redis.Keys(ctx, pattern).Result()
		},
		allowGatewayRPM: func(ctx context.Context, keyID string, limit int32) (bool, error) {
			allowed, _, err := gatewayLimiter.AllowRPM(ctx, keyID, limit)
			return allowed, err
		},
	}, jwtMgr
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

func assertAuditActions(t *testing.T, rawDB settingsIntegrationDB, actions []string) {
	t.Helper()
	for _, action := range actions {
		var count int
		err := rawDB.QueryRow(context.Background(), `SELECT count(*) FROM audit_logs WHERE action = $1`, action).Scan(&count)
		require.NoError(t, err)
		assert.GreaterOrEqual(t, count, 1, action)
	}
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
