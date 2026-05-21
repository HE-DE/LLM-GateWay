package handler

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gatewaymw "github.com/company/llm-gateway/internal/gateway/middleware"
)

type fakeKeyCacheInvalidator struct {
	deleted []string
	err     error
}

func (i *fakeKeyCacheInvalidator) Delete(ctx context.Context, key string) error {
	if i.err != nil {
		return i.err
	}
	i.deleted = append(i.deleted, key)
	return nil
}

func (i *fakeKeyCacheInvalidator) Fail() {
	i.err = errors.New("cache delete failed")
}

func TestKeyCacheInvalidationDeletesAuthCacheKey(t *testing.T) {
	invalidator := &fakeKeyCacheInvalidator{}

	err := invalidateKeyAuthCache(context.Background(), invalidator, "hash-value")

	require.NoError(t, err)
	assert.Equal(t, []string{gatewaymw.KeyAuthCacheKey("hash-value")}, invalidator.deleted)
}

func TestKeyHandlerManagementRoutesCompile(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	handler := NewKeyHandler(nil)

	router.PUT("/keys/:id/permissions", handler.UpdatePermissions)
	router.PUT("/keys/:id/models", handler.UpdateModels)
	router.POST("/keys/:id/rotate", handler.Rotate)

	routes := router.Routes()
	require.Len(t, routes, 3)
	assert.Equal(t, http.MethodPut, routes[0].Method)
	assert.Equal(t, "/keys/:id/permissions", routes[0].Path)
	assert.Contains(t, routes[0].Handler, "UpdatePermissions")
	assert.Equal(t, http.MethodPut, routes[1].Method)
	assert.Equal(t, "/keys/:id/models", routes[1].Path)
	assert.Contains(t, routes[1].Handler, "UpdateModels")
	assert.Equal(t, http.MethodPost, routes[2].Method)
	assert.Equal(t, "/keys/:id/rotate", routes[2].Path)
	assert.Contains(t, routes[2].Handler, "Rotate")
}
