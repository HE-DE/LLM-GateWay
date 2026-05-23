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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/control/auth"
	"github.com/company/llm-gateway/internal/db"
	secretcrypto "github.com/company/llm-gateway/internal/pkg/crypto"
	"github.com/company/llm-gateway/internal/repo"
	"github.com/company/llm-gateway/internal/testutil"
)

func setupAdminRouter(t *testing.T) (*gin.Engine, *db.Queries, *auth.JWTManager) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	containers := testutil.StartContainers(t)
	testutil.RunMigrations(t, containers.Pool)

	q := repo.New(containers.Pool)
	jwtMgr := auth.NewJWTManager("test-secret", time.Hour)
	authHandler := NewAuthHandler(q, jwtMgr, NewRedisLoginLimiter(containers.Redis, 5, 15*time.Minute))
	userHandler := NewUserHandler(q)
	roleHandler := NewRoleHandler(q)
	keyHandler := NewKeyHandler(q)
	auditHandler := NewAuditHandler(q)
	providerHandler := NewProviderHandler(q, secretcrypto.NewSecretCodec("test-secret-material"))
	modelHandler := NewModelHandler(q)
	priceHandler := NewPriceHandler(q)
	budgetHandler := NewBudgetHandler(q)
	usageHandler := NewUsageHandler(containers.Redis)

	router := gin.New()
	router.POST("/api/admin/login", authHandler.Login)

	admin := router.Group("/api/admin")
	admin.Use(auth.AuthMiddleware(jwtMgr))
	{
		admin.POST("/users", auth.RequireRoles("super_admin", "admin"), userHandler.Create)
		admin.GET("/users", auth.RequireRoles("super_admin", "admin"), userHandler.List)
		admin.GET("/users/:id", auth.RequireRoles("super_admin", "admin"), userHandler.Get)
		admin.PUT("/users/:id", auth.RequireRoles("super_admin", "admin"), userHandler.Update)
		admin.DELETE("/users/:id", auth.RequireRoles("super_admin", "admin"), userHandler.Delete)
		admin.PUT("/users/:id/roles", auth.RequireRoles("super_admin"), roleHandler.ReplaceUserRoles)
		admin.GET("/roles", auth.RequireRoles("super_admin", "admin"), roleHandler.List)
		admin.POST("/keys", auth.RequireRoles("super_admin", "admin"), keyHandler.Create)
		admin.GET("/keys", auth.RequireRoles("super_admin", "admin"), keyHandler.List)
		admin.POST("/keys/:id/disable", auth.RequireRoles("super_admin", "admin"), keyHandler.Disable)
		admin.POST("/keys/:id/revoke", auth.RequireRoles("super_admin", "admin"), keyHandler.Revoke)
		admin.GET("/audit", auth.RequireRoles("super_admin", "admin"), auditHandler.List)
		admin.GET("/providers", auth.RequireRoles("super_admin", "admin"), providerHandler.List)
		admin.POST("/providers", auth.RequireRoles("super_admin", "admin"), providerHandler.Create)
		admin.PUT("/providers/:id", auth.RequireRoles("super_admin", "admin"), providerHandler.Update)
		admin.GET("/models", auth.RequireRoles("super_admin", "admin"), modelHandler.List)
		admin.POST("/models", auth.RequireRoles("super_admin", "admin"), modelHandler.Create)
		admin.PUT("/models/:id", auth.RequireRoles("super_admin", "admin"), modelHandler.Update)
		admin.GET("/prices", auth.RequireRoles("super_admin", "admin"), priceHandler.List)
		admin.POST("/prices", auth.RequireRoles("super_admin", "admin"), priceHandler.Create)
		admin.GET("/budgets", auth.RequireRoles("super_admin", "admin"), budgetHandler.List)
		admin.POST("/budgets", auth.RequireRoles("super_admin", "admin"), budgetHandler.Create)
		admin.PUT("/budgets/:id", auth.RequireRoles("super_admin", "admin"), budgetHandler.Update)
		admin.GET("/usage/today", auth.RequireRoles("super_admin", "admin"), usageHandler.Today)
	}

	return router, q.Queries, jwtMgr
}

