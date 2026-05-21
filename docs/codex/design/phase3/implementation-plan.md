# Phase 3 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the Phase 3 management, reporting, export, Admin API limiting, system settings, and Web Console security layer on top of the completed Phase 2 Gateway path.

**Architecture:** Gateway remains unchanged except for reading configuration produced by Control Plane in later phases. Control Plane owns Admin API, RBAC, rate limiting, management CRUD, usage queries, export task APIs, settings versioning, and audit writes. Worker adds an Export Worker that claims PostgreSQL tasks, writes CSV files to a controlled directory, refreshes heartbeats, and never exposes file paths directly to users.

**Tech Stack:** Go 1.25, Gin 1.12, pgx/sqlc, PostgreSQL 16, Redis 7.2, testcontainers-go, standard-library `encoding/csv`, React 19, Vite 8, TypeScript.

---

## File Structure

Create:

- `migrations/000003_phase3_admin_export.up.sql` — system settings, export download tokens, indexes.
- `migrations/000003_phase3_admin_export.down.sql` — rollback for Phase 3 schema.
- `queries/exports.sql` — export task lifecycle queries.
- `queries/settings.sql` — system setting read/update queries.
- `internal/control/middleware/admin_ratelimit.go` — Admin API Redis rate limiter.
- `internal/control/middleware/security_headers.go` — Web Console security headers.
- `internal/control/usagequery/service.go` — shared usage summary, daily, breakdown, and events query service.
- `internal/control/handler/settings.go` — settings API with optimistic version checks.
- `internal/control/handler/export.go` — export task API and authenticated download.
- `internal/worker/exporter/exporter.go` — export worker service and task state machine.
- `internal/worker/exporter/csv.go` — streaming CSV writer.
- `internal/worker/exporter/exporter_test.go` — export worker unit tests.
- `web/src/components/Layout.tsx` — shared admin layout.
- `web/src/components/ConfirmDialog.tsx` — high-risk operation confirmation.
- `web/src/pages/Providers.tsx`
- `web/src/pages/Models.tsx`
- `web/src/pages/Budgets.tsx`
- `web/src/pages/Usage.tsx`
- `web/src/pages/Exports.tsx`
- `web/src/pages/Audit.tsx`
- `web/src/pages/Settings.tsx`

Modify:

- `cmd/control/main.go` — register Admin rate limiter, security headers, Phase 3 handlers.
- `cmd/worker/main.go` — run Export Worker ticker under Redis lock.
- `internal/pkg/config/config.go` — add export directory, export limits, Admin rate limit, security config.
- `queries/users.sql` — add search/pagination support if needed.
- `queries/keys.sql` — add key permission update, key rotation support, model whitelist queries.
- `queries/usage.sql` — add usage summary/daily/breakdown/events queries.
- `queries/audit.sql` — add filters for actor, action, target type, and time range.
- `queries/worker.sql` — add export worker heartbeat or reuse existing watermarks.
- `internal/db/*.sql.go` and `internal/db/models.go` — regenerate with sqlc.
- `internal/control/handler/key.go` — update permissions, rotate keys, model whitelist, cache invalidation.
- `internal/control/handler/user.go` — pagination/search and role response support.
- `internal/control/handler/provider.go` — safe secret update and response masking.
- `internal/control/handler/model.go`
- `internal/control/handler/price.go`
- `internal/control/handler/budget.go`
- `internal/control/handler/usage.go`
- `web/src/App.tsx` — add routes.
- `web/src/api/client.ts` — add typed Phase 3 API functions.
- `web/src/pages/Dashboard.tsx`
- `web/src/pages/Users.tsx`
- `web/src/pages/Keys.tsx`
- `docker-compose.yml` — add named export volume only if local compose smoke needs persisted export files.

Test:

- `internal/control/middleware/*_test.go`
- `internal/control/usagequery/*_test.go`
- `internal/control/handler/*_test.go`
- `internal/control/handler/*_integration_test.go`
- `internal/worker/exporter/*_test.go`
- `internal/worker/*_integration_test.go`
- `internal/testutil/migration_test.go`

## Task 0: Phase 2 Baseline Verification

**Files:**
- Read: `docs/codex/design/phase2/README.md`
- Read: `docs/codex/design/phase2/testing-strategy.md`
- Read: `docs/codex/design/phase3/README.md`

- [ ] **Step 1: Confirm clean main branch**

Run:

```bash
git status --short
git branch --show-current
```

Expected: no output from status and branch is `main`, or an explicitly created Phase 3 feature branch.

- [ ] **Step 2: Run backend tests**

Run:

```bash
go test -race ./...
```

Expected: PASS.

- [ ] **Step 3: Run integration tests**

Run:

```bash
go test -tags=integration ./...
```

Expected: PASS.

- [ ] **Step 4: Run frontend build**

