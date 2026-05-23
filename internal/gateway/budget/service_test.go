package budget

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

func TestPeriodKey(t *testing.T) {
	now := time.Date(2026, 5, 21, 10, 30, 0, 0, time.UTC)

	assert.Equal(t, "20260521", PeriodKey("daily", now))
	assert.Equal(t, "202605", PeriodKey("monthly", now))
	assert.Equal(t, "2026", PeriodKey("yearly", now))
	assert.Equal(t, "total", PeriodKey("total", now))
}

func TestReserveRejectsWithoutMutatingWhenAnyBlockPolicyExceeded(t *testing.T) {
	redisClient := newFakeBudgetRedis()
	store := &fakeReservationStore{}
	service := NewService(store, redisClient, fixedBudgetTime())
	policies := []PolicyReservation{
		{PolicyID: uuid.New(), PeriodKey: "20260521", LimitTokens: 100, LimitCostMicros: 0, EstimatedTokens: 20, EstimatedCostMicros: 0},
		{PolicyID: uuid.New(), PeriodKey: "20260521", LimitTokens: 10, LimitCostMicros: 0, EstimatedTokens: 20, EstimatedCostMicros: 0},
	}

	_, err := service.Reserve(context.Background(), ReserveInput{
		RequestID:           "req-1",
		KeyID:               uuid.New(),
		UserID:              uuid.New(),
		EstimatedTokens:     20,
		EstimatedCostMicros: 0,
		Policies:            policies,
	})

	require.ErrorIs(t, err, ErrBudgetExceeded)
	assert.Empty(t, redisClient.values)
	assert.Empty(t, store.reservations)
}

func TestReservePersistsReservationAndFinalizeIsIdempotent(t *testing.T) {
	redisClient := newFakeBudgetRedis()
	store := &fakeReservationStore{}
	service := NewService(store, redisClient, fixedBudgetTime())
	policyID := uuid.New()
	input := ReserveInput{
		RequestID:           "req-1",
		KeyID:               uuid.New(),
		UserID:              uuid.New(),
		EstimatedTokens:     20,
		EstimatedCostMicros: 2000,
		Policies: []PolicyReservation{{
			PolicyID:            policyID,
			PeriodKey:           "20260521",
			LimitTokens:         100,
			LimitCostMicros:     10000,
			EstimatedTokens:     20,
			EstimatedCostMicros: 2000,
		}},
	}

	reservation, err := service.Reserve(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, "reserved", reservation.Status)
	assert.EqualValues(t, 20, redisClient.values[budgetKey(policyID, "20260521", "reserved_tokens")])
	assert.EqualValues(t, 2000, redisClient.values[budgetKey(policyID, "20260521", "reserved_cost_micros")])

	err = service.Finalize(context.Background(), "req-1", 12, 1200)
	require.NoError(t, err)
	assert.EqualValues(t, 0, redisClient.values[budgetKey(policyID, "20260521", "reserved_tokens")])
	assert.EqualValues(t, 0, redisClient.values[budgetKey(policyID, "20260521", "reserved_cost_micros")])
	assert.EqualValues(t, 12, redisClient.values[budgetKey(policyID, "20260521", "used_tokens")])
	assert.EqualValues(t, 1200, redisClient.values[budgetKey(policyID, "20260521", "used_cost_micros")])

	err = service.Finalize(context.Background(), "req-1", 12, 1200)
	require.NoError(t, err)
	assert.EqualValues(t, 12, redisClient.values[budgetKey(policyID, "20260521", "used_tokens")])
	assert.EqualValues(t, 1200, redisClient.values[budgetKey(policyID, "20260521", "used_cost_micros")])
	assert.Equal(t, "finalized", store.reservations["req-1"].Status)
}