func performJSON(router http.Handler, method, path string, token string, body any) *httptest.ResponseRecorder {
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

func login(t *testing.T, router http.Handler, username, password string) string {
	t.Helper()
	w := performJSON(router, http.MethodPost, "/api/admin/login", "", gin.H{
		"username": username,
		"password": password,
	})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body LoginResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.NotEmpty(t, body.Token)
	return body.Token
}

func TestLoginUsesDatabaseRolesAndRBAC(t *testing.T) {
	router, q, jwtMgr := setupAdminRouter(t)
	user := testutil.SeedUser(t, q, "ordinary", "password123", "user")

	token := login(t, router, "ordinary", "password123")
	claims, err := jwtMgr.Validate(token)
	require.NoError(t, err)
	assert.Equal(t, repo.ToUUID(user.ID), claims.UserID)
	assert.Equal(t, []string{"user"}, claims.Roles)

	w := performJSON(router, http.MethodPost, "/api/admin/users", token, gin.H{
		"username":     "blocked",
		"email":        "blocked@example.com",
		"password":     "password123",
		"display_name": "Blocked",
	})
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestLoginRateLimit(t *testing.T) {
	router, q, _ := setupAdminRouter(t)
	testutil.SeedUser(t, q, "admin", "password123", "admin")

	for i := 0; i < 5; i++ {
		w := performJSON(router, http.MethodPost, "/api/admin/login", "", gin.H{
			"username": "admin",
			"password": "wrong-password",
		})
		require.Equal(t, http.StatusUnauthorized, w.Code, "attempt %d: %s", i+1, w.Body.String())
	}

	w := performJSON(router, http.MethodPost, "/api/admin/login", "", gin.H{
		"username": "admin",
		"password": "wrong-password",
	})
	assert.Equal(t, http.StatusTooManyRequests, w.Code)
}

func TestUserRoleKeyAndAuditFlow(t *testing.T) {
	router, q, _ := setupAdminRouter(t)
	testutil.SeedUser(t, q, "root", "password123", "super_admin")
	token := login(t, router, "root", "password123")

	createUser := performJSON(router, http.MethodPost, "/api/admin/users", token, gin.H{
		"username":     "alice",
		"email":        "alice@example.com",
		"password":     "password123",
		"display_name": "Alice",
	})
	require.Equal(t, http.StatusCreated, createUser.Code, createUser.Body.String())
	var userBody map[string]any
	require.NoError(t, json.Unmarshal(createUser.Body.Bytes(), &userBody))
	userID := userBody["id"].(string)
	assert.NotContains(t, createUser.Body.String(), "password_hash")
	assert.Equal(t, []any{"user"}, userBody["roles"])

	updateUser := performJSON(router, http.MethodPut, "/api/admin/users/"+userID, token, gin.H{
		"email":        "alice-updated@example.com",
		"display_name": "Alice Updated",
		"is_active":    true,
	})
	require.Equal(t, http.StatusOK, updateUser.Code, updateUser.Body.String())

	replaceRoles := performJSON(router, http.MethodPut, "/api/admin/users/"+userID+"/roles", token, gin.H{
		"roles": []string{"user"},
	})
	require.Equal(t, http.StatusOK, replaceRoles.Code, replaceRoles.Body.String())

	createKey := performJSON(router, http.MethodPost, "/api/admin/keys", token, gin.H{
		"user_id": userID,
		"name":    "alice key",
	})
	require.Equal(t, http.StatusCreated, createKey.Code, createKey.Body.String())
	var keyBody map[string]any
	require.NoError(t, json.Unmarshal(createKey.Body.Bytes(), &keyBody))
	plaintextKey := keyBody["key"].(string)
	require.NotEmpty(t, plaintextKey)
	keyID := keyBody["id"].(string)

	parsedKeyID, err := uuid.Parse(keyID)
	require.NoError(t, err)
	storedKey, err := q.GetKeyByID(context.Background(), repo.ToPgUUID(parsedKeyID))
	require.NoError(t, err)
	storedHash := storedKey.KeyHash
	assert.NotEqual(t, plaintextKey, storedHash)

	listKeys := performJSON(router, http.MethodGet, "/api/admin/keys", token, nil)
	require.Equal(t, http.StatusOK, listKeys.Code, listKeys.Body.String())
	assert.NotContains(t, listKeys.Body.String(), plaintextKey)
	assert.NotContains(t, listKeys.Body.String(), storedHash)
	assert.Contains(t, listKeys.Body.String(), "masked_key")

	disableKey := performJSON(router, http.MethodPost, "/api/admin/keys/"+keyID+"/disable", token, nil)
	require.Equal(t, http.StatusOK, disableKey.Code, disableKey.Body.String())
	revokeKey := performJSON(router, http.MethodPost, "/api/admin/keys/"+keyID+"/revoke", token, nil)
	require.Equal(t, http.StatusOK, revokeKey.Code, revokeKey.Body.String())

	deleteUser := performJSON(router, http.MethodDelete, "/api/admin/users/"+userID, token, nil)
	require.Equal(t, http.StatusNoContent, deleteUser.Code, deleteUser.Body.String())

	audit := performJSON(router, http.MethodGet, "/api/admin/audit", token, nil)
	require.Equal(t, http.StatusOK, audit.Code, audit.Body.String())
	for _, action := range []string{
		"user.create",
		"user.update",
		"user.delete",
		"user.roles.replace",
		"key.create",
		"key.disable",
		"key.revoke",
	} {
		assert.Contains(t, audit.Body.String(), action)
	}
}