Run:

```bash
npm ci --prefix web
npm run build --prefix web
```

Expected: PASS and `web/dist/index.html` exists.

- [ ] **Step 5: Run compose checks**

Run:

```bash
docker compose config --quiet
docker compose build
```

Expected: PASS.

- [ ] **Step 6: Stop if baseline fails**

If any command fails, fix the Phase 2 baseline first. Do not start Phase 3 implementation until the current foundation is green.

- [ ] **Step 7: Commit baseline-only fixes if needed**

Run only if Step 1-5 required fixes:

```bash
git add .
git commit -m "fix: restore phase2 baseline before phase3"
```

## Task 1: Add Phase 3 Schema and sqlc Queries

**Files:**
- Create: `migrations/000003_phase3_admin_export.up.sql`
- Create: `migrations/000003_phase3_admin_export.down.sql`
- Create: `queries/exports.sql`
- Create: `queries/settings.sql`
- Modify: `queries/usage.sql`
- Modify: `queries/keys.sql`
- Modify: `queries/audit.sql`
- Regenerate: `internal/db/*.sql.go`
- Test: `internal/testutil/migration_test.go`

- [ ] **Step 1: Write failing migration test**

Extend `internal/testutil/migration_test.go` so it checks Phase 3 tables:

```go
for _, table := range []string{
    "system_settings",
    "export_download_tokens",
} {
    var exists bool
    err := containers.Pool.QueryRow(context.Background(), `
        SELECT EXISTS (
            SELECT 1
            FROM information_schema.tables
            WHERE table_schema = 'public' AND table_name = $1
        )
    `, table).Scan(&exists)
    require.NoError(t, err)
    assert.True(t, exists, table)
}
```

- [ ] **Step 2: Run migration test to verify RED**

Run:

```bash
go test -tags=integration ./internal/testutil -run Migration -count=1
```

Expected: FAIL because `system_settings` does not exist.

- [ ] **Step 3: Create up migration**

Create `migrations/000003_phase3_admin_export.up.sql`:

```sql
CREATE TABLE system_settings (
    config_key VARCHAR(128) PRIMARY KEY,
    config_value JSONB NOT NULL,
    version INT NOT NULL DEFAULT 1,
    description TEXT NOT NULL DEFAULT '',
    updated_by UUID REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE export_download_tokens (
    token_hash VARCHAR(64) PRIMARY KEY,
    export_task_id UUID NOT NULL REFERENCES export_tasks(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_export_tasks_status_created
    ON export_tasks(status, created_at);

CREATE INDEX idx_export_tasks_creator_created
    ON export_tasks(creator_id, created_at DESC);

CREATE INDEX idx_export_download_tokens_task
    ON export_download_tokens(export_task_id);

INSERT INTO system_settings (config_key, config_value, description)
VALUES
    ('export.max_rows', '100000'::jsonb, 'Maximum rows per export task'),
    ('export.max_range_days', '366'::jsonb, 'Maximum date range for export tasks'),
    ('export.task_timeout_seconds', '1800'::jsonb, 'Maximum running time for one export task'),
    ('admin.rate_limit_per_minute', '120'::jsonb, 'Default per-admin request limit'),
    ('web.session_timeout_minutes', '1440'::jsonb, 'Web console session timeout');
```

- [ ] **Step 4: Create down migration**

Create `migrations/000003_phase3_admin_export.down.sql`:

```sql
DROP TABLE IF EXISTS export_download_tokens;
DROP TABLE IF EXISTS system_settings;
DROP INDEX IF EXISTS idx_export_tasks_status_created;
DROP INDEX IF EXISTS idx_export_tasks_creator_created;
```

- [ ] **Step 5: Add export queries**

Create `queries/exports.sql`:

```sql
-- name: CreateExportTask :one
INSERT INTO export_tasks (creator_id, status, params, heartbeat_at)
VALUES ($1, 'pending', $2, now())
RETURNING *;

-- name: ListExportTasks :many
SELECT * FROM export_tasks
WHERE ($1::uuid IS NULL OR creator_id = $1)
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;

-- name: GetExportTask :one
SELECT * FROM export_tasks WHERE id = $1;

-- name: CancelExportTask :one
UPDATE export_tasks
SET status = 'cancelled', updated_at = now()
WHERE id = $1 AND status IN ('pending', 'running')
RETURNING *;

-- name: ClaimNextExportTask :one
UPDATE export_tasks
SET status = 'running', heartbeat_at = now(), updated_at = now()
WHERE id = (
    SELECT id FROM export_tasks
    WHERE status = 'pending'
    ORDER BY created_at ASC
    FOR UPDATE SKIP LOCKED
    LIMIT 1
)
RETURNING *;

-- name: HeartbeatExportTask :exec
UPDATE export_tasks
SET heartbeat_at = now(), updated_at = now()
WHERE id = $1 AND status = 'running';

-- name: CompleteExportTask :one
UPDATE export_tasks
SET status = 'success',
    file_path = $2,
    file_size_bytes = $3,
    record_count = $4,
    error_message = NULL,
    heartbeat_at = now(),
    updated_at = now()
WHERE id = $1 AND status = 'running'
RETURNING *;

-- name: FailExportTask :one
UPDATE export_tasks
SET status = 'failed',
    error_message = $2,
    heartbeat_at = now(),
    updated_at = now()
WHERE id = $1 AND status = 'running'
RETURNING *;

-- name: FailTimedOutExportTasks :exec
UPDATE export_tasks
SET status = 'failed',
    error_message = 'export_timeout',
    updated_at = now()
WHERE status = 'running'
  AND heartbeat_at < $1;

-- name: CreateExportDownloadToken :one
INSERT INTO export_download_tokens (token_hash, export_task_id, expires_at)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetExportDownloadToken :one
SELECT * FROM export_download_tokens
WHERE token_hash = $1 AND expires_at > now();
```

- [ ] **Step 6: Add settings queries**

Create `queries/settings.sql`:

```sql
-- name: ListSystemSettings :many
SELECT * FROM system_settings ORDER BY config_key ASC;

-- name: GetSystemSetting :one
SELECT * FROM system_settings WHERE config_key = $1;

-- name: UpdateSystemSetting :one
UPDATE system_settings
SET config_value = $2,
    version = version + 1,
    updated_by = $3,
    updated_at = now()
WHERE config_key = $1 AND version = $4
RETURNING *;

-- name: InsertConfigChange :one
INSERT INTO config_changes (actor_id, config_key, old_value, new_value, reason)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;
```

- [ ] **Step 7: Extend usage and key queries**

Add fixed queries instead of dynamic SQL:

```sql
-- name: UsageSummary :one
SELECT
    count(*)::bigint AS request_count,
    count(*) FILTER (WHERE request_status = 'success')::bigint AS success_count,
    count(*) FILTER (WHERE request_status <> 'success')::bigint AS error_count,
    coalesce(sum(input_tokens), 0)::bigint AS input_tokens,
    coalesce(sum(output_tokens), 0)::bigint AS output_tokens,
    coalesce(sum(total_tokens), 0)::bigint AS total_tokens,
    coalesce(sum(upstream_cost), 0)::numeric AS upstream_cost,
    coalesce(sum(internal_cost), 0)::numeric AS internal_cost,
    count(*) FILTER (WHERE is_estimated = true)::bigint AS estimated_count
FROM usage_events
WHERE created_at >= $1 AND created_at < $2
  AND ($3::uuid IS NULL OR user_id = $3)
  AND ($4::uuid IS NULL OR key_id = $4)
  AND ($5::uuid IS NULL OR provider_id = $5)
  AND ($6::uuid IS NULL OR model_id = $6);

-- name: ListUsageEventsFiltered :many
SELECT *
FROM usage_events
WHERE created_at >= $1 AND created_at < $2
  AND ($3::uuid IS NULL OR user_id = $3)
  AND ($4::uuid IS NULL OR key_id = $4)
  AND ($5::uuid IS NULL OR provider_id = $5)
  AND ($6::uuid IS NULL OR model_id = $6)
ORDER BY created_at DESC
LIMIT $7 OFFSET $8;

-- name: UpdateKeyPermission :one
UPDATE key_permissions
SET rpm_limit = $2,
    tpm_limit = $3,
    max_concurrent = $4,
    max_output_tokens = $5,
    allow_streaming = $6,
    updated_at = now()
WHERE key_id = $1
RETURNING *;

-- name: ReplaceKeyAllowedModels :exec
DELETE FROM key_allowed_models WHERE key_id = $1;

-- name: AddKeyAllowedModel :exec
INSERT INTO key_allowed_models (key_id, model_id)
VALUES ($1, $2)
ON CONFLICT DO NOTHING;
```

- [ ] **Step 8: Regenerate sqlc code**

Run:

```bash
sqlc generate
```

Expected: generated files update under `internal/db`.

- [ ] **Step 9: Verify schema and queries**

Run:

```bash
go test -tags=integration ./internal/testutil -run Migration -count=1
go test ./internal/db ./internal/repo
```

Expected: PASS.

- [ ] **Step 10: Commit schema and queries**

Run:

```bash
git add migrations queries internal/db internal/testutil
git commit -m "feat: add phase3 admin export schema"
```

## Task 2: Add Admin API Rate Limit and Security Headers

**Files:**
- Create: `internal/control/middleware/admin_ratelimit.go`
- Create: `internal/control/middleware/admin_ratelimit_test.go`
- Create: `internal/control/middleware/security_headers.go`
- Modify: `cmd/control/main.go`