func TestReserveReturnsExistingReservationWithoutRedisMutation(t *testing.T) {
	redisClient := newFakeBudgetRedis()
	store := &fakeReservationStore{}
	service := NewService(store, redisClient, fixedBudgetTime())
	policyID := uuid.New()
	input := ReserveInput{
		RequestID:           "req-1",
		KeyID:               uuid.New(),
		UserID:              uuid.New(),
		EstimatedTokens:     20,
		EstimatedCostMicros: 2000,
		Policies: []PolicyReservation{{
			PolicyID:            policyID,
			PeriodKey:           "20260521",
			LimitTokens:         100,
			LimitCostMicros:     10000,
			EstimatedTokens:     20,
			EstimatedCostMicros: 2000,
		}},
	}
	reservation, err := service.Reserve(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, "reserved", reservation.Status)
	require.NoError(t, service.Finalize(context.Background(), "req-1", 12, 1200))
	beforeValues := copyBudgetValues(redisClient.values)
	delete(redisClient.hashes, requestKey("req-1"))

	reservation, err = service.Reserve(context.Background(), input)

	require.NoError(t, err)
	assert.Equal(t, "finalized", reservation.Status)
	assert.Equal(t, beforeValues, redisClient.values)
	assert.Empty(t, redisClient.hashes[requestKey("req-1")])
}

func TestCancelReleasesReservedBudget(t *testing.T) {
	redisClient := newFakeBudgetRedis()
	store := &fakeReservationStore{}
	service := NewService(store, redisClient, fixedBudgetTime())
	policyID := uuid.New()
	_, err := service.Reserve(context.Background(), ReserveInput{
		RequestID:       "req-1",
		KeyID:           uuid.New(),
		UserID:          uuid.New(),
		EstimatedTokens: 20,
		Policies: []PolicyReservation{{
			PolicyID:        policyID,
			PeriodKey:       "20260521",
			LimitTokens:     100,
			EstimatedTokens: 20,
		}},
	})
	require.NoError(t, err)

	err = service.Cancel(context.Background(), "req-1")

	require.NoError(t, err)
	assert.EqualValues(t, 0, redisClient.values[budgetKey(policyID, "20260521", "reserved_tokens")])
	assert.Equal(t, "cancelled", store.reservations["req-1"].Status)
}

type fakeReservationStore struct {
	reservations map[string]db.BudgetReservation
}

func (s *fakeReservationStore) CreateBudgetReservation(ctx context.Context, arg db.CreateBudgetReservationParams) (db.BudgetReservation, error) {
	if s.reservations == nil {
		s.reservations = make(map[string]db.BudgetReservation)
	}
	if existing, ok := s.reservations[arg.RequestID]; ok {
		return existing, nil
	}
	reservation := db.BudgetReservation{
		RequestID:           arg.RequestID,
		KeyID:               arg.KeyID,
		UserID:              arg.UserID,
		Reservations:        arg.Reservations,
		EstimatedTokens:     arg.EstimatedTokens,
		EstimatedCostMicros: arg.EstimatedCostMicros,
		Status:              "reserved",
	}
	s.reservations[arg.RequestID] = reservation
	return reservation, nil
}

func (s *fakeReservationStore) GetBudgetReservation(ctx context.Context, requestID string) (db.BudgetReservation, error) {
	reservation, ok := s.reservations[requestID]
	if !ok {
		return db.BudgetReservation{}, pgx.ErrNoRows
	}
	return reservation, nil
}

func (s *fakeReservationStore) FinalizeBudgetReservation(ctx context.Context, arg db.FinalizeBudgetReservationParams) error {
	reservation := s.reservations[arg.RequestID]
	if reservation.Status != "reserved" {
		return nil
	}
	reservation.Status = "finalized"
	reservation.ActualTokens = arg.ActualTokens
	reservation.ActualCostMicros = arg.ActualCostMicros
	s.reservations[arg.RequestID] = reservation
	return nil
}

func (s *fakeReservationStore) CancelBudgetReservation(ctx context.Context, requestID string) error {
	reservation := s.reservations[requestID]
	if reservation.Status != "reserved" {
		return nil
	}
	reservation.Status = "cancelled"
	s.reservations[requestID] = reservation
	return nil
}

type fakeBudgetRedis struct {
	values map[string]int64
	hashes map[string]map[string]string
}

