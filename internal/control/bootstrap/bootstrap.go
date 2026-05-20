package bootstrap

import (
	"context"
	"fmt"

	"golang.org/x/crypto/bcrypt"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/pkg/config"
	"github.com/company/llm-gateway/internal/repo"
)

func EnsureAdmin(ctx context.Context, q *repo.Queries, cfg config.BootstrapConfig) error {
	if cfg.AdminUsername == "" || cfg.AdminPassword == "" || cfg.AdminEmail == "" {
		return nil
	}

	count, err := q.CountActiveUsersByRole(ctx, "super_admin")
	if err != nil {
		return fmt.Errorf("count active super admins: %w", err)
	}
	if count > 0 {
		return nil
	}

	role, err := q.GetRoleByName(ctx, "super_admin")
	if err != nil {
		return fmt.Errorf("get super_admin role: %w", err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(cfg.AdminPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash bootstrap admin password: %w", err)
	}
	user, err := q.CreateUser(ctx, db.CreateUserParams{
		Username:     cfg.AdminUsername,
		Email:        cfg.AdminEmail,
		PasswordHash: string(hash),
		DisplayName:  cfg.AdminUsername,
	})
	if err != nil {
		return fmt.Errorf("create bootstrap admin: %w", err)
	}
	if err := q.AssignUserRole(ctx, db.AssignUserRoleParams{
		UserID: user.ID,
		RoleID: role.ID,
	}); err != nil {
		return fmt.Errorf("assign bootstrap admin role: %w", err)
	}
	return nil
}
