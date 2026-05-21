package stats

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriterIncrementsTodayStatsAndSetsTTL(t *testing.T) {
	client := newFakeStatsRedis()
	now := time.Date(2026, 5, 21, 10, 0, 0, 0, time.UTC)
	writer := NewWriter(client, now)
	keyID := uuid.New()
	userID := uuid.New()
	modelID := uuid.New()

	err := writer.Record(context.Background(), UsageStats{
		KeyID:              keyID,
		UserID:             userID,
		ModelID:            modelID,
		RequestCount:       1,
		SuccessCount:       1,
		InputTokens:        3,
		OutputTokens:       5,
		TotalTokens:        8,
		InternalCostMicros: 100,
	})

	require.NoError(t, err)
	assert.EqualValues(t, 1, client.hashes["stats:today:global"]["request_count"])
	assert.EqualValues(t, 8, client.hashes["stats:today:key:"+keyID.String()]["total_tokens"])
	assert.EqualValues(t, 100, client.hashes["stats:today:user:"+userID.String()]["internal_cost_micros"])
	assert.EqualValues(t, 1, client.hashes["stats:today:model:"+modelID.String()]["success_count"])
	assert.Greater(t, client.ttls["stats:today:global"], 48*time.Hour)
}

type fakeStatsRedis struct {
	hashes map[string]map[string]int64
	ttls   map[string]time.Duration
}

func newFakeStatsRedis() *fakeStatsRedis {
	return &fakeStatsRedis{
		hashes: make(map[string]map[string]int64),
		ttls:   make(map[string]time.Duration),
	}
}

func (r *fakeStatsRedis) HIncrBy(ctx context.Context, key, field string, incr int64) *redis.IntCmd {
	if r.hashes[key] == nil {
		r.hashes[key] = make(map[string]int64)
	}
	r.hashes[key][field] += incr
	return redis.NewIntResult(r.hashes[key][field], nil)
}

func (r *fakeStatsRedis) Expire(ctx context.Context, key string, expiration time.Duration) *redis.BoolCmd {
	r.ttls[key] = expiration
	return redis.NewBoolResult(true, nil)
}
