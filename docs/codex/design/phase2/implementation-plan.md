# Phase 2 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the Phase 2 DeepSeek Gateway path with virtual Key auth, rate limit, budget reserve/finalize, usage accounting, reconciliation, aggregation, and Provider circuit breaking.

**Architecture:** Gateway remains stateless and uses PostgreSQL as the final ledger with Redis for fast auth cache, limits, budget runtime, circuit state, and realtime stats. Worker runs bounded ticker tasks with PostgreSQL watermarks and Redis locks. Control Plane only adds the minimum Provider, model, price, budget, and usage APIs needed to configure and verify the Gateway path.

**Tech Stack:** Go 1.25, Gin 1.12, pgx/sqlc, PostgreSQL 16, Redis 7.2, testcontainers-go, standard-library `net/http`, React/Vite existing frontend baseline.

---

## File Structure

Create:

- `internal/provider/interface.go` — Provider request/response/usage/error abstractions.
- `internal/provider/deepseek/client.go` — DeepSeek-compatible HTTP and SSE client.
- `internal/provider/deepseek/client_test.go` — Provider unit tests with `httptest`.
- `internal/gateway/middleware/request_id.go` — request_id extraction/generation.
- `internal/gateway/middleware/key_auth.go` — virtual Key auth and cache.
- `internal/gateway/ratelimit/limiter.go` — Key RPM/TPM/concurrency limiter.
- `internal/gateway/budget/service.go` — budget reserve/finalize service.
- `internal/gateway/budget/scripts.go` — Redis Lua scripts.
- `internal/gateway/usage/estimator.go` — conservative usage estimator.
- `internal/gateway/billing/calculator.go` — price lookup and cost calculation.
- `internal/gateway/circuitbreaker/breaker.go` — Provider circuit state machine.
- `internal/gateway/handler.go` — `/v1/chat/completions` and `/v1/models`.
- `internal/worker/aggregator.go` — usage to `daily_aggregates`.
- `internal/worker/reconciliation.go` — pending budget repair.
- `internal/worker/partition.go` — future usage partition creation.
- `internal/testutil/deepseek_mock.go` — mock DeepSeek server for integration tests.
- `migrations/000002_phase2_gateway_runtime.up.sql` — Phase 2 runtime tables.
- `migrations/000002_phase2_gateway_runtime.down.sql` — rollback.
- `queries/providers.sql` — Provider queries.
- `queries/models.sql` — Model queries.
- `queries/prices.sql` — Price queries.
- `queries/budgets.sql` — Budget queries.
- `queries/gateway_runtime.sql` — budget reservations, request logs, provider health events, aggregation marks.

Modify:

- `cmd/gateway/main.go` — wire Gateway middleware, Provider client, handler, Redis services.
- `cmd/control/main.go` — register minimal Provider/model/price/budget/usage APIs.
- `cmd/worker/main.go` — run aggregator, reconciliation, partition manager tickers.
- `internal/pkg/config/config.go` — add Gateway timeout/default estimate/circuit/budget config if needed.
- `queries/usage.sql` — add update reconciliation status, aggregation scans, today stats queries.
- `internal/db/*.sql.go` and `internal/db/models.go` — regenerate with sqlc.
- `internal/control/handler/key.go` — invalidate key auth cache after disable/revoke and optionally update permissions.
- `docker-compose.yml` — add mock DeepSeek service only if E2E smoke needs a local container; otherwise keep test-only mock in Go tests.
- `web/src/pages/Dashboard.tsx` and `web/src/api/client.ts` — optionally display minimal today usage/provider status.

Test:

- `internal/gateway/**/**_test.go`
- `internal/provider/deepseek/client_test.go`
- `internal/worker/*_integration_test.go`
- `internal/gateway/handler_integration_test.go`
- `internal/testutil/migration_test.go`

## Task 0: Phase 1 Baseline Verification

**Files:**
- Read: `docs/codex/design/phase1-fix/README.md`
- Read: `docs/codex/design/phase1-fix/testing-logic.md`

- [ ] **Step 1: Run current backend tests**

Run:

```bash
go test -race ./...
```

Expected: PASS.

- [ ] **Step 2: Run current integration tests**

Run:

```bash
go test -tags=integration ./...
```

Expected: PASS.

- [ ] **Step 3: Run frontend build**

Run:

```bash
npm ci --prefix web
npm run build --prefix web
```

Expected: PASS and `web/dist/index.html` exists.

- [ ] **Step 4: Run compose checks**

Run:

```bash
docker compose config --quiet
docker compose build
```

Expected: PASS.

- [ ] **Step 5: Stop if baseline fails**

If any command fails, fix Phase 1 baseline first. Do not start Phase 2 implementation until the existing foundation is green.

- [ ] **Step 6: Commit baseline-only fixes if needed**

Run only if Step 1-4 required fixes:

```bash
git add .
git commit -m "fix: restore phase1 baseline before phase2"
```