- [ ] **Step 1: Write rate limiter tests**

Create tests covering allowed, blocked, and TTL behavior:

```go
func TestAdminRateLimiterBlocksAfterLimit(t *testing.T) {
    rdb := miniredisOrFakeRedis(t)
    limiter := middleware.NewAdminRateLimiter(rdb, middleware.AdminRateLimitConfig{
        LimitPerMinute: 2,
        Prefix: "admin:ratelimit:test",
    })
    router := gin.New()
    router.Use(func(c *gin.Context) {
        c.Set("user_id", "user-1")
    })
    router.Use(limiter.Require("user"))
    router.GET("/ok", func(c *gin.Context) { c.Status(http.StatusNoContent) })

    assert.Equal(t, http.StatusNoContent, perform(router, "/ok").Code)
    assert.Equal(t, http.StatusNoContent, perform(router, "/ok").Code)
    assert.Equal(t, http.StatusTooManyRequests, perform(router, "/ok").Code)
}
```

- [ ] **Step 2: Run test to verify RED**

Run:

```bash
go test ./internal/control/middleware -run AdminRateLimit -count=1
```

Expected: FAIL because middleware does not exist.

- [ ] **Step 3: Implement Redis limiter**

Implement:

- key format `admin:ratelimit:{bucket}:{identifier}:{yyyyMMddHHmm}`.
- `INCR` then `EXPIRE 2m` on first increment.
- Return 429 JSON `{"error":"admin_rate_limited"}` when count exceeds limit.
- Use authenticated user ID when present; fallback to client IP for login bucket.

- [ ] **Step 4: Add security headers middleware**

Set:

```text
X-Content-Type-Options: nosniff
X-Frame-Options: DENY
Referrer-Policy: no-referrer
Content-Security-Policy: default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'
```

- [ ] **Step 5: Wire Control**

In `cmd/control/main.go`:

- Apply security headers to all routes.
- Apply login limiter to `/api/admin/login`.
- Apply authenticated admin limiter to `/api/admin` group.
- Apply stricter buckets to audit query and export creation in their handlers or subgroups.

- [ ] **Step 6: Verify**

Run:

```bash
go test ./internal/control/middleware -count=1
go test ./internal/control/handler -count=1
```

Expected: PASS.

- [ ] **Step 7: Commit**

```bash
git add cmd/control internal/control/middleware internal/control/handler
git commit -m "feat: add admin api rate limiting"
```

## Task 3: Add System Settings API

**Files:**
- Create: `internal/control/handler/settings.go`
- Modify: `cmd/control/main.go`
- Test: `internal/control/handler/settings_test.go`
- Test: `internal/control/handler/phase3_handler_integration_test.go`

- [ ] **Step 1: Write handler tests**

Cover:

- list settings returns seeded settings.
- update with matching version returns version + 1.
- update with stale version returns 409.
- missing reason returns 400.
- successful update writes `config_changes` and `audit_logs`.

- [ ] **Step 2: Run tests to verify RED**

Run:

```bash
go test ./internal/control/handler -run Settings -count=1
```

Expected: FAIL because handler does not exist.

- [ ] **Step 3: Implement request and response types**

Use:

```go
type UpdateSettingRequest struct {
    ConfigValue     json.RawMessage `json:"config_value" binding:"required"`
    ExpectedVersion int32           `json:"expected_version" binding:"required"`
    Reason          string          `json:"reason" binding:"required"`
}
```

Response includes `config_key`, `config_value`, `version`, `description`, `updated_at`.

- [ ] **Step 4: Implement list and update**

Rules:

- `GET /api/admin/settings` lists settings.
- `PUT /api/admin/settings/:key` reads old value, attempts versioned update, writes `config_changes`, writes audit.
- Version mismatch returns 409 `setting_version_conflict`.
- Unknown key returns 404.

- [ ] **Step 5: Wire routes**

Register:

```go
admin.GET("/settings", auth.RequireRoles("super_admin", "admin"), settingsHandler.List)
admin.PUT("/settings/:key", auth.RequireRoles("super_admin"), settingsHandler.Update)
```

- [ ] **Step 6: Verify**

Run:

```bash
go test ./internal/control/handler -run Settings -count=1
go test -tags=integration ./internal/control/handler -run Settings -count=1
```

Expected: PASS.

- [ ] **Step 7: Commit**

```bash
git add cmd/control internal/control/handler
git commit -m "feat: add system settings api"
```

## Task 4: Complete Management APIs for Users and Keys

**Files:**
- Modify: `internal/control/handler/user.go`
- Modify: `internal/control/handler/key.go`
- Modify: `cmd/control/main.go`
- Modify: `queries/users.sql`
- Modify: `queries/keys.sql`
- Regenerate: `internal/db/*.sql.go`
- Test: `internal/control/handler/key_test.go`
- Test: `internal/control/handler/phase3_handler_integration_test.go`

