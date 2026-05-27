package worker

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/company/llm-gateway/internal/db"
)

type Aggregator struct {
	pool      *pgxpool.Pool
	batchSize int32
}

func NewAggregator(pool *pgxpool.Pool, batchSize int32) *Aggregator {
	if batchSize <= 0 {
		batchSize = 500
	}
	return &Aggregator{pool: pool, batchSize: batchSize}
}

func (a *Aggregator) RunOnce(ctx context.Context, from time.Time, to time.Time) (int, error) {
	tx, err := a.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := db.New(a.pool).WithTx(tx)
	events, err := q.ListUnaggregatedUsageEvents(ctx, db.ListUnaggregatedUsageEventsParams{
		CreatedAt:   pgtype.Timestamptz{Time: from, Valid: true},
		CreatedAt_2: pgtype.Timestamptz{Time: to, Valid: true},
		Limit:       a.batchSize,
	})
	if err != nil {
		return 0, err
	}
	groups := make(map[string]*aggregateGroup)
	for _, event := range events {
		key := fmt.Sprintf("%s|%s|%s|%s|%s",
			event.CreatedAt.Time.Format("2006-01-02"),
			uuid.UUID(event.UserID.Bytes).String(),
			uuid.UUID(event.KeyID.Bytes).String(),
			uuid.UUID(event.ModelID.Bytes).String(),
			uuid.UUID(event.ProviderID.Bytes).String(),
		)
		group := groups[key]
		if group == nil {
			group = &aggregateGroup{
				date:       pgtype.Date{Time: event.CreatedAt.Time, Valid: true},
				userID:     event.UserID,
				keyID:      event.KeyID,
				modelID:    event.ModelID,
				providerID: event.ProviderID,
			}
			groups[key] = group
		}
		group.requestCount++
		if event.RequestStatus == "success" {
			group.successCount++
		} else {
			group.errorCount++
		}
		group.inputTokens += int64(event.InputTokens)
		group.outputTokens += int64(event.OutputTokens)
		group.totalTokens += int64(event.TotalTokens)
		group.upstreamCost = addNumeric(group.upstreamCost, event.UpstreamCost)
		group.internalCost = addNumeric(group.internalCost, event.InternalCost)
		group.latencyTotalMs += int64(event.LatencyMs)
		if event.IsEstimated {
			group.estimatedCount++
		}
	}
	for _, group := range groups {
		if err := q.UpsertDailyAggregate(ctx, db.UpsertDailyAggregateParams{
			Date:           group.date,
			UserID:         group.userID,
			KeyID:          group.keyID,
			ModelID:        group.modelID,
			ProviderID:     group.providerID,
			RequestCount:   group.requestCount,
			SuccessCount:   group.successCount,
			ErrorCount:     group.errorCount,
			InputTokens:    group.inputTokens,
			OutputTokens:   group.outputTokens,
			TotalTokens:    group.totalTokens,
			UpstreamCost:   group.upstreamCost,
			InternalCost:   group.internalCost,
			AvgLatencyMs:   group.avgLatencyMs(),
			EstimatedCount: group.estimatedCount,
		}); err != nil {
			return 0, err
		}
	}
	var lastKey string
	for _, event := range events {
		if err := q.MarkUsageAggregated(ctx, db.MarkUsageAggregatedParams{
			UsageID:        event.ID,
			UsageCreatedAt: event.CreatedAt,
			TaskName:       "aggregator",
		}); err != nil {
			return 0, err
		}
		lastKey = fmt.Sprintf("%s/%s", event.CreatedAt.Time.Format(time.RFC3339Nano), uuid.UUID(event.ID.Bytes).String())
	}
	if err := q.UpsertWorkerWatermark(ctx, db.UpsertWorkerWatermarkParams{
		TaskName:         "aggregator",
		LastProcessedKey: lastKey,
	}); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return len(events), nil
}

type aggregateGroup struct {
	date           pgtype.Date
	userID         pgtype.UUID
	keyID          pgtype.UUID
	modelID        pgtype.UUID
	providerID     pgtype.UUID
	requestCount   int32
	successCount   int32
	errorCount     int32
	inputTokens    int64
	outputTokens   int64
	totalTokens    int64
	upstreamCost   pgtype.Numeric
	internalCost   pgtype.Numeric
	latencyTotalMs int64
	estimatedCount int32
}

func (g aggregateGroup) avgLatencyMs() int32 {
	if g.requestCount == 0 {
		return 0
	}
	return int32(g.latencyTotalMs / int64(g.requestCount))
}

func addNumeric(left pgtype.Numeric, right pgtype.Numeric) pgtype.Numeric {
	if !left.Valid {
		return right
	}
	if !right.Valid {
		return left
	}
	leftRat := numericRat(left)
	rightRat := numericRat(right)
	sum := new(big.Rat).Add(leftRat, rightRat)
	var out pgtype.Numeric
	_ = out.Scan(sum.FloatString(6))
	return out
}

func numericRat(value pgtype.Numeric) *big.Rat {
	raw, err := value.Value()
	if err != nil {
		return big.NewRat(0, 1)
	}
	rat := new(big.Rat)
	if _, ok := rat.SetString(fmt.Sprint(raw)); !ok {
		return big.NewRat(0, 1)
	}
	return rat
}