## Task 1: Add Phase 2 Runtime Schema and Queries

**Files:**
- Create: `migrations/000002_phase2_gateway_runtime.up.sql`
- Create: `migrations/000002_phase2_gateway_runtime.down.sql`
- Create: `queries/providers.sql`
- Create: `queries/models.sql`
- Create: `queries/prices.sql`
- Create: `queries/budgets.sql`
- Create: `queries/gateway_runtime.sql`
- Modify: `queries/usage.sql`
- Regenerate: `internal/db/*.sql.go`

- [ ] **Step 1: Write migration for runtime tables**

Create `migrations/000002_phase2_gateway_runtime.up.sql` with:

```sql
CREATE TABLE key_allowed_models (
    key_id UUID NOT NULL REFERENCES virtual_keys(id) ON DELETE CASCADE,
    model_id UUID NOT NULL REFERENCES models(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (key_id, model_id)
);

CREATE TABLE budget_reservations (
    request_id VARCHAR(64) PRIMARY KEY,
    key_id UUID NOT NULL REFERENCES virtual_keys(id),
    user_id UUID NOT NULL REFERENCES users(id),
    reservations JSONB NOT NULL,
    estimated_tokens BIGINT NOT NULL DEFAULT 0,
    estimated_cost_micros BIGINT NOT NULL DEFAULT 0,
    actual_tokens BIGINT,
    actual_cost_micros BIGINT,
    status VARCHAR(16) NOT NULL DEFAULT 'reserved'
        CHECK (status IN ('reserved', 'finalized', 'cancelled')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_budget_reservations_status_created
    ON budget_reservations(status, created_at);

CREATE TABLE gateway_request_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    request_id VARCHAR(64) NOT NULL,
    user_id UUID REFERENCES users(id),
    key_id UUID REFERENCES virtual_keys(id),
    provider_id UUID REFERENCES providers(id),
    model_id UUID REFERENCES models(id),
    status VARCHAR(16) NOT NULL
        CHECK (status IN ('rejected', 'error')),
    error_code VARCHAR(64) NOT NULL,
    http_status INT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_gateway_request_logs_created
    ON gateway_request_logs(created_at);

CREATE TABLE provider_health_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id UUID NOT NULL REFERENCES providers(id),
    old_state VARCHAR(16),
    new_state VARCHAR(16) NOT NULL
        CHECK (new_state IN ('closed', 'open', 'half_open')),
    reason VARCHAR(128) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_provider_health_events_provider_created
    ON provider_health_events(provider_id, created_at);

CREATE TABLE usage_aggregation_marks (
    usage_id UUID NOT NULL,
    usage_created_at TIMESTAMPTZ NOT NULL,
    task_name VARCHAR(64) NOT NULL DEFAULT 'aggregator',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (usage_id, usage_created_at, task_name)
);
```

- [ ] **Step 2: Write down migration**

Create `migrations/000002_phase2_gateway_runtime.down.sql`:

```sql
DROP TABLE IF EXISTS usage_aggregation_marks;
DROP TABLE IF EXISTS provider_health_events;
DROP TABLE IF EXISTS gateway_request_logs;
DROP TABLE IF EXISTS budget_reservations;
DROP TABLE IF EXISTS key_allowed_models;
```

- [ ] **Step 3: Add Provider queries**

Create `queries/providers.sql`:

```sql
-- name: CreateProvider :one
INSERT INTO providers (name, provider_type, base_url, api_key_encrypted, is_enabled, circuit_state)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetProviderByID :one
SELECT * FROM providers WHERE id = $1;

-- name: GetEnabledProviderByType :one
SELECT * FROM providers
WHERE provider_type = $1 AND is_enabled = true
ORDER BY created_at ASC
LIMIT 1;

-- name: ListProviders :many
SELECT * FROM providers ORDER BY created_at DESC LIMIT $1 OFFSET $2;

-- name: UpdateProviderCircuitState :exec
UPDATE providers SET circuit_state = $2, updated_at = now()
WHERE id = $1;
```

- [ ] **Step 4: Add Model queries**

Create `queries/models.sql`:

```sql
-- name: CreateModel :one
INSERT INTO models (provider_id, platform_name, upstream_name, is_enabled, max_context_tokens, max_output_tokens)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetModelByPlatformName :one
SELECT * FROM models WHERE platform_name = $1;

-- name: GetModelByID :one
SELECT * FROM models WHERE id = $1;

-- name: ListEnabledModels :many
SELECT * FROM models WHERE is_enabled = true ORDER BY platform_name ASC;

-- name: ListAllowedModelsForKey :many
SELECT m.*
FROM models m
LEFT JOIN key_allowed_models kam ON kam.model_id = m.id AND kam.key_id = $1
WHERE m.is_enabled = true
  AND (
      NOT EXISTS (SELECT 1 FROM key_allowed_models WHERE key_id = $1)
      OR kam.key_id IS NOT NULL
  )
ORDER BY m.platform_name ASC;
```

