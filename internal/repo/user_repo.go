package repo

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/domain"
)

func toUUID(v pgtype.UUID) uuid.UUID {
	return uuid.UUID(v.Bytes)
}

func toPgUUID(id uuid.UUID) pgtype.UUID {
	var pgid pgtype.UUID
	pgid.Bytes = [16]byte(id)
	pgid.Valid = true
	return pgid
}

func ToDomainUser(u *db.User) *domain.User {
	return &domain.User{
		ID:           toUUID(u.ID),
		Username:     u.Username,
		Email:        u.Email,
		PasswordHash: u.PasswordHash,
		DisplayName:  u.DisplayName,
		DepartmentID: nil,
		IsActive:     u.IsActive,
		CreatedAt:    u.CreatedAt.Time,
		UpdatedAt:    u.UpdatedAt.Time,
	}
}

type UserRepo struct {
	q *Queries
}

func NewUserRepo(q *Queries) *UserRepo {
	return &UserRepo{q: q}
}

func (r *UserRepo) GetByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	u, err := r.q.GetUserByID(ctx, toPgUUID(id))
	if err != nil {
		return nil, err
	}
	return ToDomainUser(&u), nil
}

func (r *UserRepo) GetByUsername(ctx context.Context, username string) (*domain.User, error) {
	u, err := r.q.GetUserByUsername(ctx, username)
	if err != nil {
		return nil, err
	}
	return ToDomainUser(&u), nil
}

func (r *UserRepo) Create(ctx context.Context, username, email, passwordHash, displayName string) (*domain.User, error) {
	u, err := r.q.CreateUser(ctx, db.CreateUserParams{
		Username:     username,
		Email:        email,
		PasswordHash: passwordHash,
		DisplayName:  displayName,
	})
	if err != nil {
		return nil, err
	}
	return ToDomainUser(&u), nil
}
