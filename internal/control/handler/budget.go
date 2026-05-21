package handler

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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

type budgetUpdateRequest struct {
	IsActive *bool `json:"is_active" binding:"required"`
}

func NewBudgetHandler(r *repo.Queries) *BudgetHandler {
	return &BudgetHandler{repo: r}
}

func (h *BudgetHandler) List(c *gin.Context) {
	params := db.ListBudgetPoliciesFilteredParams{Limit: 100}
	if targetType := c.Query("target_type"); targetType != "" {
		params.TargetType = &targetType
	}
	if rawTargetID := c.Query("target_id"); rawTargetID != "" {
		targetID, err := uuid.Parse(rawTargetID)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid target_id"})
			return
		}
		params.TargetID = repo.ToPgUUID(targetID)
	}
	if rawActive := c.Query("is_active"); rawActive != "" {
		isActive, err := strconv.ParseBool(rawActive)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid is_active"})
			return
		}
		params.IsActive = &isActive
	}
	rows, err := h.repo.ListBudgetPoliciesFiltered(c.Request.Context(), params)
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
	limitCurrency, err := parseNonNegativeNumeric(req.LimitCurrency)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid limit_currency"})
		return
	}
	row, err := h.repo.CreateBudgetPolicy(c.Request.Context(), db.CreateBudgetPolicyParams{
		Name:           req.Name,
		TargetType:     req.TargetType,
		TargetID:       targetID,
		BudgetType:     req.BudgetType,
		LimitCurrency:  limitCurrency,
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
	var req budgetUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	row, err := h.repo.UpdateBudgetPolicyActive(c.Request.Context(), db.UpdateBudgetPolicyActiveParams{
		ID:       repo.ToPgUUID(id),
		IsActive: *req.IsActive,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	auditFromRequest(c, h.repo, "budget.update", "budget_policy", id)
	c.JSON(http.StatusOK, budgetResponse(row))
}

func budgetResponse(row db.BudgetPolicy) gin.H {
	var targetID any
	if row.TargetID.Valid {
		targetID = repo.ToUUID(row.TargetID).String()
	}
	return gin.H{
		"id":               repo.ToUUID(row.ID).String(),
		"name":             row.Name,
		"target_type":      row.TargetType,
		"target_id":        targetID,
		"budget_type":      row.BudgetType,
		"limit_currency":   row.LimitCurrency,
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