- [ ] **Step 5: Add Price queries**

Create `queries/prices.sql`:

```sql
-- name: CreateModelPrice :one
INSERT INTO model_prices (
    model_id, input_price_per_1k, output_price_per_1k,
    cache_hit_price_per_1k, cache_miss_price_per_1k,
    currency, effective_from, effective_until, version
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: GetActiveModelPrice :one
SELECT * FROM model_prices
WHERE model_id = $1
  AND effective_from <= $2
  AND (effective_until IS NULL OR effective_until > $2)
ORDER BY effective_from DESC, version DESC
LIMIT 1;
```

- [ ] **Step 6: Add Budget queries**

Create `queries/budgets.sql`:

```sql
-- name: CreateBudgetPolicy :one
INSERT INTO budget_policies (
    name, target_type, target_id, budget_type,
    limit_currency, limit_tokens, action_on_exceed, is_active
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: ListActiveBudgetPoliciesForTargets :many
SELECT * FROM budget_policies
WHERE is_active = true
  AND (
      target_type = 'global'
      OR (target_type = 'key' AND target_id = $1)
      OR (target_type = 'user' AND target_id = $2)
      OR (target_type = 'model' AND target_id = $3)
  )
ORDER BY target_type ASC, created_at ASC;

-- name: ListBudgetPolicies :many
SELECT * FROM budget_policies ORDER BY created_at DESC LIMIT $1 OFFSET $2;

-- name: UpdateBudgetPolicyActive :exec
UPDATE budget_policies SET is_active = $2, updated_at = now()
WHERE id = $1;
```

- [ ] **Step 7: Add runtime queries**

Create `queries/gateway_runtime.sql`:

```sql
-- name: CreateBudgetReservation :one
INSERT INTO budget_reservations (
    request_id, key_id, user_id, reservations,
    estimated_tokens, estimated_cost_micros, status
)
VALUES ($1, $2, $3, $4, $5, $6, 'reserved')
ON CONFLICT (request_id) DO UPDATE
SET updated_at = budget_reservations.updated_at
RETURNING *;

-- name: GetBudgetReservation :one
SELECT * FROM budget_reservations WHERE request_id = $1;

-- name: FinalizeBudgetReservation :exec
UPDATE budget_reservations
SET status = 'finalized',
    actual_tokens = $2,
    actual_cost_micros = $3,
    updated_at = now()
WHERE request_id = $1 AND status = 'reserved';

-- name: InsertGatewayRequestLog :one
INSERT INTO gateway_request_logs (
    request_id, user_id, key_id, provider_id, model_id,
    status, error_code, http_status
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: InsertProviderHealthEvent :one
INSERT INTO provider_health_events (provider_id, old_state, new_state, reason)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: MarkUsageAggregated :exec
INSERT INTO usage_aggregation_marks (usage_id, usage_created_at, task_name)
VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;
```

- [ ] **Step 8: Extend usage queries**

Append to `queries/usage.sql`:

```sql
-- name: MarkUsageReconciled :exec
UPDATE usage_events
SET reconciliation_status = $3
WHERE id = $1 AND created_at = $2;

-- name: ListUnaggregatedUsageEvents :many
SELECT ue.*
FROM usage_events ue
LEFT JOIN usage_aggregation_marks mark
  ON mark.usage_id = ue.id
 AND mark.usage_created_at = ue.created_at
 AND mark.task_name = 'aggregator'
WHERE mark.usage_id IS NULL
  AND ue.created_at >= $1
  AND ue.created_at < $2
ORDER BY ue.created_at ASC, ue.id ASC
LIMIT $3;

-- name: UpsertDailyAggregate :exec
INSERT INTO daily_aggregates (
    date, user_id, key_id, model_id, provider_id,
    request_count, success_count, error_count,
    input_tokens, output_tokens, total_tokens,
    upstream_cost, internal_cost, avg_latency_ms, estimated_count
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
ON CONFLICT (date, user_id, key_id, model_id, provider_id)
DO UPDATE SET
    request_count = daily_aggregates.request_count + EXCLUDED.request_count,
    success_count = daily_aggregates.success_count + EXCLUDED.success_count,
    error_count = daily_aggregates.error_count + EXCLUDED.error_count,
    input_tokens = daily_aggregates.input_tokens + EXCLUDED.input_tokens,
    output_tokens = daily_aggregates.output_tokens + EXCLUDED.output_tokens,
    total_tokens = daily_aggregates.total_tokens + EXCLUDED.total_tokens,
    upstream_cost = daily_aggregates.upstream_cost + EXCLUDED.upstream_cost,
    internal_cost = daily_aggregates.internal_cost + EXCLUDED.internal_cost,
    avg_latency_ms = EXCLUDED.avg_latency_ms,
    estimated_count = daily_aggregates.estimated_count + EXCLUDED.estimated_count,
    updated_at = now();
```

- [ ] **Step 9: Generate sqlc**

Run:

```bash
sqlc generate
```

