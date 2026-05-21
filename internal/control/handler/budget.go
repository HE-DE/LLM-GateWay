package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

type BudgetHandler struct {
	repo *repo.Queries
}

type budgetRequest struct {
	Name           string `json:"name" binding:"required"`
	TargetType     string `json:"target_type" binding:"required"`
	TargetID       string `json:"target_id"`
	BudgetType     string `json:"budget_type" binding:"required"`
	LimitCurrency  string `json:"limit_currency"`
	LimitTokens    *int64 `json:"limit_tokens"`
	ActionOnExceed string `json:"action_on_exceed"`
	IsActive       bool   `json:"is_active"`
}

func NewBudgetHandler(r *repo.Queries) *BudgetHandler {
	return &BudgetHandler{repo: r}
}

func (h *BudgetHandler) List(c *gin.Context) {
	rows, err := h.repo.ListBudgetPolicies(c.Request.Context(), db.ListBudgetPoliciesParams{Limit: 100})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	items := make([]gin.H, 0, len(rows))
	for _, row := range rows {
		items = append(items, budgetResponse(row))
	}
	c.JSON(http.StatusOK, items)
}

func (h *BudgetHandler) Create(c *gin.Context) {
	var req budgetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	targetID, ok := parseOptionalPgUUID(c, req.TargetID)
	if !ok {
		return
	}
	row, err := h.repo.CreateBudgetPolicy(c.Request.Context(), db.CreateBudgetPolicyParams{
		Name:           req.Name,
		TargetType:     req.TargetType,
		TargetID:       targetID,
		BudgetType:     req.BudgetType,
		LimitCurrency:  parseNumeric(req.LimitCurrency),
		LimitTokens:    req.LimitTokens,
		ActionOnExceed: defaultString(req.ActionOnExceed, "block"),
		IsActive:       req.IsActive,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	auditFromRequest(c, h.repo, "budget.create", "budget_policy", repo.ToUUID(row.ID))
	c.JSON(http.StatusCreated, budgetResponse(row))
}

func (h *BudgetHandler) Update(c *gin.Context) {
	id, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req budgetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := h.repo.UpdateBudgetPolicyActive(c.Request.Context(), db.UpdateBudgetPolicyActiveParams{
		ID:       repo.ToPgUUID(id),
		IsActive: req.IsActive,
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	auditFromRequest(c, h.repo, "budget.update", "budget_policy", id)
	c.JSON(http.StatusOK, gin.H{"id": id.String(), "is_active": req.IsActive})
}

func budgetResponse(row db.BudgetPolicy) gin.H {
	return gin.H{
		"id":               repo.ToUUID(row.ID).String(),
		"name":             row.Name,
		"target_type":      row.TargetType,
		"target_id":        repo.ToUUID(row.TargetID).String(),
		"budget_type":      row.BudgetType,
		"limit_tokens":     row.LimitTokens,
		"action_on_exceed": row.ActionOnExceed,
		"is_active":        row.IsActive,
	}
}

func parseOptionalPgUUID(c *gin.Context, raw string) (pgtype.UUID, bool) {
	if raw == "" {
		return pgtype.UUID{}, true
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid target_id"})
		return pgtype.UUID{}, false
	}
	return repo.ToPgUUID(id), true
}
