//go:build integration

package bootstrap

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/company/llm-gateway/internal/pkg/config"
	"github.com/company/llm-gateway/internal/repo"
	"github.com/company/llm-gateway/internal/testutil"
)

func TestEnsureAdminCreatesInitialSuperAdmin(t *testing.T) {
	containers := testutil.StartContainers(t)
	testutil.RunMigrations(t, containers.Pool)

	q := repo.New(containers.Pool)
	cfg := config.BootstrapConfig{
		AdminUsername: "root",
		AdminPassword: "password123",
		AdminEmail:    "root@example.com",
	}

	require.NoError(t, EnsureAdmin(context.Background(), q, cfg))

	user, err := q.GetUserByUsername(context.Background(), "root")
	require.NoError(t, err)
	assert.Equal(t, "root@example.com", user.Email)
	assert.NoError(t, bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte("password123")))

	roles, err := q.ListUserRoles(context.Background(), user.ID)
	require.NoError(t, err)
	require.Len(t, roles, 1)
	assert.Equal(t, "super_admin", roles[0].Name)

	require.NoError(t, EnsureAdmin(context.Background(), q, cfg))

	count, err := q.CountActiveUsersByRole(context.Background(), "super_admin")
	require.NoError(t, err)
	assert.Equal(t, int64(1), count)
}

func TestEnsureAdminNoopsWithoutConfig(t *testing.T) {
	containers := testutil.StartContainers(t)
	testutil.RunMigrations(t, containers.Pool)

	q := repo.New(containers.Pool)
	require.NoError(t, EnsureAdmin(context.Background(), q, config.BootstrapConfig{}))

	count, err := q.CountActiveUsersByRole(context.Background(), "super_admin")
	require.NoError(t, err)
	assert.Equal(t, int64(0), count)
}