Expected: PASS and generated files updated under `internal/db`.

- [ ] **Step 10: Run migration integration test**

Run:

```bash
go test -tags=integration ./internal/testutil -run Migration -count=1
```

Expected: PASS.

- [ ] **Step 11: Commit schema and queries**

```bash
git add migrations queries internal/db
git commit -m "feat: add phase2 gateway runtime schema"
```

## Task 2: Implement Provider Interface and DeepSeek Client

**Files:**
- Create: `internal/provider/interface.go`
- Create: `internal/provider/deepseek/client.go`
- Create: `internal/provider/deepseek/client_test.go`

- [ ] **Step 1: Define Provider types**

Create `internal/provider/interface.go` with:

```go
package provider

import (
	"context"
	"encoding/json"
	"errors"
)

type ChatRequest struct {
	Model       string          `json:"model"`
	Messages    json.RawMessage `json:"messages"`
	Stream      bool            `json:"stream,omitempty"`
	MaxTokens   *int            `json:"max_tokens,omitempty"`
	Raw         json.RawMessage `json:"-"`
	RequestID   string          `json:"-"`
	UpstreamURL string          `json:"-"`
}

type ChatUsage struct {
	PromptTokens          int `json:"prompt_tokens"`
	CompletionTokens      int `json:"completion_tokens"`
	TotalTokens           int `json:"total_tokens"`
	CacheHitInputTokens   int `json:"cache_hit_input_tokens"`
	CacheMissInputTokens  int `json:"cache_miss_input_tokens"`
}

type ChatResponse struct {
	StatusCode int             `json:"-"`
	Body      json.RawMessage `json:"-"`
	Usage     *ChatUsage      `json:"usage,omitempty"`
}

type StreamEvent struct {
	Data       []byte
	Done       bool
	Usage      *ChatUsage
	TextDelta  string
}

type ErrorCode string

const (
	ErrProviderAuth        ErrorCode = "provider_auth_error"
	ErrProviderRateLimited ErrorCode = "provider_rate_limited"
	ErrProviderError       ErrorCode = "provider_error"
	ErrProviderTimeout     ErrorCode = "provider_timeout"
	ErrProviderBadResponse ErrorCode = "provider_bad_response"
)

type Error struct {
	Code       ErrorCode
	StatusCode int
	Message    string
}

func (e *Error) Error() string { return e.Message }

func IsProviderError(err error) bool {
	var providerErr *Error
	return errors.As(err, &providerErr)
}

type LLMProvider interface {
	ChatCompletion(ctx context.Context, req ChatRequest) (*ChatResponse, error)
	ChatCompletionStream(ctx context.Context, req ChatRequest) (<-chan StreamEvent, <-chan error)
}
```

- [ ] **Step 2: Implement DeepSeek non-streaming client**

Create `internal/provider/deepseek/client.go` with a `Client` using `net/http`, setting:

```go
Authorization: Bearer <apiKey>
Content-Type: application/json
Accept: application/json
```

The client must:

- POST to `{baseURL}/v1/chat/completions`.
- Use `req.Raw` as body after ensuring `stream=false` for non-streaming.
- Return raw response body and parsed `usage`.
- Map upstream 401/403/429/5xx/timeout to `provider.Error`.

- [ ] **Step 3: Implement DeepSeek streaming client**

In the same file, implement `ChatCompletionStream`:

- POST to `{baseURL}/v1/chat/completions`.
- Ensure `stream=true`.
- Set `Accept: text/event-stream`.
- Read lines from response body.
- Parse `data: [DONE]` as `StreamEvent{Done:true}`.
- Parse JSON events, capture `usage` if present, capture text deltas when present.
- Send raw `data` payload to caller for forwarding.
- Stop on context cancellation.

- [ ] **Step 4: Add provider tests**

Create tests covering:

- successful non-streaming response with usage;
- upstream 429 maps to `ErrProviderRateLimited`;
- timeout maps to `ErrProviderTimeout`;
- streaming chunks and `[DONE]`;
- streaming final usage.

Run:

```bash
go test ./internal/provider/deepseek -count=1
```

Expected: PASS.

- [ ] **Step 5: Commit provider client**

```bash
git add internal/provider
git commit -m "feat: add deepseek provider client"
```

## Task 3: Implement Gateway Key Auth and Model Resolution

**Files:**
- Create: `internal/gateway/middleware/request_id.go`
- Create: `internal/gateway/middleware/key_auth.go`
- Modify: `internal/control/handler/key.go`
- Test: `internal/gateway/middleware/key_auth_test.go`

- [ ] **Step 1: Add request ID middleware**

Create middleware that:

- Reads `X-Request-ID`.
- Generates UUID when absent.
- Sets response `X-Request-ID`.
- Stores request_id in Gin context.

- [ ] **Step 2: Add KeyAuth middleware**

Implement:

