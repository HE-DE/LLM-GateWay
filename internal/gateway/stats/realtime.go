package stats

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

type redisClient interface {
	HIncrBy(ctx context.Context, key, field string, incr int64) *redis.IntCmd
	Expire(ctx context.Context, key string, expiration time.Duration) *redis.BoolCmd
}

type Writer struct {
	redis redisClient
	now   func() time.Time
}

type UsageStats struct {
	KeyID              uuid.UUID
	UserID             uuid.UUID
	ModelID            uuid.UUID
	RequestCount       int64
	SuccessCount       int64
	ErrorCount         int64
	InputTokens        int64
	OutputTokens       int64
	TotalTokens        int64
	UpstreamCostMicros int64
	InternalCostMicros int64
	EstimatedCount     int64
}

func NewWriter(redisClient redisClient, now time.Time) *Writer {
	return &Writer{
		redis: redisClient,
		now: func() time.Time {
			return now
		},
	}
}

func NewRuntimeWriter(redisClient redisClient) *Writer {
	return &Writer{redis: redisClient, now: time.Now}
}

func (w *Writer) Record(ctx context.Context, stats UsageStats) error {
	keys := []string{
		"stats:today:key:" + stats.KeyID.String(),
		"stats:today:user:" + stats.UserID.String(),
		"stats:today:model:" + stats.ModelID.String(),
		"stats:today:global",
	}
	for _, key := range keys {
		if err := w.increment(ctx, key, stats); err != nil {
			return err
		}
		if err := w.redis.Expire(ctx, key, statsTTL(w.now())).Err(); err != nil {
			return err
		}
	}
	return nil
}

func (w *Writer) increment(ctx context.Context, key string, stats UsageStats) error {
	fields := map[string]int64{
		"request_count":        stats.RequestCount,
		"success_count":        stats.SuccessCount,
		"error_count":          stats.ErrorCount,
		"input_tokens":         stats.InputTokens,
		"output_tokens":        stats.OutputTokens,
		"total_tokens":         stats.TotalTokens,
		"upstream_cost_micros": stats.UpstreamCostMicros,
		"internal_cost_micros": stats.InternalCostMicros,
		"estimated_count":      stats.EstimatedCount,
	}
	for field, value := range fields {
		if value == 0 {
			continue
		}
		if err := w.redis.HIncrBy(ctx, key, field, value).Err(); err != nil {
			return err
		}
	}
	return nil
}

func statsTTL(now time.Time) time.Duration {
	end := time.Date(now.Year(), now.Month(), now.Day()+3, 0, 0, 0, 0, now.Location())
	return end.Sub(now)
}