func newFakeBudgetRedis() *fakeBudgetRedis {
	return &fakeBudgetRedis{
		values: make(map[string]int64),
		hashes: make(map[string]map[string]string),
	}
}

func (r *fakeBudgetRedis) Eval(ctx context.Context, script string, keys []string, args ...interface{}) *redis.Cmd {
	switch script {
	case reserveScript:
		var items []reservationDetail
		if err := json.Unmarshal([]byte(args[0].(string)), &items); err != nil {
			return redis.NewCmdResult(nil, err)
		}
		for _, item := range items {
			usedTokens := r.values[budgetKey(item.PolicyID, item.PeriodKey, "used_tokens")]
			reservedTokens := r.values[budgetKey(item.PolicyID, item.PeriodKey, "reserved_tokens")]
			usedCost := r.values[budgetKey(item.PolicyID, item.PeriodKey, "used_cost_micros")]
			reservedCost := r.values[budgetKey(item.PolicyID, item.PeriodKey, "reserved_cost_micros")]
			if item.LimitTokens > 0 && usedTokens+reservedTokens+item.EstimatedTokens > item.LimitTokens {
				return redis.NewCmdResult(int64(0), nil)
			}
			if item.LimitCostMicros > 0 && usedCost+reservedCost+item.EstimatedCostMicros > item.LimitCostMicros {
				return redis.NewCmdResult(int64(0), nil)
			}
		}
		for _, item := range items {
			r.values[budgetKey(item.PolicyID, item.PeriodKey, "reserved_tokens")] += item.EstimatedTokens
			r.values[budgetKey(item.PolicyID, item.PeriodKey, "reserved_cost_micros")] += item.EstimatedCostMicros
		}
		r.hashes[keys[0]] = map[string]string{"status": "reserved"}
		return redis.NewCmdResult(int64(1), nil)
	case finalizeScript:
		var items []reservationDetail
		if err := json.Unmarshal([]byte(args[0].(string)), &items); err != nil {
			return redis.NewCmdResult(nil, err)
		}
		actualTokens := args[1].(int64)
		actualCost := args[2].(int64)
		for _, item := range items {
			r.values[budgetKey(item.PolicyID, item.PeriodKey, "reserved_tokens")] -= item.EstimatedTokens
			r.values[budgetKey(item.PolicyID, item.PeriodKey, "reserved_cost_micros")] -= item.EstimatedCostMicros
			r.values[budgetKey(item.PolicyID, item.PeriodKey, "used_tokens")] += actualTokens
			r.values[budgetKey(item.PolicyID, item.PeriodKey, "used_cost_micros")] += actualCost
		}
		r.hashes[keys[0]]["status"] = "finalized"
		return redis.NewCmdResult(int64(1), nil)
	case cancelScript:
		var items []reservationDetail
		if err := json.Unmarshal([]byte(args[0].(string)), &items); err != nil {
			return redis.NewCmdResult(nil, err)
		}
		for _, item := range items {
			r.values[budgetKey(item.PolicyID, item.PeriodKey, "reserved_tokens")] -= item.EstimatedTokens
			r.values[budgetKey(item.PolicyID, item.PeriodKey, "reserved_cost_micros")] -= item.EstimatedCostMicros
		}
		r.hashes[keys[0]]["status"] = "cancelled"
		return redis.NewCmdResult(int64(1), nil)
	default:
		return redis.NewCmdResult(nil, nil)
	}
}

func (r *fakeBudgetRedis) HGetAll(ctx context.Context, key string) *redis.MapStringStringCmd {
	return redis.NewMapStringStringResult(r.hashes[key], nil)
}

func (r *fakeBudgetRedis) Expire(ctx context.Context, key string, expiration time.Duration) *redis.BoolCmd {
	return redis.NewBoolResult(true, nil)
}

func fixedBudgetTime() time.Time {
	return time.Date(2026, 5, 21, 10, 30, 0, 0, time.UTC)
}

func copyBudgetValues(values map[string]int64) map[string]int64 {
	out := make(map[string]int64, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}

func pgUUID(id uuid.UUID) pgtype.UUID {
	return repo.ToPgUUID(id)
}

var _ = pgUUID