- Extract Bearer token.
- SHA-256 hash with existing `internal/pkg/crypto`.
- Lookup Redis `keyauth:{hash}`.
- On miss, query `virtual_keys`, `key_permissions`, user active state.
- Reject inactive/disabled/revoked/expired keys.
- Cache active key context for 5 minutes.
- Store key_id, user_id, key_hash, permissions in Gin context.

- [ ] **Step 3: Add model resolver helper**

Implement helper that:

- Parses request model.
- Queries `GetModelByPlatformName`.
- Ensures model and provider enabled.
- Ensures requested model is in `ListAllowedModelsForKey`.

- [ ] **Step 4: Invalidate key cache on status changes**

Modify `internal/control/handler/key.go` so disable/revoke deletes `keyauth:{key_hash}` after successful DB update. If handler currently lacks Redis, pass a small cache invalidator dependency from `cmd/control/main.go`.

- [ ] **Step 5: Add tests**

Cover missing header, bad format, inactive key, disabled key, cache hit, cache invalidation helper.

Run:

```bash
go test ./internal/gateway/middleware -count=1
go test ./internal/control/handler -run Key -count=1
```

Expected: PASS.

- [ ] **Step 6: Commit KeyAuth**

```bash
git add internal/gateway/middleware internal/control/handler/key.go cmd/control/main.go
git commit -m "feat: add gateway key authentication"
```

## Task 4: Implement Rate Limiting

**Files:**
- Create: `internal/gateway/ratelimit/limiter.go`
- Test: `internal/gateway/ratelimit/limiter_test.go`

- [ ] **Step 1: Implement RPM limiter**

Use Redis `INCR` + `EXPIRE` or Lua for:

```text
ratelimit:key:{key_id}:rpm:{yyyyMMddHHmm}
```

Return allowed=false when count exceeds `rpm_limit`.

- [ ] **Step 2: Implement concurrency limiter**

Use Lua to:

- read current count;
- reject if count >= limit;
- increment and set 10-minute TTL;
- return release function that decrements after request completion.

- [ ] **Step 3: Implement TPM post-recording**

After usage is known, increment:

```text
ratelimit:key:{key_id}:tpm:{yyyyMMddHHmm}
```

If the current minute exceeds `tpm_limit`, log and count metric. Phase 2 request-precheck may use estimated tokens, but final enforcement is through budget and next-request TPM check.

- [ ] **Step 4: Add limiter tests**

Run:

```bash
go test ./internal/gateway/ratelimit -count=1
```

Expected: PASS.

- [ ] **Step 5: Commit limiter**

```bash
git add internal/gateway/ratelimit
git commit -m "feat: add key rate limiting"
```

## Task 5: Implement Usage Estimation and Billing

**Files:**
- Create: `internal/gateway/usage/estimator.go`
- Create: `internal/gateway/billing/calculator.go`
- Test: `internal/gateway/usage/estimator_test.go`
- Test: `internal/gateway/billing/calculator_test.go`

- [ ] **Step 1: Implement conservative estimator**

Rules:

- `EstimateInputTokens(messagesRaw)` = ceil(len(messagesRaw)/3), minimum 1.
- `EstimateOutputTokens(text)` = ceil(len(text)/3), minimum 0.
- `ReserveOutputTokens(maxTokens, keyMaxOutputTokens, defaultMax)` picks first positive value.

- [ ] **Step 2: Implement billing calculator**

Inputs:

- usage token fields.
- `model_prices` row.

Outputs:

- upstream cost decimal-compatible value.
- internal cost decimal-compatible value.
- cost micros int64.
- currency.

Use:

```text
input_cost = input_tokens * input_price_per_1k / 1000
output_cost = output_tokens * output_price_per_1k / 1000
cache_hit_cost = cache_hit_input_tokens * cache_hit_price_per_1k / 1000
cache_miss_cost = cache_miss_input_tokens * cache_miss_price_per_1k / 1000
```

If cache prices are nil, cache tokens fall back to input price.

- [ ] **Step 3: Add tests**

Run:

```bash
go test ./internal/gateway/usage ./internal/gateway/billing -count=1
```

Expected: PASS.

- [ ] **Step 4: Commit estimation and billing**

```bash
git add internal/gateway/usage internal/gateway/billing
git commit -m "feat: add usage estimation and billing"
```

## Task 6: Implement Budget Reserve and Finalize

**Files:**
- Create: `internal/gateway/budget/service.go`
- Create: `internal/gateway/budget/scripts.go`
- Test: `internal/gateway/budget/service_test.go`
- Integration: `internal/gateway/budget/budget_integration_test.go`

- [ ] **Step 1: Implement period key calculation**

Support:

- daily: `YYYYMMDD`
- monthly: `YYYYMM`
- yearly: `YYYY`
- total: `total`

- [ ] **Step 2: Implement Redis reserve Lua**

For each policy:

- compare `used + reserved + estimate <= limit`;
- if any block policy exceeds, return budget_exceeded and do not mutate;
- otherwise increment reserved token/cost keys;
- write request reservation details.

