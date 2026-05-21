package ratelimit

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	minuteWindowTTL        = 2 * time.Minute
	concurrencyFallbackTTL = 10 * time.Minute

	acquireConcurrencyScript = `
local current = tonumber(redis.call("GET", KEYS[1]) or "0")
local limit = tonumber(ARGV[1])
if current >= limit then
  return 0
end
redis.call("INCR", KEYS[1])
redis.call("EXPIRE", KEYS[1], tonumber(ARGV[2]))
return 1
`
	releaseConcurrencyScript = `
local current = tonumber(redis.call("GET", KEYS[1]) or "0")
if current <= 1 then
  redis.call("DEL", KEYS[1])
  return 0
end
return redis.call("DECR", KEYS[1])
`
)

type redisClient interface {
	Incr(ctx context.Context, key string) *redis.IntCmd
	IncrBy(ctx context.Context, key string, value int64) *redis.IntCmd
	Expire(ctx context.Context, key string, expiration time.Duration) *redis.BoolCmd
	Eval(ctx context.Context, script string, keys []string, args ...interface{}) *redis.Cmd
}

type Limiter struct {
	client redisClient
	now    func() time.Time
}

func NewLimiter(client redisClient, now time.Time) *Limiter {
	return &Limiter{
		client: client,
		now: func() time.Time {
			return now
		},
	}
}

func NewRuntimeLimiter(client redisClient) *Limiter {
	return &Limiter{
		client: client,
		now:    time.Now,
	}
}

func (l *Limiter) AllowRPM(ctx context.Context, keyID string, limit int32) (bool, int64, error) {
	if limit <= 0 {
		return true, 0, nil
	}
	key := l.minuteKey("rpm", keyID)
	count, err := l.client.Incr(ctx, key).Result()
	if err != nil {
		return false, 0, err
	}
	if count == 1 {
		if err := l.client.Expire(ctx, key, minuteWindowTTL).Err(); err != nil {
			return false, 0, err
		}
	}
	return count <= int64(limit), count, nil
}

func (l *Limiter) AcquireConcurrency(ctx context.Context, keyID string, limit int32) (bool, func(context.Context) error, error) {
	if limit <= 0 {
		return true, func(context.Context) error { return nil }, nil
	}
	key := fmt.Sprintf("ratelimit:key:%s:concurrent", keyID)
	result, err := l.client.Eval(ctx, acquireConcurrencyScript, []string{key}, int(limit), int(concurrencyFallbackTTL.Seconds())).Int64()
	if err != nil {
		return false, nil, err
	}
	if result != 1 {
		return false, nil, nil
	}
	return true, func(releaseCtx context.Context) error {
		return l.client.Eval(releaseCtx, releaseConcurrencyScript, []string{key}).Err()
	}, nil
}

func (l *Limiter) RecordTPM(ctx context.Context, keyID string, tokens int64, limit int32) (bool, int64, error) {
	if tokens <= 0 {
		return true, 0, nil
	}
	key := l.minuteKey("tpm", keyID)
	total, err := l.client.IncrBy(ctx, key, tokens).Result()
	if err != nil {
		return false, 0, err
	}
	if total == tokens {
		if err := l.client.Expire(ctx, key, minuteWindowTTL).Err(); err != nil {
			return false, 0, err
		}
	}
	if limit <= 0 {
		return true, total, nil
	}
	return total <= int64(limit), total, nil
}

func (l *Limiter) minuteKey(kind string, keyID string) string {
	return fmt.Sprintf("ratelimit:key:%s:%s:%s", keyID, kind, l.now().UTC().Format("200601021504"))
}
