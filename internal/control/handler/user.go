package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

type CreateUserRequest struct {
	Username    string `json:"username" binding:"required"`
	Email       string `json:"email" binding:"required"`
	Password    string `json:"password" binding:"required,min=8"`
	DisplayName string `json:"display_name"`
}

type UpdateUserRequest struct {
	Email       string `json:"email" binding:"required"`
	DisplayName string `json:"display_name"`
	IsActive    bool   `json:"is_active"`
}

type UserHandler struct {
	repo *repo.Queries
}

func NewUserHandler(r *repo.Queries) *UserHandler {
	return &UserHandler{repo: r}
}

func (h *UserHandler) Create(c *gin.Context) {
	var req CreateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to hash password"})
		return
	}

	var user db.User
	err = h.repo.InTx(c.Request.Context(), func(q *repo.Queries) error {
		created, err := q.CreateUser(c.Request.Context(), db.CreateUserParams{
			Username:     req.Username,
			Email:        req.Email,
			PasswordHash: string(hash),
			DisplayName:  req.DisplayName,
		})
		if err != nil {
			return err
		}
		role, err := q.GetRoleByName(c.Request.Context(), "user")
		if err != nil {
			return err
		}
		if err := q.AssignUserRole(c.Request.Context(), db.AssignUserRoleParams{
			UserID: created.ID,
			RoleID: role.ID,
		}); err != nil {
			return err
		}
		user = created
		return nil
	})
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": "username or email already exists"})
		return
	}

	auditFromRequest(c, h.repo, "user.create", "user", repo.ToUUID(user.ID))
	resp, err := h.userResponseWithRoles(c.Request.Context(), user)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	c.JSON(http.StatusCreated, resp)
}

func (h *UserHandler) List(c *gin.Context) {
	limit := parseBoundedIntQuery(c, "limit", 50, 200)
	offset := parseBoundedIntQuery(c, "offset", 0, 0)
	users, err := h.repo.ListUsersPaged(c.Request.Context(), db.ListUsersPagedParams{
		Limit:  int32(limit),
		Offset: int32(offset),
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	items := make([]gin.H, 0, len(users))
	for _, user := range users {
		item, err := h.userResponseWithRoles(c.Request.Context(), user)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		items = append(items, item)
	}
	c.JSON(http.StatusOK, items)
}

func (h *UserHandler) Get(c *gin.Context) {
	id, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	user, err := h.repo.GetUserByID(c.Request.Context(), repo.ToPgUUID(id))
	if err != nil {
		writeDBReadError(c, err)
		return
	}
	resp, err := h.userResponseWithRoles(c.Request.Context(), user)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	c.JSON(http.StatusOK, resp)
}

func (h *UserHandler) Update(c *gin.Context) {
	id, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req UpdateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	user, err := h.repo.UpdateUser(c.Request.Context(), db.UpdateUserParams{
		ID:          repo.ToPgUUID(id),
		Email:       req.Email,
		DisplayName: req.DisplayName,
		IsActive:    req.IsActive,
	})
	if err != nil {
		writeDBReadError(c, err)
		return
	}
	auditFromRequest(c, h.repo, "user.update", "user", id)
	c.JSON(http.StatusOK, userResponse(user))
}

func (h *UserHandler) Delete(c *gin.Context) {
	id, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	if err := h.repo.SoftDeleteUser(c.Request.Context(), repo.ToPgUUID(id)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	auditFromRequest(c, h.repo, "user.delete", "user", id)
	c.Status(http.StatusNoContent)
}

func parseUUIDParam(c *gin.Context, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param(name))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid " + name})
		return uuid.Nil, false
	}
	return id, true
}

func writeDBReadError(c *gin.Context, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
}

func parseBoundedIntQuery(c *gin.Context, name string, defaultValue int, maxValue int) int {
	raw := c.Query(name)
	if raw == "" {
		return defaultValue
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 {
		return defaultValue
	}
	if maxValue > 0 && value > maxValue {
		return maxValue
	}
	return value
}

func (h *UserHandler) userResponseWithRoles(ctx context.Context, user db.User) (gin.H, error) {
	roles, err := h.repo.ListUserRoles(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	resp := userResponse(user)
	resp["roles"] = roleNames(roles)
	return resp, nil
}

func roleNames(roles []db.Role) []string {
	names := make([]string, 0, len(roles))
	for _, role := range roles {
		names = append(names, role.Name)
	}
	return names
}

func userResponse(user db.User) gin.H {
	return gin.H{
		"id":           repo.ToUUID(user.ID).String(),
		"username":     user.Username,
		"email":        user.Email,
		"display_name": user.DisplayName,
		"is_active":    user.IsActive,
		"created_at":   user.CreatedAt.Time,
		"updated_at":   user.UpdatedAt.Time,
	}
}