- [ ] **Step 3: Persist reservation to PostgreSQL**

Use `CreateBudgetReservation` with JSON details. If reservation already exists and finalized, treat as idempotent duplicate and do not reserve again.

- [ ] **Step 4: Implement finalize**

For each reserved policy:

- decrement reserved by estimate;
- increment used by actual;
- mark DB reservation finalized;
- mark usage reconciliation completed when called from Gateway.

Duplicate finalize must not double count.

- [ ] **Step 5: Implement cancel**

If request is rejected after reserve but before Provider call, release reserved values and mark reservation cancelled.

- [ ] **Step 6: Add tests**

Run:

```bash
go test ./internal/gateway/budget -count=1
go test -tags=integration ./internal/gateway/budget -count=1
```

Expected: PASS.

- [ ] **Step 7: Commit budget service**

```bash
git add internal/gateway/budget
git commit -m "feat: add budget reserve and finalize"
```

## Task 7: Implement Provider Circuit Breaker

**Files:**
- Create: `internal/gateway/circuitbreaker/breaker.go`
- Test: `internal/gateway/circuitbreaker/breaker_test.go`

- [ ] **Step 1: Implement state machine**

States:

- closed
- open
- half_open

Defaults:

- 5 failures in 30 seconds opens.
- 30 seconds open duration.
- 2 half-open successes closes.

- [ ] **Step 2: Store state in Redis**

Use keys:

```text
circuit:provider:{provider_id}:state
circuit:provider:{provider_id}:failures
circuit:provider:{provider_id}:opened_at
circuit:provider:{provider_id}:half_open_successes
```

- [ ] **Step 3: Sync database state on transition**

Call `UpdateProviderCircuitState` and `InsertProviderHealthEvent` when state changes.

- [ ] **Step 4: Add tests**

Run:

```bash
go test ./internal/gateway/circuitbreaker -count=1
```

Expected: PASS.

- [ ] **Step 5: Commit circuit breaker**

```bash
git add internal/gateway/circuitbreaker
git commit -m "feat: add provider circuit breaker"
```

## Task 8: Implement Gateway Handler

**Files:**
- Create: `internal/gateway/handler.go`
- Modify: `cmd/gateway/main.go`
- Integration: `internal/gateway/handler_integration_test.go`

- [ ] **Step 1: Implement `/v1/models`**

Return enabled models allowed for the current Key:

```json
{
  "object": "list",
  "data": [
    {"id": "deepseek-chat", "object": "model", "owned_by": "llm-gateway"}
  ]
}
```

- [ ] **Step 2: Implement non-streaming `/v1/chat/completions`**

Flow:

1. request_id.
2. parse request body.
3. resolve key, model, provider, price.
4. rate limit RPM/concurrency.
5. estimate reserve tokens/cost.
6. budget reserve.
7. circuit allow.
8. Provider call.
9. parse usage or estimate.
10. calculate cost.
11. insert `usage_events`.
12. finalize budget.
13. update TPM and realtime stats.
14. return Provider response body.

- [ ] **Step 3: Implement streaming `/v1/chat/completions`**

Flow:

1. same prechecks and reserve.
2. call Provider stream.
3. set SSE headers.
4. forward raw event payloads.
5. collect text delta and usage.
6. record first token latency.
7. on done, write usage and finalize.
8. on client cancel, cancel upstream and write interrupted estimated usage.

- [ ] **Step 4: Ensure cleanup defers**

Every path after concurrency acquire must release concurrency. Every path after budget reserve must either finalize or cancel. Panics must not leave concurrency stuck.

- [ ] **Step 5: Wire `cmd/gateway/main.go`**

Construct:

- repo queries;
- Redis client;
- DeepSeek client;
- KeyAuth;
- rate limiter;
- budget service;
- circuit breaker;
- Gateway handler.

Register:

```go
v1 := router.Group("/v1")
v1.Use(middleware.RequestID())
v1.Use(middleware.KeyAuth(keyStore, keyCache))
v1.GET("/models", gatewayHandler.ListModels)
v1.POST("/chat/completions", gatewayHandler.ChatCompletions)
```

- [ ] **Step 6: Add integration tests**

Run:

```bash
go test -tags=integration ./internal/gateway -run NonStreamingSuccess -count=1
go test -tags=integration ./internal/gateway -run StreamingSuccess -count=1
go test -tags=integration ./internal/gateway -run StreamingInterrupted -count=1
```

Expected: PASS.

- [ ] **Step 7: Commit Gateway handler**

```bash
git add internal/gateway cmd/gateway/main.go internal/testutil
git commit -m "feat: add gateway chat completions pipeline"
```

## Task 9: Add Minimal Control APIs for Provider, Model, Price, Budget, Usage

**Files:**
- Create: `internal/control/handler/provider.go`
- Create: `internal/control/handler/model.go`
- Create: `internal/control/handler/price.go`
- Create: `internal/control/handler/budget.go`
- Create: `internal/control/handler/usage.go`
- Modify: `cmd/control/main.go`

