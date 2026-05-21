package circuitbreaker

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

func TestFailuresOpenCircuitAndRejectRequests(t *testing.T) {
	providerID := uuid.New()
	redisClient := newFakeCircuitRedis()
	store := &fakeCircuitStore{}
	breaker := NewBreaker(redisClient, store, Config{
		FailureThreshold:  2,
		FailureWindow:     30 * time.Second,
		OpenDuration:      30 * time.Second,
		HalfOpenSuccesses: 2,
	}, time.Date(2026, 5, 21, 10, 0, 0, 0, time.UTC))

	allowed, err := breaker.Allow(context.Background(), providerID)
	require.NoError(t, err)
	assert.True(t, allowed)

	require.NoError(t, breaker.RecordFailure(context.Background(), providerID, "500"))
	require.NoError(t, breaker.RecordFailure(context.Background(), providerID, "500"))

	allowed, err = breaker.Allow(context.Background(), providerID)
	require.NoError(t, err)
	assert.False(t, allowed)
	assert.Equal(t, "open", redisClient.strings[stateKey(providerID)])
	assert.Equal(t, []string{"open"}, store.states)
	require.Len(t, store.events, 1)
	assert.Equal(t, "open", store.events[0].NewState)
}

func TestHalfOpenSuccessesCloseCircuit(t *testing.T) {
	providerID := uuid.New()
	redisClient := newFakeCircuitRedis()
	store := &fakeCircuitStore{}
	now := time.Date(2026, 5, 21, 10, 0, 0, 0, time.UTC)
	breaker := NewBreaker(redisClient, store, Config{
		FailureThreshold:  1,
		FailureWindow:     30 * time.Second,
		OpenDuration:      30 * time.Second,
		HalfOpenSuccesses: 2,
	}, now)

	require.NoError(t, breaker.RecordFailure(context.Background(), providerID, "500"))
	breaker.SetNow(now.Add(31 * time.Second))
	allowed, err := breaker.Allow(context.Background(), providerID)
	require.NoError(t, err)
	assert.True(t, allowed)
	assert.Equal(t, "half_open", redisClient.strings[stateKey(providerID)])

	require.NoError(t, breaker.RecordSuccess(context.Background(), providerID))
	assert.Equal(t, "half_open", redisClient.strings[stateKey(providerID)])
	require.NoError(t, breaker.RecordSuccess(context.Background(), providerID))

	assert.Equal(t, "closed", redisClient.strings[stateKey(providerID)])
	assert.Equal(t, []string{"open", "half_open", "closed"}, store.states)
}

func TestHalfOpenFailureReopensCircuit(t *testing.T) {
	providerID := uuid.New()
	redisClient := newFakeCircuitRedis()
	store := &fakeCircuitStore{}
	now := time.Date(2026, 5, 21, 10, 0, 0, 0, time.UTC)
	breaker := NewBreaker(redisClient, store, Config{
		FailureThreshold:  1,
		FailureWindow:     30 * time.Second,
		OpenDuration:      30 * time.Second,
		HalfOpenSuccesses: 2,
	}, now)

	require.NoError(t, breaker.RecordFailure(context.Background(), providerID, "500"))
	breaker.SetNow(now.Add(31 * time.Second))
	allowed, err := breaker.Allow(context.Background(), providerID)
	require.NoError(t, err)
	require.True(t, allowed)
	require.NoError(t, breaker.RecordFailure(context.Background(), providerID, "500"))

	assert.Equal(t, "open", redisClient.strings[stateKey(providerID)])
	assert.Equal(t, []string{"open", "half_open", "open"}, store.states)
}

type fakeCircuitStore struct {
	states []string
	events []db.ProviderHealthEvent
}

func (s *fakeCircuitStore) UpdateProviderCircuitState(ctx context.Context, arg db.UpdateProviderCircuitStateParams) error {
	s.states = append(s.states, arg.CircuitState)
	return nil
}

func (s *fakeCircuitStore) InsertProviderHealthEvent(ctx context.Context, arg db.InsertProviderHealthEventParams) (db.ProviderHealthEvent, error) {
	event := db.ProviderHealthEvent{
		ProviderID: arg.ProviderID,
		OldState:   arg.OldState,
		NewState:   arg.NewState,
		Reason:     arg.Reason,
	}
	s.events = append(s.events, event)
	return event, nil
}

type fakeCircuitRedis struct {
	strings map[string]string
	values  map[string]int64
}

func newFakeCircuitRedis() *fakeCircuitRedis {
	return &fakeCircuitRedis{
		strings: make(map[string]string),
		values:  make(map[string]int64),
	}
}

func (r *fakeCircuitRedis) Get(ctx context.Context, key string) *redis.StringCmd {
	value, ok := r.strings[key]
	if !ok {
		return redis.NewStringResult("", redis.Nil)
	}
	return redis.NewStringResult(value, nil)
}

func (r *fakeCircuitRedis) Set(ctx context.Context, key string, value interface{}, expiration time.Duration) *redis.StatusCmd {
	r.strings[key] = value.(string)
	return redis.NewStatusResult("OK", nil)
}

func (r *fakeCircuitRedis) Incr(ctx context.Context, key string) *redis.IntCmd {
	r.values[key]++
	return redis.NewIntResult(r.values[key], nil)
}

func (r *fakeCircuitRedis) Del(ctx context.Context, keys ...string) *redis.IntCmd {
	for _, key := range keys {
		delete(r.strings, key)
		delete(r.values, key)
	}
	return redis.NewIntResult(int64(len(keys)), nil)
}

func (r *fakeCircuitRedis) Expire(ctx context.Context, key string, expiration time.Duration) *redis.BoolCmd {
	return redis.NewBoolResult(true, nil)
}

func (r *fakeCircuitRedis) GetInt(key string) int64 {
	raw, ok := r.strings[key]
	if !ok {
		return r.values[key]
	}
	value, _ := strconv.ParseInt(raw, 10, 64)
	return value
}

func circuitPgUUID(id uuid.UUID) pgtype.UUID {
	return repo.ToPgUUID(id)
}

var _ = circuitPgUUID
