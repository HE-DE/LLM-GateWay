package circuitbreaker

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/redis/go-redis/v9"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

const (
	StateClosed   = "closed"
	StateOpen     = "open"
	StateHalfOpen = "half_open"
)

type redisClient interface {
	Get(ctx context.Context, key string) *redis.StringCmd
	Set(ctx context.Context, key string, value interface{}, expiration time.Duration) *redis.StatusCmd
	Incr(ctx context.Context, key string) *redis.IntCmd
	Del(ctx context.Context, keys ...string) *redis.IntCmd
	Expire(ctx context.Context, key string, expiration time.Duration) *redis.BoolCmd
}

type Store interface {
	UpdateProviderCircuitState(ctx context.Context, arg db.UpdateProviderCircuitStateParams) error
	InsertProviderHealthEvent(ctx context.Context, arg db.InsertProviderHealthEventParams) (db.ProviderHealthEvent, error)
}

type Config struct {
	FailureThreshold  int64
	FailureWindow     time.Duration
	OpenDuration      time.Duration
	HalfOpenSuccesses int64
}

type Breaker struct {
	redis redisClient
	store Store
	cfg   Config
	now   func() time.Time
}

func NewBreaker(redisClient redisClient, store Store, cfg Config, now time.Time) *Breaker {
	cfg = normalizeConfig(cfg)
	return &Breaker{
		redis: redisClient,
		store: store,
		cfg:   cfg,
		now: func() time.Time {
			return now
		},
	}
}

func NewRuntimeBreaker(redisClient redisClient, store Store, cfg Config) *Breaker {
	cfg = normalizeConfig(cfg)
	return &Breaker{
		redis: redisClient,
		store: store,
		cfg:   cfg,
		now:   time.Now,
	}
}

func (b *Breaker) SetNow(now time.Time) {
	b.now = func() time.Time {
		return now
	}
}

func (b *Breaker) Allow(ctx context.Context, providerID uuid.UUID) (bool, error) {
	state, err := b.state(ctx, providerID)
	if err != nil {
		return false, err
	}
	if state != StateOpen {
		return true, nil
	}
	openedAt, err := b.openedAt(ctx, providerID)
	if err != nil {
		return false, err
	}
	if b.now().Sub(openedAt) < b.cfg.OpenDuration {
		return false, nil
	}
	if err := b.transition(ctx, providerID, StateOpen, StateHalfOpen, "open_duration_elapsed"); err != nil {
		return false, err
	}
	return true, nil
}

func (b *Breaker) RecordFailure(ctx context.Context, providerID uuid.UUID, reason string) error {
	state, err := b.state(ctx, providerID)
	if err != nil {
		return err
	}
	if state == StateHalfOpen {
		return b.open(ctx, providerID, StateHalfOpen, reason)
	}
	count, err := b.redis.Incr(ctx, failuresKey(providerID)).Result()
	if err != nil {
		return err
	}
	if count == 1 {
		if err := b.redis.Expire(ctx, failuresKey(providerID), b.cfg.FailureWindow).Err(); err != nil {
			return err
		}
	}
	if count >= b.cfg.FailureThreshold {
		return b.open(ctx, providerID, state, reason)
	}
	return nil
}

func (b *Breaker) RecordSuccess(ctx context.Context, providerID uuid.UUID) error {
	state, err := b.state(ctx, providerID)
	if err != nil {
		return err
	}
	switch state {
	case StateHalfOpen:
		count, err := b.redis.Incr(ctx, halfOpenSuccessesKey(providerID)).Result()
		if err != nil {
			return err
		}
		if count >= b.cfg.HalfOpenSuccesses {
			return b.transition(ctx, providerID, StateHalfOpen, StateClosed, "half_open_success")
		}
	case StateClosed:
		return b.redis.Del(ctx, failuresKey(providerID)).Err()
	}
	return nil
}

func (b *Breaker) open(ctx context.Context, providerID uuid.UUID, oldState string, reason string) error {
	if err := b.redis.Set(ctx, openedAtKey(providerID), strconv.FormatInt(b.now().Unix(), 10), 0).Err(); err != nil {
		return err
	}
	return b.transition(ctx, providerID, oldState, StateOpen, reason)
}

func (b *Breaker) transition(ctx context.Context, providerID uuid.UUID, oldState string, newState string, reason string) error {
	if err := b.redis.Set(ctx, stateKey(providerID), newState, 0).Err(); err != nil {
		return err
	}
	switch newState {
	case StateClosed:
		if err := b.redis.Del(ctx, failuresKey(providerID), openedAtKey(providerID), halfOpenSuccessesKey(providerID)).Err(); err != nil {
			return err
		}
	case StateHalfOpen:
		if err := b.redis.Del(ctx, halfOpenSuccessesKey(providerID)).Err(); err != nil {
			return err
		}
	}

	pgProviderID := repo.ToPgUUID(providerID)
	if err := b.store.UpdateProviderCircuitState(ctx, db.UpdateProviderCircuitStateParams{
		ID:           pgProviderID,
		CircuitState: newState,
	}); err != nil {
		return err
	}
	var oldStatePtr *string
	if oldState != "" {
		oldStatePtr = &oldState
	}
	_, err := b.store.InsertProviderHealthEvent(ctx, db.InsertProviderHealthEventParams{
		ProviderID: pgProviderID,
		OldState:   oldStatePtr,
		NewState:   newState,
		Reason:     reason,
	})
	return err
}

func (b *Breaker) state(ctx context.Context, providerID uuid.UUID) (string, error) {
	state, err := b.redis.Get(ctx, stateKey(providerID)).Result()
	if errors.Is(err, redis.Nil) {
		return StateClosed, nil
	}
	return state, err
}

func (b *Breaker) openedAt(ctx context.Context, providerID uuid.UUID) (time.Time, error) {
	raw, err := b.redis.Get(ctx, openedAtKey(providerID)).Result()
	if errors.Is(err, redis.Nil) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	seconds, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(seconds, 0), nil
}

func normalizeConfig(cfg Config) Config {
	if cfg.FailureThreshold <= 0 {
		cfg.FailureThreshold = 5
	}
	if cfg.FailureWindow <= 0 {
		cfg.FailureWindow = 30 * time.Second
	}
	if cfg.OpenDuration <= 0 {
		cfg.OpenDuration = 30 * time.Second
	}
	if cfg.HalfOpenSuccesses <= 0 {
		cfg.HalfOpenSuccesses = 2
	}
	return cfg
}

func stateKey(providerID uuid.UUID) string {
	return fmt.Sprintf("circuit:provider:%s:state", providerID.String())
}

func failuresKey(providerID uuid.UUID) string {
	return fmt.Sprintf("circuit:provider:%s:failures", providerID.String())
}

func openedAtKey(providerID uuid.UUID) string {
	return fmt.Sprintf("circuit:provider:%s:opened_at", providerID.String())
}

func halfOpenSuccessesKey(providerID uuid.UUID) string {
	return fmt.Sprintf("circuit:provider:%s:half_open_successes", providerID.String())
}

func pgProviderID(id uuid.UUID) pgtype.UUID {
	return repo.ToPgUUID(id)
}

var _ = pgProviderID