- [ ] **Step 1: Write tests**

Cover:

- user list supports `limit` and `offset`.
- user response includes roles.
- key permission update changes RPM/TPM/concurrency/output/streaming.
- key model whitelist replace works.
- key rotate returns a new full key once and revokes old key.
- key list never returns full key.
- cache invalidation runs after permission, whitelist, disable, revoke, and rotate.

- [ ] **Step 2: Run tests to verify RED**

Run:

```bash
go test ./internal/control/handler -run 'User|Key' -count=1
```

Expected: FAIL on missing Phase 3 behavior.

- [ ] **Step 3: Extend queries and regenerate**

Add or complete:

- `ListUsersPaged`
- `ListUserRoles`
- `UpdateKeyPermission`
- `DeleteKeyAllowedModels`
- `AddKeyAllowedModel`
- `ListAllowedModelsForKey`

Run:

```bash
sqlc generate
```

- [ ] **Step 4: Implement user improvements**

Rules:

- Parse `limit` default 50, max 200.
- Parse `offset` default 0.
- Include roles where needed without exposing password hash.
- Existing soft delete behavior remains unchanged.

- [ ] **Step 5: Implement key permission update**

Add:

```text
PUT /api/admin/keys/:id/permissions
```

Request:

```json
{
  "rpm_limit": 60,
  "tpm_limit": 100000,
  "max_concurrent": 5,
  "max_output_tokens": 8192,
  "allow_streaming": true
}
```

- [ ] **Step 6: Implement key model whitelist update**

Add:

```text
PUT /api/admin/keys/:id/models
```

Request:

```json
{
  "model_ids": ["00000000-0000-0000-0000-000000000000"]
}
```

Empty `model_ids` means no explicit whitelist, so Gateway allows all enabled models.

- [ ] **Step 7: Implement key rotation**

Add:

```text
POST /api/admin/keys/:id/rotate
```

Rules:

- Read old key and user.
- Create new active key with same name plus `-rotated` or request-provided name.
- Copy old permissions and allowed models.
- Revoke old key.
- Invalidate old cache.
- Response includes new full key once.

- [ ] **Step 8: Verify**

Run:

```bash
go test ./internal/control/handler -run 'User|Key' -count=1
go test -tags=integration ./internal/control/handler -run Phase3Management -count=1
```

Expected: PASS.

- [ ] **Step 9: Commit**

```bash
git add queries internal/db internal/control/handler cmd/control
git commit -m "feat: complete user and key management api"
```

## Task 5: Complete Provider, Model, Price, and Budget APIs

**Files:**
- Modify: `internal/control/handler/provider.go`
- Modify: `internal/control/handler/model.go`
- Modify: `internal/control/handler/price.go`
- Modify: `internal/control/handler/budget.go`
- Modify: `queries/providers.sql`
- Modify: `queries/models.sql`
- Modify: `queries/prices.sql`
- Modify: `queries/budgets.sql`
- Regenerate: `internal/db/*.sql.go`
- Test: `internal/control/handler/phase3_handler_integration_test.go`

- [ ] **Step 1: Write tests**

Cover:

- Provider response never includes `api_key_encrypted`.
- Provider update can leave API key unchanged when request omits it.
- Model list supports enabled/disabled filter.
- Price creation closes previous active price version when requested.
- Budget update only changes active state or creates a new policy version, not Redis runtime state.

- [ ] **Step 2: Run tests to verify RED**

Run:

```bash
go test -tags=integration ./internal/control/handler -run Phase3Management -count=1
```

Expected: FAIL on missing Phase 3 behavior.

- [ ] **Step 3: Implement safe Provider secret update**

Rules:

- Request field `api_key_encrypted` is optional on update.
- Empty value keeps existing encrypted key.
- Response includes `has_api_key: true|false`, never the encrypted value.

- [ ] **Step 4: Implement model and price improvements**

Rules:

- Model list accepts `enabled=true|false|all`.
- Price list accepts `model_id`.
- Creating a price version validates `effective_from`.
- Historical usage is never recalculated.

- [ ] **Step 5: Implement budget improvements**

Rules:

- List accepts `target_type`, `target_id`, and `is_active`.
- Update endpoint only toggles `is_active`.
- Changing limits requires creating a new policy.

- [ ] **Step 6: Verify**

Run:

```bash
go test ./internal/control/handler -run 'Provider|Model|Price|Budget' -count=1
go test -tags=integration ./internal/control/handler -run Phase3Management -count=1
```

Expected: PASS.

- [ ] **Step 7: Commit**

```bash
git add queries internal/db internal/control/handler
git commit -m "feat: complete provider model price budget api"
```

