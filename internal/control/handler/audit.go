package handler

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

func AuditWrite(ctx context.Context, q *repo.Queries, actorID uuid.UUID, action, targetType string, targetID uuid.UUID) {
	_, err := q.InsertAuditLog(ctx, db.InsertAuditLogParams{
		ActorID:    repo.ToPgUUID(actorID),
		Action:     action,
		TargetType: targetType,
		TargetID:   repo.ToPgUUID(targetID),
	})
	if err != nil {
		slog.Error("audit write failed", "action", action, "error", err)
	}
}
