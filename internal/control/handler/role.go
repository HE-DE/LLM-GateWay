package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

type RoleHandler struct {
	repo *repo.Queries
}

type ReplaceUserRolesRequest struct {
	Roles []string `json:"roles" binding:"required"`
}

func NewRoleHandler(r *repo.Queries) *RoleHandler {
	return &RoleHandler{repo: r}
}

func (h *RoleHandler) List(c *gin.Context) {
	roles, err := h.repo.ListRoles(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	items := make([]gin.H, 0, len(roles))
	for _, role := range roles {
		items = append(items, roleResponse(role))
	}
	c.JSON(http.StatusOK, items)
}

func (h *RoleHandler) ReplaceUserRoles(c *gin.Context) {
	userID, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req ReplaceUserRolesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if err := h.repo.DeleteUserRoles(c.Request.Context(), repo.ToPgUUID(userID)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	for _, roleName := range req.Roles {
		role, err := h.repo.GetRoleByName(c.Request.Context(), roleName)
		if err != nil {
			writeDBReadError(c, err)
			return
		}
		if err := h.repo.AssignUserRole(c.Request.Context(), db.AssignUserRoleParams{
			UserID: repo.ToPgUUID(userID),
			RoleID: role.ID,
		}); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
	}
	auditFromRequest(c, h.repo, "user.roles.replace", "user", userID)
	c.JSON(http.StatusOK, gin.H{"user_id": userID.String(), "roles": req.Roles})
}

func roleResponse(role db.Role) gin.H {
	return gin.H{
		"id":          repo.ToUUID(role.ID).String(),
		"name":        role.Name,
		"description": role.Description,
		"created_at":  role.CreatedAt.Time,
	}
}
