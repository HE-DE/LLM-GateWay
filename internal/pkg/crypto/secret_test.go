package crypto

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSecretCodecEncryptsAndDecrypts(t *testing.T) {
	codec := NewSecretCodec("test-material")

	ciphertext, err := codec.Encrypt("provider-secret")
	require.NoError(t, err)
	require.NotEmpty(t, ciphertext)
	assert.NotContains(t, ciphertext, "provider-secret")
	assert.True(t, strings.HasPrefix(ciphertext, "enc:v1:"))

	plaintext, err := codec.Decrypt(ciphertext)
	require.NoError(t, err)
	assert.Equal(t, "provider-secret", plaintext)
}

func TestSecretCodecRejectsMissingMaterial(t *testing.T) {
	codec := NewSecretCodec("")

	_, err := codec.Encrypt("provider-secret")
	assert.Error(t, err)

	_, err = codec.Decrypt("enc:v1:value")
	assert.Error(t, err)
}
