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
}

func TestLoad_Overrides(t *testing.T) {
	tmp, err := os.CreateTemp("", "config-*.yaml")
	require.NoError(t, err)
	defer os.Remove(tmp.Name())

	tmp.WriteString(`gateway:
  port: 9090
database:
  host: db.example.com
`)
	tmp.Close()

	cfg, err := Load(tmp.Name())
	require.NoError(t, err)

	assert.Equal(t, 9090, cfg.Gateway.Port)
	assert.Equal(t, "db.example.com", cfg.Database.Host)
	assert.Equal(t, 10086, cfg.Control.Port) // default preserved
}
