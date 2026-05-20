//go:build integration

package repo

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/testutil"
)

func TestUserRepo_CreateGetUpdateAndSoftDelete(t *testing.T) {
	containers := testutil.StartContainers(t)
	testutil.RunMigrations(t, containers.Pool)

	ctx := context.Background()
	q := New(containers.Pool)
	userRepo := NewUserRepo(q)

	user, err := userRepo.Create(ctx, "alice", "alice@example.com", "hash", "Alice")
	require.NoError(t, err)
	assert.Equal(t, "alice", user.Username)

	got, err := userRepo.GetByUsername(ctx, "alice")
	require.NoError(t, err)
	assert.Equal(t, user.ID, got.ID)

	updated, err := q.UpdateUser(ctx, db.UpdateUserParams{
		ID:          ToPgUUID(user.ID),
		Email:       "alice-updated@example.com",
		DisplayName: "Alice Updated",
		IsActive:    true,
	})
	require.NoError(t, err)
	assert.Equal(t, "alice-updated@example.com", updated.Email)

	require.NoError(t, q.SoftDeleteUser(ctx, ToPgUUID(user.ID)))
	_, err = userRepo.GetByUsername(ctx, "alice")
	require.Error(t, err)
}

func TestRepo_RolesKeysAndAudit(t *testing.T) {
	containers := testutil.StartContainers(t)
	testutil.RunMigrations(t, containers.Pool)

	ctx := context.Background()
	q := New(containers.Pool)

	user := testutil.SeedUser(t, q.Queries, "keyowner", "password123", "user")
	roles, err := q.ListUserRoles(ctx, user.ID)
	require.NoError(t, err)
	require.Len(t, roles, 1)
	assert.Equal(t, "user", roles[0].Name)

	key, err := q.CreateKey(ctx, db.CreateKeyParams{
		UserID:    user.ID,
		KeyHash:   "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		KeyPrefix: "sk-test...",
		Name:      "test key",
		Status:    "active",
	})
	require.NoError(t, err)
	_, err = q.CreateKeyPermission(ctx, db.CreateKeyPermissionParams{
		KeyID:           key.ID,
		RpmLimit:        60,
		TpmLimit:        100000,
		MaxConcurrent:   5,
		MaxOutputTokens: 8192,
		AllowStreaming:  true,
	})
	require.NoError(t, err)

	keys, err := q.ListKeys(ctx, db.ListKeysParams{Limit: 10})
	require.NoError(t, err)
	require.Len(t, keys, 1)
	require.NoError(t, q.UpdateKeyStatus(ctx, db.UpdateKeyStatusParams{ID: key.ID, Status: "disabled"}))
	disabled, err := q.GetKeyByID(ctx, key.ID)
	require.NoError(t, err)
	assert.Equal(t, "disabled", disabled.Status)

	_, err = q.InsertAuditLog(ctx, db.InsertAuditLogParams{
		ActorID:    user.ID,
		Action:     "key.disable",
		TargetType: "virtual_key",
		TargetID:   key.ID,
	})
	require.NoError(t, err)
	logs, err := q.ListAuditLogs(ctx, db.ListAuditLogsParams{Limit: 10})
	require.NoError(t, err)
	require.Len(t, logs, 1)
	assert.Equal(t, "key.disable", logs[0].Action)
}
