package auth

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

func TestAuthMiddleware_ValidToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mgr := NewJWTManager("test-secret", time.Hour)

	router := gin.New()
	router.Use(AuthMiddleware(mgr))
	router.GET("/test", func(c *gin.Context) {
		claims := GetClaims(c)
		c.JSON(200, gin.H{"user": claims.Username})
	})

	token, _ := mgr.Generate(uuid.New(), "testuser", []string{"admin"})

	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, 200, w.Code)
	var body map[string]string
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "testuser", body["user"])
}

func TestAuthMiddleware_NoToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mgr := NewJWTManager("test-secret", time.Hour)

	router := gin.New()
	router.Use(AuthMiddleware(mgr))
	router.GET("/test", func(c *gin.Context) {})

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, 401, w.Code)
}

func TestRequireRoles_Denied(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mgr := NewJWTManager("test-secret", time.Hour)

	router := gin.New()
	router.Use(AuthMiddleware(mgr))
	router.GET("/admin", RequireRoles("super_admin"), func(c *gin.Context) {
		c.Status(200)
	})

	token, _ := mgr.Generate(uuid.New(), "testuser", []string{"user"})

	req := httptest.NewRequest("GET", "/admin", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, 403, w.Code)
}
