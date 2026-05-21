package handler

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gatewaymw "github.com/company/llm-gateway/internal/gateway/middleware"
)

type fakeKeyCacheInvalidator struct {
	deleted []string
}

func (i *fakeKeyCacheInvalidator) Delete(ctx context.Context, key string) error {
	i.deleted = append(i.deleted, key)
	return nil
}

func TestKeyCacheInvalidationDeletesAuthCacheKey(t *testing.T) {
	invalidator := &fakeKeyCacheInvalidator{}

	err := invalidateKeyAuthCache(context.Background(), invalidator, "hash-value")

	require.NoError(t, err)
	assert.Equal(t, []string{gatewaymw.KeyAuthCacheKey("hash-value")}, invalidator.deleted)
}
