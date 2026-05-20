package handler

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/company/llm-gateway/internal/control/auth"
	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

type AuditHandler struct {
	repo *repo.Queries
}

func NewAuditHandler(r *repo.Queries) *AuditHandler {
	return &AuditHandler{repo: r}
}

func AuditWrite(ctx context.Context, q *repo.Queries, actorID uuid.UUID, action, targetType string, targetID uuid.UUID, ip *netip.Addr) {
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

func auditFromRequest(c *gin.Context, q *repo.Queries, action, targetType string, targetID uuid.UUID) {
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
	logs, err := h.repo.ListAuditLogs(c.Request.Context(), db.ListAuditLogsParams{Limit: 100})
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
