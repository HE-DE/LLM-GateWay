package handler

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/company/llm-gateway/internal/control/auth"
	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

type AuditHandler struct {
	repo *repo.Queries
}

type auditWriter interface {
	InsertAuditLog(context.Context, db.InsertAuditLogParams) (db.AuditLog, error)
}

func NewAuditHandler(r *repo.Queries) *AuditHandler {
	return &AuditHandler{repo: r}
}

func AuditWrite(ctx context.Context, q auditWriter, actorID uuid.UUID, action, targetType string, targetID uuid.UUID, ip *netip.Addr) {
	_, err := q.InsertAuditLog(ctx, db.InsertAuditLogParams{
		ActorID:    repo.ToPgUUID(actorID),
		Action:     action,
		TargetType: targetType,
		TargetID:   repo.ToPgUUID(targetID),
		IpAddress:  ip,
	})
	if err != nil {
		slog.Error("audit write failed", "action", action, "error", err)
	}
}

func auditFromRequest(c *gin.Context, q auditWriter, action, targetType string, targetID uuid.UUID) {
	claims := auth.GetClaims(c)
	if claims == nil {
		return
	}
	var ip *netip.Addr
	if parsed, err := netip.ParseAddr(c.ClientIP()); err == nil {
		ip = &parsed
	}
	AuditWrite(c.Request.Context(), q, claims.UserID, action, targetType, targetID, ip)
}

func (h *AuditHandler) List(c *gin.Context) {
	params, ok := auditListParams(c)
	if !ok {
		return
	}
	logs, err := h.repo.ListAuditLogsFiltered(c.Request.Context(), params)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}

	items := make([]gin.H, 0, len(logs))
	for _, item := range logs {
		items = append(items, gin.H{
			"id":          repo.ToUUID(item.ID).String(),
			"actor_id":    repo.ToUUID(item.ActorID).String(),
			"action":      item.Action,
			"target_type": item.TargetType,
			"target_id":   repo.ToUUID(item.TargetID).String(),
			"detail":      item.Detail,
			"ip_address":  item.IpAddress,
			"created_at":  item.CreatedAt.Time,
		})
	}
	c.JSON(http.StatusOK, items)
}

func auditListParams(c *gin.Context) (db.ListAuditLogsFilteredParams, bool) {
	limit, ok := auditIntParam(c, "limit", 100)
	if !ok {
		return db.ListAuditLogsFilteredParams{}, false
	}
	offset, ok := auditIntParam(c, "offset", 0)
	if !ok {
		return db.ListAuditLogsFilteredParams{}, false
	}
	params := db.ListAuditLogsFilteredParams{
		Limit:  int32(limit),
		Offset: int32(offset),
	}
	if actorID := strings.TrimSpace(c.Query("actor_id")); actorID != "" {
		parsed, err := uuid.Parse(actorID)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid actor_id"})
			return db.ListAuditLogsFilteredParams{}, false
		}
		params.ActorID = repo.ToPgUUID(parsed)
	}
	if action := strings.TrimSpace(c.Query("action")); action != "" {
		params.Action = &action
	}
	if targetType := strings.TrimSpace(c.Query("target_type")); targetType != "" {
		params.TargetType = &targetType
	}
	startAt, ok := auditTimeParam(c, "start_at")
	if !ok {
		return db.ListAuditLogsFilteredParams{}, false
	}
	params.StartAt = startAt
	endAt, ok := auditTimeParam(c, "end_at")
	if !ok {
		return db.ListAuditLogsFilteredParams{}, false
	}
	params.EndAt = endAt
	return params, true
}

func auditIntParam(c *gin.Context, name string, defaultValue int) (int, bool) {
	value := strings.TrimSpace(c.Query(name))
	if value == "" {
		return defaultValue, true
	}
	parsed, err := strconv.ParseInt(value, 10, 32)
	if err != nil || parsed < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid " + name})
		return 0, false
	}
	return int(parsed), true
}

func auditTimeParam(c *gin.Context, name string) (pgtype.Timestamptz, bool) {
	value := strings.TrimSpace(c.Query(name))
	if value == "" {
		return pgtype.Timestamptz{}, true
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid " + name})
		return pgtype.Timestamptz{}, false
	}
	return pgtype.Timestamptz{Time: parsed, Valid: true}, true
}