## Task 6: Add Usage Query Service and APIs

**Files:**
- Create: `internal/control/usagequery/service.go`
- Create: `internal/control/usagequery/service_test.go`
- Modify: `internal/control/handler/usage.go`
- Modify: `cmd/control/main.go`
- Modify: `queries/usage.sql`
- Regenerate: `internal/db/*.sql.go`
- Test: `internal/control/handler/usage_test.go`
- Test: `internal/control/handler/phase3_usage_integration_test.go`

- [ ] **Step 1: Write query service tests**

Cover:

- preset range parsing.
- custom range validation.
- invalid `group_by` rejected.
- limit max enforced.
- response excludes Prompt and full Key.

- [ ] **Step 2: Run tests to verify RED**

Run:

```bash
go test ./internal/control/usagequery -count=1
```

Expected: FAIL because package does not exist.

- [ ] **Step 3: Implement service types**

Use:

```go
type Filters struct {
    Preset string
    StartAt time.Time
    EndAt time.Time
    UserID *uuid.UUID
    KeyID *uuid.UUID
    ProviderID *uuid.UUID
    ModelID *uuid.UUID
    GroupBy string
    Limit int32
    Offset int32
}
```

- [ ] **Step 4: Implement summary, daily, breakdown, and events**

Rules:

- `preset` supports `today`, `7d`, `15d`, `month`, `year`, `custom`.
- Default limit 50, max 500.
- Custom range requires both `start_at` and `end_at`.
- Maximum custom range for normal page query is 366 days.

- [ ] **Step 5: Add handler endpoints**

Register:

```go
admin.GET("/usage/summary", auth.RequireRoles("super_admin", "admin"), usageHandler.Summary)
admin.GET("/usage/daily", auth.RequireRoles("super_admin", "admin"), usageHandler.Daily)
admin.GET("/usage/breakdown", auth.RequireRoles("super_admin", "admin"), usageHandler.Breakdown)
admin.GET("/usage/events", auth.RequireRoles("super_admin", "admin"), usageHandler.Events)
```

- [ ] **Step 6: Verify**

Run:

```bash
go test ./internal/control/usagequery -count=1
go test ./internal/control/handler -run Usage -count=1
go test -tags=integration ./internal/control/handler -run UsageQueries -count=1
```

Expected: PASS.

- [ ] **Step 7: Commit**

```bash
git add queries internal/db internal/control/usagequery internal/control/handler cmd/control
git commit -m "feat: add usage reporting api"
```

## Task 7: Add Export Task APIs

**Files:**
- Create: `internal/control/handler/export.go`
- Create: `internal/control/handler/export_test.go`
- Modify: `cmd/control/main.go`
- Modify: `internal/pkg/config/config.go`
- Test: `internal/control/handler/phase3_export_integration_test.go`

- [ ] **Step 1: Write handler tests**

Cover:

- create export task validates type, preset, filters, range days, and max rows.
- list returns creator task metadata.
- get returns task metadata.
- cancel works for pending/running.
- download rejects pending/failed tasks.
- download never returns raw file path.

- [ ] **Step 2: Run tests to verify RED**

Run:

```bash
go test ./internal/control/handler -run Export -count=1
```

Expected: FAIL because export handler does not exist.

- [ ] **Step 3: Implement export request**

Use:

```go
type CreateExportRequest struct {
    Type string `json:"type" binding:"required,oneof=usage_summary usage_events budget_report"`
    Preset string `json:"preset" binding:"required"`
    StartAt *time.Time `json:"start_at"`
    EndAt *time.Time `json:"end_at"`
    UserID string `json:"user_id"`
    KeyID string `json:"key_id"`
    ProviderID string `json:"provider_id"`
    ModelID string `json:"model_id"`
}
```

- [ ] **Step 4: Implement task APIs**

Routes:

```go
admin.POST("/exports", auth.RequireRoles("super_admin", "admin"), exportHandler.Create)
admin.GET("/exports", auth.RequireRoles("super_admin", "admin"), exportHandler.List)
admin.GET("/exports/:id", auth.RequireRoles("super_admin", "admin"), exportHandler.Get)
admin.POST("/exports/:id/cancel", auth.RequireRoles("super_admin", "admin"), exportHandler.Cancel)
admin.GET("/exports/:id/download", auth.RequireRoles("super_admin", "admin"), exportHandler.Download)
```

Rules:

- `params` stored as JSONB.
- Create writes audit `export.create`.
- Cancel writes audit `export.cancel`.
- Download writes audit `export.download`.
- Download uses `http.ServeFile` only after checking task status and ownership/role.

- [ ] **Step 5: Verify**

Run:

