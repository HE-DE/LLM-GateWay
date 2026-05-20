package crypto

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVirtualKeyHelpers(t *testing.T) {
	key := GenerateVirtualKey()
	require.True(t, strings.HasPrefix(key, "sk-"))
	require.Greater(t, len(key), 32)

	hash := HashKey(key)
	assert.Len(t, hash, 64)
	assert.Equal(t, hash, HashKey(key))
	assert.NotEqual(t, hash, HashKey(key+"x"))

	prefix := PrefixKey(key)
	assert.True(t, strings.HasPrefix(prefix, "sk-"))
	assert.NotContains(t, prefix, key)
	assert.Less(t, len(prefix), len(key))

	masked := MaskKey(prefix)
	assert.Contains(t, masked, "****")
	assert.NotContains(t, masked, key)
}
