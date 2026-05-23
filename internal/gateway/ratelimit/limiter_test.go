package ratelimit

import (
	"context"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAllowRPMRejectsWhenLimitExceeded(t *testing.T) {
	client := newFakeRedis()
	limiter := NewLimiter(client, time.Date(2026, 5, 21, 10, 2, 0, 0, time.UTC))

	allowed, count, err := limiter.AllowRPM(context.Background(), "key-1", 2)
	require.NoError(t, err)
	assert.True(t, allowed)
	assert.EqualValues(t, 1, count)

	allowed, count, err = limiter.AllowRPM(context.Background(), "key-1", 2)
	require.NoError(t, err)
	assert.True(t, allowed)
	assert.EqualValues(t, 2, count)

	allowed, count, err = limiter.AllowRPM(context.Background(), "key-1", 2)
	require.NoError(t, err)
	assert.False(t, allowed)
	assert.EqualValues(t, 3, count)
	assert.Equal(t, 2*time.Minute, client.ttls["ratelimit:key:key-1:rpm:202605211002"])
}

func TestAcquireConcurrencyRejectsAndReleaseDecrements(t *testing.T) {
	client := newFakeRedis()
	limiter := NewLimiter(client, time.Date(2026, 5, 21, 10, 2, 0, 0, time.UTC))

	allowed, release, err := limiter.AcquireConcurrency(context.Background(), "key-1", 1)
	require.NoError(t, err)
	require.True(t, allowed)
	assert.Equal(t, 10*time.Minute, client.ttls["ratelimit:key:key-1:concurrent"])

	allowed, secondRelease, err := limiter.AcquireConcurrency(context.Background(), "key-1", 1)
	require.NoError(t, err)
	assert.False(t, allowed)
	assert.Nil(t, secondRelease)

	require.NoError(t, release(context.Background()))
	assert.EqualValues(t, 0, client.values["ratelimit:key:key-1:concurrent"])

	allowed, release, err = limiter.AcquireConcurrency(context.Background(), "key-1", 1)
	require.NoError(t, err)
	assert.True(t, allowed)
	require.NoError(t, release(context.Background()))
}

func TestRecordTPMReturnsWhetherLimitExceeded(t *testing.T) {
	client := newFakeRedis()
	limiter := NewLimiter(client, time.Date(2026, 5, 21, 10, 2, 0, 0, time.UTC))

	allowed, total, err := limiter.RecordTPM(context.Background(), "key-1", 30, 100)
	require.NoError(t, err)
	assert.True(t, allowed)
	assert.EqualValues(t, 30, total)

	allowed, total, err = limiter.RecordTPM(context.Background(), "key-1", 80, 100)
	require.NoError(t, err)
	assert.False(t, allowed)
	assert.EqualValues(t, 110, total)
	assert.Equal(t, 2*time.Minute, client.ttls["ratelimit:key:key-1:tpm:202605211002"])
}

func TestReserveTPMRejectsWithoutMutationAndAdjustsToActual(t *testing.T) {
	client := newFakeRedis()
	limiter := NewLimiter(client, time.Date(2026, 5, 21, 10, 2, 0, 0, time.UTC))

	allowed, total, err := limiter.ReserveTPM(context.Background(), "key-1", 30, 100)
	require.NoError(t, err)
	assert.True(t, allowed)
	assert.EqualValues(t, 30, total)
	assert.EqualValues(t, 30, client.values["ratelimit:key:key-1:tpm:202605211002"])
	assert.Equal(t, 2*time.Minute, client.ttls["ratelimit:key:key-1:tpm:202605211002"])

	allowed, total, err = limiter.ReserveTPM(context.Background(), "key-1", 80, 100)
	require.NoError(t, err)
	assert.False(t, allowed)
	assert.EqualValues(t, 0, total)
	assert.EqualValues(t, 30, client.values["ratelimit:key:key-1:tpm:202605211002"])

	require.NoError(t, limiter.AdjustTPM(context.Background(), "key-1", -20))
	assert.EqualValues(t, 10, client.values["ratelimit:key:key-1:tpm:202605211002"])
}

type fakeRedis struct {
	values map[string]int64
	ttls   map[string]time.Duration
}

func newFakeRedis() *fakeRedis {
	return &fakeRedis{
		values: make(map[string]int64),
		ttls:   make(map[string]time.Duration),
	}
}

func (r *fakeRedis) Incr(ctx context.Context, key string) *redis.IntCmd {
	r.values[key]++
	return redis.NewIntResult(r.values[key], nil)
}

func (r *fakeRedis) IncrBy(ctx context.Context, key string, value int64) *redis.IntCmd {
	r.values[key] += value
	return redis.NewIntResult(r.values[key], nil)
}

func (r *fakeRedis) Expire(ctx context.Context, key string, expiration time.Duration) *redis.BoolCmd {
	r.ttls[key] = expiration
	return redis.NewBoolResult(true, nil)
}

func (r *fakeRedis) Eval(ctx context.Context, script string, keys []string, args ...interface{}) *redis.Cmd {
	switch script {
	case acquireConcurrencyScript:
		limit := args[0].(int)
		if r.values[keys[0]] >= int64(limit) {
			return redis.NewCmdResult(int64(0), nil)
		}
		r.values[keys[0]]++
		r.ttls[keys[0]] = time.Duration(args[1].(int)) * time.Second
		return redis.NewCmdResult(int64(1), nil)
	case releaseConcurrencyScript:
		if r.values[keys[0]] <= 1 {
			r.values[keys[0]] = 0
			return redis.NewCmdResult(int64(0), nil)
		}
		r.values[keys[0]]--
		return redis.NewCmdResult(r.values[keys[0]], nil)
	case reserveTPMScript:
		tokens := args[0].(int64)
		limit := args[1].(int64)
		current := r.values[keys[0]]
		if limit > 0 && current+tokens > limit {
			return redis.NewCmdResult(int64(-1), nil)
		}
		r.values[keys[0]] += tokens
		if current == 0 {
			r.ttls[keys[0]] = time.Duration(args[2].(int)) * time.Second
		}
		return redis.NewCmdResult(r.values[keys[0]], nil)
	default:
		return redis.NewCmdResult(nil, nil)
	}
}