- [ ] **Step 1: Add Provider handler**

Endpoints:

- `GET /api/admin/providers`
- `POST /api/admin/providers`
- `PUT /api/admin/providers/:id`

Write audit actions:

- `provider.create`
- `provider.update`

- [ ] **Step 2: Add Model handler**

Endpoints:

- `GET /api/admin/models`
- `POST /api/admin/models`
- `PUT /api/admin/models/:id`

Write audit actions:

- `model.create`
- `model.update`

- [ ] **Step 3: Add Price handler**

Endpoints:

- `GET /api/admin/prices`
- `POST /api/admin/prices`

Write audit action:

- `price.create`

- [ ] **Step 4: Add Budget handler**

Endpoints:

- `GET /api/admin/budgets`
- `POST /api/admin/budgets`
- `PUT /api/admin/budgets/:id`

Write audit actions:

- `budget.create`
- `budget.update`

- [ ] **Step 5: Add usage today handler**

Endpoint:

- `GET /api/admin/usage/today`

Read Redis today stats and return zeros when missing.

- [ ] **Step 6: Register routes**

Use `auth.RequireRoles("super_admin", "admin")` for write routes. Read routes may use the same roles for Phase 2.

- [ ] **Step 7: Add handler tests**

Run:

```bash
go test ./internal/control/handler -run 'Provider|Model|Price|Budget|Usage' -count=1
go test -tags=integration ./internal/control/handler -run 'Provider|Model|Price|Budget' -count=1
```

Expected: PASS.

- [ ] **Step 8: Commit Control APIs**

```bash
git add internal/control/handler cmd/control/main.go
git commit -m "feat: add phase2 control APIs"
```

## Task 10: Implement Worker Aggregator

**Files:**
- Create: `internal/worker/aggregator.go`
- Modify: `cmd/worker/main.go`
- Integration: `internal/worker/aggregator_integration_test.go`

- [ ] **Step 1: Implement single-run aggregator**

Read unaggregated usage events with `ListUnaggregatedUsageEvents`, grouped by day/user/key/model/provider.

- [ ] **Step 2: Upsert daily aggregate**

Use `UpsertDailyAggregate` per group.

- [ ] **Step 3: Mark usage aggregated in same transaction**

Call `MarkUsageAggregated` for each processed usage. Ensure repeated run does not double count.

- [ ] **Step 4: Update worker heartbeat**

Update `worker_watermarks` for `aggregator`.

- [ ] **Step 5: Wire ticker in worker**

Run every `cfg.Worker.AggregatorInterval` seconds. Use Redis lock `worker:lock:aggregator`.

- [ ] **Step 6: Add integration test**

Run:

```bash
go test -tags=integration ./internal/worker -run Aggregator -count=1
```

Expected: PASS.

- [ ] **Step 7: Commit aggregator**

```bash
git add internal/worker cmd/worker/main.go
git commit -m "feat: add usage aggregator worker"
```

## Task 11: Implement Reconciliation Worker

**Files:**
- Create: `internal/worker/reconciliation.go`
- Modify: `cmd/worker/main.go`
- Integration: `internal/worker/reconciliation_integration_test.go`

- [ ] **Step 1: Implement single-run reconciliation**

Scan `GetPendingReconciliation` from now-24h to now for cold start, then regular windows.

- [ ] **Step 2: Repair reserved budget**

For each pending usage:

- load `budget_reservations` by request_id;
- if reserved, finalize with actual usage;
- if missing, compensate used counters from usage and mark completed;
- if no active policy applies, mark skipped.

- [ ] **Step 3: Mark usage reconciliation status**

Use `MarkUsageReconciled` with `completed` or `skipped`.

- [ ] **Step 4: Update worker heartbeat**

Update `worker_watermarks` for `reconciliation`.

- [ ] **Step 5: Wire ticker in worker**

Run every `cfg.Worker.ReconciliationInterval` seconds. Use Redis lock `worker:lock:reconciliation`.

- [ ] **Step 6: Add integration tests**

Run:

```bash
go test -tags=integration ./internal/worker -run Reconciliation -count=1
```

Expected: PASS.

- [ ] **Step 7: Commit reconciliation worker**

```bash
git add internal/worker cmd/worker/main.go
git commit -m "feat: add budget reconciliation worker"
```

## Task 12: Implement Partition Manager

**Files:**
- Create: `internal/worker/partition.go`
- Modify: `cmd/worker/main.go`
- Integration: `internal/worker/partition_integration_test.go`

- [ ] **Step 1: Implement partition creation**

Create future `usage_events_YYYYMMDD` partitions for the next 7 days using quoted identifiers and parameterized date values where possible.

- [ ] **Step 2: Make creation idempotent**

Use `CREATE TABLE IF NOT EXISTS`.

- [ ] **Step 3: Wire ticker**

Run hourly or at worker startup plus hourly ticker. Use Redis lock `worker:lock:partition`.

