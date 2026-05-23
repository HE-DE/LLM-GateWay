package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMigrationFilesReturnsAllUpMigrationsInOrder(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		"000003_phase3_admin_export.up.sql",
		"000001_initial_schema.up.sql",
		"000002_phase2_gateway_runtime.down.sql",
		"000002_phase2_gateway_runtime.up.sql",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("-- "+name), 0o600))
	}

	files, err := migrationFiles(dir)

	require.NoError(t, err)
	assert.Equal(t, []string{
		filepath.Join(dir, "000001_initial_schema.up.sql"),
		filepath.Join(dir, "000002_phase2_gateway_runtime.up.sql"),
		filepath.Join(dir, "000003_phase3_admin_export.up.sql"),
	}, files)
}
