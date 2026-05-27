package config

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoad_Defaults(t *testing.T) {
	tmp, err := os.CreateTemp("", "config-*.yaml")
	require.NoError(t, err)
	defer os.Remove(tmp.Name())

	cfg, err := Load(tmp.Name())
	require.NoError(t, err)

	assert.Equal(t, 10080, cfg.Gateway.Port)
	assert.Equal(t, 10086, cfg.Control.Port)
	assert.Equal(t, 300, cfg.Worker.AggregatorInterval)
	assert.Empty(t, cfg.Secret.EncryptionKey)
}

func TestLoad_Overrides(t *testing.T) {
	tmp, err := os.CreateTemp("", "config-*.yaml")
	require.NoError(t, err)
	defer os.Remove(tmp.Name())

	_, err = tmp.WriteString(`gateway:
  port: 9090
database:
  host: db.example.com
`)
	require.NoError(t, err)
	require.NoError(t, tmp.Close())

	cfg, err := Load(tmp.Name())
	require.NoError(t, err)

	assert.Equal(t, 9090, cfg.Gateway.Port)
	assert.Equal(t, "db.example.com", cfg.Database.Host)
	assert.Equal(t, 10086, cfg.Control.Port) // default preserved
}

func TestLoad_EnvOverrides(t *testing.T) {
	t.Setenv("LLM_GATEWAY_GATEWAY_PORT", "12345")
	t.Setenv("LLM_GATEWAY_CONTROL_JWT_SECRET", "from-env")
	t.Setenv("LLM_GATEWAY_DATABASE_HOST", "db-from-env")
	t.Setenv("LLM_GATEWAY_REDIS_ADDR", "redis-from-env:6379")
	t.Setenv("LLM_GATEWAY_BOOTSTRAP_ADMIN_USERNAME", "root")
	t.Setenv("LLM_GATEWAY_BOOTSTRAP_ADMIN_PASSWORD", "password123")
	t.Setenv("LLM_GATEWAY_BOOTSTRAP_ADMIN_EMAIL", "root@example.com")
	t.Setenv("LLM_GATEWAY_SECRET_ENCRYPTION_KEY", "secret-material")

	cfg, err := Load("missing-config.yaml")
	require.NoError(t, err)

	assert.Equal(t, 12345, cfg.Gateway.Port)
	assert.Equal(t, "from-env", cfg.Control.JWTSecret)
	assert.Equal(t, "db-from-env", cfg.Database.Host)
	assert.Equal(t, "redis-from-env:6379", cfg.Redis.Addr)
	assert.Equal(t, "root", cfg.Bootstrap.AdminUsername)
	assert.Equal(t, "password123", cfg.Bootstrap.AdminPassword)
	assert.Equal(t, "root@example.com", cfg.Bootstrap.AdminEmail)
	assert.Equal(t, "secret-material", cfg.Secret.EncryptionKey)
}

func TestLoad_UsesDeepSeekAPIKeyAsLegacySecretMaterial(t *testing.T) {
	t.Setenv("LLM_GATEWAY_DEEPSEEK_API_KEY", "legacy-material")

	cfg, err := Load("missing-config.yaml")
	require.NoError(t, err)

	assert.Equal(t, "legacy-material", cfg.Secret.EncryptionKey)
}