- [ ] **Step 4: Add integration test**

Run:

```bash
go test -tags=integration ./internal/worker -run Partition -count=1
```

Expected: PASS.

- [ ] **Step 5: Commit partition manager**

```bash
git add internal/worker cmd/worker/main.go
git commit -m "feat: add usage partition manager"
```

## Task 13: Add Realtime Stats and Minimal Dashboard API

**Files:**
- Create: `internal/gateway/stats/realtime.go`
- Modify: `internal/control/handler/usage.go`
- Modify: `web/src/api/client.ts`
- Modify: `web/src/pages/Dashboard.tsx`

- [ ] **Step 1: Implement realtime stats writer**

On completed usage, increment Redis hashes:

```text
stats:today:key:{key_id}
stats:today:user:{user_id}
stats:today:model:{model_id}
stats:today:global
```

Fields:

- request_count
- success_count
- error_count
- input_tokens
- output_tokens
- total_tokens
- upstream_cost_micros
- internal_cost_micros
- estimated_count

- [ ] **Step 2: Set TTL**

Expire stats keys at end of current day plus 2 days.

- [ ] **Step 3: Return stats from Control usage endpoint**

Return global today stats with zero defaults.

- [ ] **Step 4: Optionally show stats in Dashboard**

Keep UI minimal: cards or table with request count, total tokens, estimated count, internal cost.

- [ ] **Step 5: Run tests and build**

```bash
go test ./internal/gateway/stats ./internal/control/handler -run Usage -count=1
npm run build --prefix web
```

Expected: PASS.

- [ ] **Step 6: Commit stats**

```bash
git add internal/gateway/stats internal/control/handler/usage.go web/src/api/client.ts web/src/pages/Dashboard.tsx
git commit -m "feat: add realtime usage stats"
```

## Task 14: End-to-End Integration and Safety Tests

**Files:**
- Create: `internal/gateway/e2e_integration_test.go`
- Modify: `internal/testutil/deepseek_mock.go`

- [ ] **Step 1: Add DeepSeek mock scenarios**

Support:

- non-streaming success with usage;
- streaming success with usage;
- streaming without usage;
- delayed response timeout;
- 500 response;
- 429 response.

- [ ] **Step 2: Add full non-streaming E2E**

Assert HTTP 200, usage row, budget finalization, realtime stats.

- [ ] **Step 3: Add budget exceed E2E**

Assert HTTP 402, Provider not called, no budget overspend.

- [ ] **Step 4: Add circuit breaker E2E**

Assert repeated 500 opens circuit and subsequent request returns 503 without hitting Provider.

- [ ] **Step 5: Add security log scan where practical**

Ensure response bodies and audit details do not include full virtual Key or DeepSeek Key.

- [ ] **Step 6: Run integration suite**

```bash
go test -tags=integration ./...
```

Expected: PASS.

- [ ] **Step 7: Commit E2E tests**

```bash
git add internal/gateway internal/testutil
git commit -m "test: add phase2 gateway integration coverage"
```

## Task 15: Final Verification

**Files:**
- Modify only if verification exposes defects.

- [ ] **Step 1: Run backend tests**

```bash
go test -race ./...
```

Expected: PASS.

- [ ] **Step 2: Run integration tests**

```bash
go test -tags=integration ./...
```

Expected: PASS.

- [ ] **Step 3: Run frontend build**

```bash
npm ci --prefix web
npm run build --prefix web
```

Expected: PASS.

- [ ] **Step 4: Run compose verification**

```bash
docker compose config --quiet
docker compose build
docker compose up -d
docker compose ps
curl -f http://localhost:10080/health
curl -f http://localhost:10080/ready
curl -f http://localhost:10086/health
curl -f http://localhost:10086/ready
docker compose down
```

Expected: PASS. Gateway, Control, Worker remain running while compose is up.

- [ ] **Step 5: Check sensitive data**

Run targeted searches:

```bash
rg "deepseek|sk-" logs/ web/dist internal -g '!**/*_test.go'
```

Expected: no real DeepSeek key or full virtual Key appears. Test fixture strings are allowed only in tests.

- [ ] **Step 6: Commit final fixes**

If verification required changes:

```bash
git add .
git commit -m "fix: stabilize phase2 verification"
```

## Self-Review Checklist

- [ ] Phase 2 does not require Phase 3 export or full management UI.
- [ ] Every Redis state has a TTL or recovery path.
- [ ] Budget reserve/finalize is request_id idempotent.
- [ ] Usage writes use PostgreSQL as final ledger.
- [ ] Aggregator is idempotent and does not double count.
- [ ] Reconciliation repairs pending usage and does not change token/cost facts.
- [ ] Provider circuit breaker ignores platform-side auth/rate/budget errors.
- [ ] Logs and errors do not expose DeepSeek keys, full virtual Keys, Prompt, or response bodies.
- [ ] Integration tests use mock DeepSeek, not the public network.
