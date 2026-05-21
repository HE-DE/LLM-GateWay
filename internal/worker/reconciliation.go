package worker

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/gateway/budget"
)

type Reconciler struct {
	pool          *pgxpool.Pool
	budgetService *budget.Service
	batchSize     int32
}

func NewReconciler(pool *pgxpool.Pool, budgetService *budget.Service, batchSize int32) *Reconciler {
	if batchSize <= 0 {
		batchSize = 500
	}
	return &Reconciler{pool: pool, budgetService: budgetService, batchSize: batchSize}
}

func (r *Reconciler) RunOnce(ctx context.Context, from time.Time, to time.Time) (int, error) {
	q := db.New(r.pool)
	events, err := q.GetPendingReconciliation(ctx, db.GetPendingReconciliationParams{
		CreatedAt:   pgtype.Timestamptz{Time: from, Valid: true},
		CreatedAt_2: pgtype.Timestamptz{Time: to, Valid: true},
		Limit:       r.batchSize,
	})
	if err != nil {
		return 0, err
	}
	for _, event := range events {
		status := "completed"
		reservation, err := q.GetBudgetReservation(ctx, event.RequestID)
		if err != nil || reservation.Status != "reserved" {
			status = "skipped"
		} else if err := r.budgetService.Finalize(ctx, event.RequestID, int64(event.TotalTokens), 0); err != nil {
			return 0, err
		}
		if err := q.MarkUsageReconciled(ctx, db.MarkUsageReconciledParams{
			ID:                   event.ID,
			CreatedAt:            event.CreatedAt,
			ReconciliationStatus: status,
		}); err != nil {
			return 0, err
		}
	}
	if err := q.UpsertWorkerWatermark(ctx, db.UpsertWorkerWatermarkParams{
		TaskName:         "reconciliation",
		LastProcessedKey: to.Format(time.RFC3339Nano),
	}); err != nil {
		return 0, err
	}
	return len(events), nil
}
