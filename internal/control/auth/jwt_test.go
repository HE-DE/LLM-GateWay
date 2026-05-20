package auth

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestJWTManager_GenerateAndValidate(t *testing.T) {
	mgr := NewJWTManager("test-secret", time.Hour)

	userID := uuid.New()
	username := "alice"
	roles := []string{"admin"}

	token, err := mgr.Generate(userID, username, roles)
	require.NoError(t, err)

	claims, err := mgr.Validate(token)
	require.NoError(t, err)

	assert.Equal(t, userID, claims.UserID)
	assert.Equal(t, username, claims.Username)
	assert.Equal(t, roles, claims.Roles)
}

func TestJWTManager_Validate_Expired(t *testing.T) {
	mgr := NewJWTManager("test-secret", -time.Hour)

	userID := uuid.New()
	token, err := mgr.Generate(userID, "alice", []string{"admin"})
	require.NoError(t, err)

	_, err = mgr.Validate(token)
	assert.ErrorIs(t, err, ErrTokenInvalid)
}

func TestJWTManager_Validate_BadSecret(t *testing.T) {
	mgr1 := NewJWTManager("secret-a", time.Hour)
	mgr2 := NewJWTManager("secret-b", time.Hour)

	token, err := mgr1.Generate(uuid.New(), "alice", nil)
	require.NoError(t, err)

	_, err = mgr2.Validate(token)
	assert.ErrorIs(t, err, ErrTokenInvalid)
}