```bash
go test ./internal/control/handler -run Export -count=1
go test -tags=integration ./internal/control/handler -run Export -count=1
```

Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add cmd/control internal/pkg/config internal/control/handler
git commit -m "feat: add export task api"
```

## Task 8: Add Export Worker and CSV Writer

**Files:**
- Create: `internal/worker/exporter/exporter.go`
- Create: `internal/worker/exporter/csv.go`
- Create: `internal/worker/exporter/exporter_test.go`
- Modify: `cmd/worker/main.go`
- Modify: `internal/pkg/config/config.go`
- Modify: `docker-compose.yml` if needed
- Test: `internal/worker/exporter/*_test.go`
- Test: `internal/worker/export_integration_test.go`

- [ ] **Step 1: Write unit tests**

Cover:

- CSV header order.
- masked key output.
- no Prompt or response content fields.
- task claim and success.
- task failure with short error.
- timeout repair.

- [ ] **Step 2: Run tests to verify RED**

Run:

```bash
go test ./internal/worker/exporter -count=1
```

Expected: FAIL because exporter does not exist.

- [ ] **Step 3: Implement CSV writer**

Fields:

```text
date,user_id,user_name,key_id,key_name,masked_key,provider,model,request_count,success_count,error_count,input_tokens,output_tokens,total_tokens,upstream_cost,internal_cost,currency,avg_latency_ms,estimated_count
```

Rules:

- Use `encoding/csv`.
- Write rows incrementally.
- Flush and check `writer.Error()`.
- Never write complete key, provider secret, prompt, or response body.

- [ ] **Step 4: Implement Exporter**

Behavior:

- `RunOnce(ctx)` first calls `FailTimedOutExportTasks`.
- Claim one pending task.
- Create temp file under configured export directory.
- Query usage data through shared query service or fixed export queries.
- Write CSV.
- Rename temp file to final file.
- Complete task with file metadata.
- On error remove temp file and mark failed.

- [ ] **Step 5: Wire Worker**

In `cmd/worker/main.go`:

- Create exporter with pool, config, and query wrapper.
- Run under Redis lock `worker:lock:exporter`.
- Use setting or config interval, default 30 seconds.

- [ ] **Step 6: Verify**

Run:

```bash
go test ./internal/worker/exporter -count=1
go test -tags=integration ./internal/worker -run Export -count=1
```

Expected: PASS.

- [ ] **Step 7: Commit**

```bash
git add cmd/worker internal/pkg/config internal/worker docker-compose.yml
git commit -m "feat: add export worker"
```

## Task 9: Build Web Console Foundation

**Files:**
- Create: `web/src/components/Layout.tsx`
- Create: `web/src/components/ConfirmDialog.tsx`
- Modify: `web/src/App.tsx`
- Modify: `web/src/api/client.ts`
- Modify: `web/src/index.css`
- Modify: `web/src/pages/Dashboard.tsx`

- [ ] **Step 1: Add typed API client functions**

Add functions for:

- users and roles.
- keys and permissions.
- providers, models, prices, budgets.
- usage summary/daily/breakdown/events.
- exports.
- audit.
- settings.

- [ ] **Step 2: Add shared layout**

Implement:

- left navigation with Dashboard, Users, Keys, Providers, Models, Budgets, Usage, Exports, Audit, Settings.
- top bar with username and logout.
- protected content area.

- [ ] **Step 3: Add confirmation dialog**

Use for:

- user delete/disable.
- key disable/revoke/rotate.
- provider disable.
- export cancel.
- setting update.

- [ ] **Step 4: Update routes**

Add routes in `web/src/App.tsx` for all Phase 3 pages.

- [ ] **Step 5: Verify**

Run:

```bash
npm run build --prefix web
```

Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add web/src
git commit -m "feat: add web console foundation"
```

## Task 10: Build Management Pages

**Files:**
- Modify: `web/src/pages/Users.tsx`
- Modify: `web/src/pages/Keys.tsx`
- Create: `web/src/pages/Providers.tsx`
- Create: `web/src/pages/Models.tsx`
- Create: `web/src/pages/Budgets.tsx`

- [ ] **Step 1: Complete Users page**

Support:

- list with pagination.
- create.
- edit display name/email/status.
- delete with confirmation.
- role update for super_admin.

- [ ] **Step 2: Complete Keys page**

Support:

- list masked keys only.
- create with one-time full key display.
- disable/revoke/rotate with confirmation.
- edit permissions.
- edit model whitelist.

- [ ] **Step 3: Add Providers page**

Support:

- list provider state.
- create/update.
- edit secret by replacement only.
- never display stored secret.

- [ ] **Step 4: Add Models page**

Support:

- list models.
- create/update model.
- list prices.
- create price version.

- [ ] **Step 5: Add Budgets page**

Support:

- list budgets.
- create budget.
- enable/disable.
- show target and budget type.

- [ ] **Step 6: Verify**

Run:

```bash
npm run build --prefix web
```

Expected: PASS.

- [ ] **Step 7: Commit**

```bash
git add web/src/pages web/src/api/client.ts
git commit -m "feat: add phase3 management pages"
```

## Task 11: Build Usage, Export, Audit, and Settings Pages

**Files:**
- Create: `web/src/pages/Usage.tsx`
- Create: `web/src/pages/Exports.tsx`
- Create: `web/src/pages/Audit.tsx`
- Create: `web/src/pages/Settings.tsx`
- Modify: `web/src/pages/Dashboard.tsx`
- Modify: `web/src/api/client.ts`

- [ ] **Step 1: Add Usage page**

Support:

- preset selector: today, 7d, 15d, month, year, custom.
- filters: user, key, provider, model.
- summary cards.
- daily table.
- breakdown table.
- events table.

- [ ] **Step 2: Add Exports page**

Support:

- create export task from same filters as Usage page.
- list export tasks.
- cancel pending/running tasks.
- download success task.
- show failed error summary.

- [ ] **Step 3: Add Audit page**

Support:

- list audit logs.
- filters by actor, action, target type, time range.
- pagination.

- [ ] **Step 4: Add Settings page**

Support:

- list settings.
- edit value with expected_version.
- require reason.
- show conflict message on 409.

- [ ] **Step 5: Update Dashboard**

Show:

- today summary.
- 7-day summary.
- Provider circuit state.
- Worker/export status summary if API is available.

- [ ] **Step 6: Verify**

Run:

```bash
npm run build --prefix web
```

Expected: PASS.

- [ ] **Step 7: Commit**

```bash
git add web/src
git commit -m "feat: add reporting export audit settings pages"
```

## Task 12: Add Phase 3 Integration and E2E Coverage

**Files:**
- Create: `internal/control/handler/phase3_management_integration_test.go`
- Create: `internal/control/handler/phase3_usage_integration_test.go`
- Create: `internal/control/handler/phase3_export_integration_test.go`
- Create: `internal/worker/export_integration_test.go`
- Modify: `internal/testutil/containers.go`
- Modify: `internal/testutil/deepseek_mock.go` only if needed

- [ ] **Step 1: Add management integration test**

Flow:

- login admin.
- create user.
- create key.
- update permissions.
- create provider/model/price/budget.
- assert audit rows.
- assert no full key in list responses.

- [ ] **Step 2: Add usage integration test**

Flow:

- seed usage events and daily aggregates.
- call summary, daily, breakdown, events.
- assert totals and filters.
- assert sensitive fields are absent.

- [ ] **Step 3: Add export integration test**

Flow:

- seed usage.
- create export task.
- run Export Worker once.
- download file through Control handler.
- assert CSV contents and sensitive scan.

- [ ] **Step 4: Add Admin rate limit integration test**

Flow:

- configure low limit.
- send requests until 429.
- assert `admin_rate_limited`.
- assert Gateway Key limiter remains independent if Gateway test harness is available.

- [ ] **Step 5: Verify**

Run:

```bash
go test -tags=integration ./internal/control/handler -run Phase3 -count=1
go test -tags=integration ./internal/worker -run Export -count=1
```

Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/control/handler internal/worker internal/testutil
git commit -m "test: add phase3 admin export integration coverage"
```

## Task 13: Final Verification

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

Run targeted searches without printing suspicious values:

```bash
paths=(web/dist internal)
if [ -d logs ]; then paths=(logs "${paths[@]}"); fi
if [ -d exports ]; then paths=(exports "${paths[@]}"); fi
rg -l "deepseek|sk-" "${paths[@]}" -g '!**/*_test.go'
rg -q "sk-[A-Za-z0-9_-]{20,}" "${paths[@]}" -g '!**/*_test.go' && exit 1 || true
```

Expected: no real DeepSeek key, full virtual Key, Prompt, or response body appears.

- [ ] **Step 6: Commit final fixes**

Run only if verification required changes:

```bash
git add .
git commit -m "fix: stabilize phase3 verification"
```

## Self-Review Checklist

- [ ] Phase 3 does not require Phase 4 backup, cleanup, alerting, or capacity planning.
- [ ] Phase 3 does not introduce SGLang or multi-provider routing.
- [ ] Gateway request path remains stable and does not depend on Web Console availability.
- [ ] Admin API has independent rate limits with TTL-backed Redis keys.
- [ ] Export Worker is idempotent enough to avoid duplicate task completion.
- [ ] Export files do not contain full virtual Keys, DeepSeek keys, Prompt, or response bodies.
- [ ] Export data uses the same usage query semantics as reporting pages.
- [ ] System settings updates use optimistic version checks and write config changes.
- [ ] High-risk management actions write audit logs.
- [ ] Web Console builds successfully and uses protected routes.
