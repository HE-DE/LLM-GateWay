# Phase 1 Fix Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Repair Phase 0 and Phase 1 so the LLM-Gateway foundation and admin baseline are buildable, migratable, runnable, authenticated, authorized, audited, and testable.

**Architecture:** Keep the existing single Go module and three binaries. Fix the infrastructure first, then build the minimum Control Plane admin baseline around database-backed users, roles, virtual keys, audit logs, and Redis-backed login rate limiting. Gateway remains limited to health/ready in this fix stage.

**Tech Stack:** Go 1.25+, Gin, sqlc + pgx/v5, PostgreSQL 16, Redis 7.2, Viper, slog, bcrypt, JWT, Docker Compose, React/Vite/TypeScript, testify, testcontainers-go.

---

## File Structure

Expected ownership by area:

| Area | Files |
|---|---|
| Toolchain/container | `go.mod`, `Dockerfile`, `docker-compose.yml`, `Makefile` |
| Config/log/server | `internal/pkg/config/*`, `internal/pkg/log/*`, `internal/pkg/server/*` |
| Migrations/sqlc | `migrations/000001_initial_schema.*.sql`, `queries/*.sql`, `sqlc.yaml`, `internal/db/*` |
| Repos | `internal/repo/*.go`, `internal/repo/*_test.go` |
| Auth/RBAC | `internal/control/auth/*.go`, `internal/control/auth/*_test.go` |
| Admin handlers | `internal/control/handler/*.go`, `internal/control/handler/*_test.go` |
| Services/helpers | `internal/control/service/*.go`, `internal/pkg/crypto/*.go` |
| Worker | `cmd/worker/main.go`, optional `internal/worker/*.go` |
| Frontend | `web/package.json`, `web/src/*`, `web/vite.config.ts` |
| Test utilities | `internal/testutil/*.go` |

## Task 1: Align Toolchain and Docker Build

**Files:**
- Modify: `Dockerfile`
- Modify: `docker-compose.yml`
- Modify: `Makefile`
- Optional modify: `go.mod` only if the team decides to lower Go version instead of updating Docker.

- [ ] **Step 1: Update Docker builder to Go 1.25**

Change `Dockerfile` builder image to a Go version compatible with `go.mod`:

```dockerfile
FROM golang:1.25-alpine AS go-builder
```

Expected: `go mod download` no longer fails with “go.mod requires go >= 1.25.0”.

- [ ] **Step 2: Add frontend build stage**

Add a Node stage:

```dockerfile
FROM node:22-alpine AS web-builder
WORKDIR /app/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build
```

Expected: `web/dist` is produced during Docker build.

- [ ] **Step 3: Copy web dist into runtime image**

In the runtime stage:

```dockerfile
COPY --from=web-builder /app/web/dist /app/web/dist
WORKDIR /app
```

Expected: Control can serve `web/dist` inside the container.

- [ ] **Step 4: Update Compose Redis and env**

In `docker-compose.yml`:

```yaml
redis:
  image: redis:7.2-alpine
```

Remove top-level `version`. Add environment variables to backend services:

```yaml
environment:
  LLM_GATEWAY_DATABASE_HOST: postgres
  LLM_GATEWAY_DATABASE_PORT: "5432"
  LLM_GATEWAY_DATABASE_USER: llm_gateway
  LLM_GATEWAY_DATABASE_PASSWORD: dev-password
  LLM_GATEWAY_DATABASE_DBNAME: llm_gateway
  LLM_GATEWAY_DATABASE_SSLMODE: disable
  LLM_GATEWAY_REDIS_ADDR: redis:6379
```

Control also needs:

```yaml
LLM_GATEWAY_CONTROL_JWT_SECRET: dev-jwt-secret
```

Expected: services do not depend on a host-only `localhost` config.

- [ ] **Step 5: Verify**

Run:

```bash
go build ./cmd/...
docker build -t llm-gateway:phase1-fix .
docker compose config --quiet
```

Expected: all pass.

## Task 2: Fix Initial Migration and sqlc Schema

**Files:**
- Modify: `migrations/000001_initial_schema.up.sql`
- Modify: `migrations/000001_initial_schema.down.sql`
- Create/modify: `queries/roles.sql`
- Modify: `queries/users.sql`
- Modify: `queries/keys.sql`
- Modify: `queries/audit.sql`
- Regenerate: `internal/db/*`

- [ ] **Step 1: Fix partitioned usage table constraints**

Change `usage_events` from:

```sql
id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
```

to:

```sql
id UUID NOT NULL DEFAULT gen_random_uuid(),
```

After table creation, use:

```sql
ALTER TABLE usage_events ADD PRIMARY KEY (id, created_at);
CREATE UNIQUE INDEX idx_usage_events_request_id_created_at ON usage_events(request_id, created_at);
```

Remove the old unique index:

```sql
CREATE UNIQUE INDEX idx_usage_events_request_id ON usage_events(request_id);
```

Expected: PostgreSQL 16 accepts the partitioned table.

- [ ] **Step 2: Add users.department_id FK**

Ensure `departments` is created before `users`, or add the FK after both tables exist:

```sql
ALTER TABLE users
  ADD CONSTRAINT users_department_id_fkey
  FOREIGN KEY (department_id) REFERENCES departments(id);
```

Expected: schema matches design consistency requirements.

- [ ] **Step 3: Seed roles**

At the end of migration:

```sql
INSERT INTO roles (name, description) VALUES
  ('super_admin', 'Full system administrator'),
  ('admin', 'Administrator'),
  ('user', 'Regular user')
ON CONFLICT (name) DO NOTHING;
```

Expected: first boot always has required roles.

- [ ] **Step 4: Add role queries**

Create `queries/roles.sql`:

```sql
-- name: ListRoles :many
SELECT * FROM roles ORDER BY name;

-- name: GetRoleByName :one
SELECT * FROM roles WHERE name = $1;

-- name: ListUserRoles :many
SELECT r.*
FROM roles r
JOIN user_roles ur ON ur.role_id = r.id
WHERE ur.user_id = $1
ORDER BY r.name;

-- name: AssignUserRole :exec
INSERT INTO user_roles (user_id, role_id)
VALUES ($1, $2)
ON CONFLICT DO NOTHING;

-- name: DeleteUserRoles :exec
DELETE FROM user_roles WHERE user_id = $1;
```

Expected: login can load roles from DB.

- [ ] **Step 5: Extend user queries**

Add to `queries/users.sql`:

```sql
-- name: UpdateUser :one
UPDATE users
SET email = $2,
    display_name = $3,
    is_active = $4,
    updated_at = now()
WHERE id = $1 AND deleted_at IS NULL
RETURNING *;

-- name: SoftDeleteUser :exec
UPDATE users
SET deleted_at = now(),
    updated_at = now(),
    is_active = false
WHERE id = $1 AND deleted_at IS NULL;
```

Expected: minimum user CRUD is possible.

- [ ] **Step 6: Extend key queries**

Add to `queries/keys.sql`:

```sql
-- name: ListKeys :many
SELECT * FROM virtual_keys
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: ListKeysByUser :many
SELECT * FROM virtual_keys
WHERE user_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;

-- name: GetKeyByID :one
SELECT * FROM virtual_keys WHERE id = $1;
```

Expected: Key list/status APIs can be implemented without raw SQL.

- [ ] **Step 7: Generate sqlc**

Run:

```bash
sqlc generate
go test ./internal/db ./internal/repo
```

Expected: generated code compiles.

- [ ] **Step 8: Verify migration in PostgreSQL 16**

Run a temporary PostgreSQL 16 container and execute the migration:

```bash
docker run --rm --name llm-gateway-migration-check \
  -e POSTGRES_USER=test \
  -e POSTGRES_PASSWORD=test \
  -e POSTGRES_DB=testdb \
  -d postgres:16-alpine
```

Then:

```bash
docker exec -i llm-gateway-migration-check \
  psql -v ON_ERROR_STOP=1 -U test -d testdb \
  < migrations/000001_initial_schema.up.sql
docker rm -f llm-gateway-migration-check
```

Expected: migration exits 0.

## Task 3: Fix Config, Health/Ready, and Worker Lifecycle

**Files:**
- Modify: `internal/pkg/config/config.go`
- Modify: `internal/pkg/config/config_test.go`
- Modify: `internal/pkg/server/server.go`
- Modify: `cmd/control/main.go`
- Modify: `cmd/worker/main.go`
- Optional create: `internal/worker/runner.go`

- [ ] **Step 1: Add env key replacer**

In `config.Load`:

```go
v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
```

Import `strings`.

Expected: `LLM_GATEWAY_GATEWAY_PORT` maps to `gateway.port`.

- [ ] **Step 2: Add env override tests**

Add test:

```go
func TestLoad_EnvOverrides(t *testing.T) {
	t.Setenv("LLM_GATEWAY_GATEWAY_PORT", "12345")
	t.Setenv("LLM_GATEWAY_CONTROL_JWT_SECRET", "from-env")
	t.Setenv("LLM_GATEWAY_DATABASE_HOST", "db-from-env")
	t.Setenv("LLM_GATEWAY_REDIS_ADDR", "redis-from-env:6379")

	cfg, err := Load("missing-config.yaml")
	require.NoError(t, err)

	assert.Equal(t, 12345, cfg.Gateway.Port)
	assert.Equal(t, "from-env", cfg.Control.JWTSecret)
	assert.Equal(t, "db-from-env", cfg.Database.Host)
	assert.Equal(t, "redis-from-env:6379", cfg.Redis.Addr)
}
```

Expected: test fails before Step 1 and passes after Step 1.

- [ ] **Step 3: Add Control ready endpoint**

Control must create Redis client and register:

```go
router.GET("/ready", server.ReadyHandler(pool, rdb))
```

Expected: Control readiness checks both DB and Redis because login rate limiting depends on Redis.

- [ ] **Step 4: Keep Worker alive**

Replace the 5 second timeout with a ticker loop:

```go
ticker := time.NewTicker(time.Duration(cfg.Worker.AggregatorInterval) * time.Second)
defer ticker.Stop()

for {
	select {
	case <-quit:
		slog.Info("shutting down worker")
		return nil
	case <-ticker.C:
		slog.Info("worker heartbeat")
	}
}
```

Expected: Worker does not exit until SIGINT/SIGTERM.

- [ ] **Step 5: Verify**

Run:

```bash
go test ./internal/pkg/config ./internal/pkg/server ./cmd/...
```

Expected: all pass.

## Task 4: Implement Database-Backed Auth and Login Rate Limit

**Files:**
- Modify: `internal/control/handler/auth.go`
- Modify: `internal/control/auth/rbac.go`
- Modify: `cmd/control/main.go`
- Modify/create: `internal/repo/user_repo.go`
- Modify/create: `internal/control/handler/auth_test.go`
- Modify/create: `internal/control/auth/rbac_test.go`

- [ ] **Step 1: Load roles from DB during login**

Replace hardcoded roles:

```go
token, err := h.jwtMgr.Generate(user.ID, user.Username, []string{"admin"})
```

with roles loaded through `ListUserRoles`.

Expected: token roles match database `user_roles`.

- [ ] **Step 2: Reject inactive users**

After user lookup:

```go
if !user.IsActive {
	c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
	return
}
```

Expected: disabled users cannot login.

- [ ] **Step 3: Add Redis-backed login limiter**

Use Redis in AuthHandler with keys:

```text
admin_login_fail:username:{username}
admin_login_fail:ip:{clientIP}
```

Behavior:

- Before password check, if either key count >= 5, return 429.
- On failed login, increment both keys and set 15 minute TTL.
- On successful login, delete both keys.

Expected: brute-force protection matches Phase 1 requirement.

- [ ] **Step 4: Add tests**

Cover:

- login success returns roles from DB.
- wrong password returns 401.
- user role `user` cannot access `POST /api/admin/users`.
- after threshold failures login returns 429.

Run:

```bash
go test ./internal/control/auth ./internal/control/handler -count=1
```

Expected: pass.

## Task 5: Implement User and Role Management API

**Files:**
- Modify: `cmd/control/main.go`
- Modify: `internal/control/handler/user.go`
- Create: `internal/control/handler/role.go`
- Modify/create: `internal/control/handler/user_test.go`
- Modify/create: `internal/control/handler/role_test.go`

- [ ] **Step 1: Register complete user routes**

In Control:

```go
admin.GET("/users/:id", auth.RequireRoles("super_admin", "admin"), userHandler.Get)
admin.PUT("/users/:id", auth.RequireRoles("super_admin", "admin"), userHandler.Update)
admin.DELETE("/users/:id", auth.RequireRoles("super_admin", "admin"), userHandler.Delete)
admin.PUT("/users/:id/roles", auth.RequireRoles("super_admin"), roleHandler.ReplaceUserRoles)
admin.GET("/roles", auth.RequireRoles("super_admin", "admin"), roleHandler.List)
```

Expected: Phase 1 minimum user/role API surface exists.

- [ ] **Step 2: Implement handlers**

Handlers must:

- parse UUID path params.
- validate required fields.
- never return `password_hash`.
- use soft delete.
- write audit logs for write operations.

Expected: user CRUD and role assignment are usable.

- [ ] **Step 3: Add tests**

Cover:

- admin creates user.
- admin updates user.
- admin soft deletes user.
- super_admin replaces user roles.
- admin cannot replace roles if policy requires super_admin.
- write operations insert audit logs.

Run:

```bash
go test ./internal/control/handler -run 'User|Role' -count=1
```

Expected: pass.

## Task 6: Implement Virtual Key Management API

**Files:**
- Create: `internal/pkg/crypto/key.go`
- Create: `internal/pkg/crypto/key_test.go`
- Create: `internal/control/handler/key.go`
- Modify: `cmd/control/main.go`
- Modify/create: `internal/control/handler/key_test.go`

- [ ] **Step 1: Add key crypto helper**

Implement:

```go
func GenerateVirtualKey() string
func HashKey(plaintext string) string
func PrefixKey(plaintext string) string
func MaskKey(prefix string) string
```

Expected:

- generated keys start with `sk-`.
- hash is SHA-256 hex.
- prefix/masked output never contains full key.

- [ ] **Step 2: Register key routes**

In Control:

```go
admin.POST("/keys", auth.RequireRoles("super_admin", "admin"), keyHandler.Create)
admin.GET("/keys", auth.RequireRoles("super_admin", "admin"), keyHandler.List)
admin.POST("/keys/:id/disable", auth.RequireRoles("super_admin", "admin"), keyHandler.Disable)
admin.POST("/keys/:id/revoke", auth.RequireRoles("super_admin", "admin"), keyHandler.Revoke)
```

Expected: minimum Key CRUD surface exists.

- [ ] **Step 3: Implement create behavior**

Create Key flow:

1. Generate plaintext Key.
2. Hash plaintext Key.
3. Store hash and prefix only.
4. Create default `key_permissions`.
5. Write audit log.
6. Return plaintext Key only in create response.

Expected: database never stores plaintext Key.

- [ ] **Step 4: Implement list/status behavior**

List response must include:

```json
{
  "id": "...",
  "user_id": "...",
  "name": "...",
  "key_prefix": "sk-...",
  "masked_key": "sk-xxxx****",
  "status": "active",
  "created_at": "..."
}
```

Expected: list never returns full Key or hash.

- [ ] **Step 5: Add tests**

Cover:

- create response contains plaintext once.
- DB row stores hash/prefix only.
- list does not include plaintext/hash.
- disable/revoke change status.
- every write inserts audit log.

Run:

```bash
go test ./internal/pkg/crypto ./internal/control/handler -run Key -count=1
```

Expected: pass.

## Task 7: Wire Audit Logging Consistently

**Files:**
- Modify: `internal/control/handler/audit.go`
- Modify: `internal/control/handler/user.go`
- Modify: `internal/control/handler/role.go`
- Modify: `internal/control/handler/key.go`
- Modify: `queries/audit.sql`

- [ ] **Step 1: Add audit query for listing**

Add to `queries/audit.sql`:

```sql
-- name: ListAuditLogs :many
SELECT *
FROM audit_logs
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;
```

Expected: audit logs can be queried.

- [ ] **Step 2: Register audit read route**

```go
admin.GET("/audit", auth.RequireRoles("super_admin", "admin"), auditHandler.List)
```

Expected: admin can inspect audit logs.

- [ ] **Step 3: Ensure all write handlers call audit**

Write audit actions:

```text
user.create
user.update
user.delete
user.roles.replace
key.create
key.disable
key.revoke
```

Expected: every management write operation has an audit record.

- [ ] **Step 4: Verify**

Run:

```bash
go test ./internal/control/handler -run Audit -count=1
go test -tags=integration ./internal/control/handler -run Audit -count=1
```

Expected: pass.

## Task 8: Repair Integration Test Infrastructure

**Files:**
- Create: `internal/testutil/containers.go`
- Create: `internal/testutil/migrations.go`
- Create: `internal/testutil/seed.go`
- Modify: `internal/repo/user_repo_test.go`
- Create/modify: `internal/repo/*_test.go`
- Create/modify: `internal/control/handler/*_test.go`

- [ ] **Step 1: Remove compile error**

Delete unused `ctx` in `internal/repo/user_repo_test.go`, or use it in actual repo calls.

Expected:

```bash
go test -tags=integration ./internal/repo
```

no longer fails at compile time.

- [ ] **Step 2: Add migration helper**

Implement helper that reads `migrations/000001_initial_schema.up.sql` and executes it against test DB using pgx.

Expected: tests do not require external `migrate` binary.

- [ ] **Step 3: Add repository integration tests**

Tests must cover:

- migration success.
- seed roles exist.
- user create/list/update/delete.
- role assign/list.
- key create/list/status update.
- audit insert/list.

Expected:

```bash
go test -tags=integration ./internal/repo -count=1
```

passes.

- [ ] **Step 4: Add handler integration tests**

Use `httptest` with real DB and Redis containers.

Expected:

```bash
go test -tags=integration ./internal/control/handler -count=1
```

passes.

## Task 9: Frontend Minimum Admin Baseline

**Files:**
- Modify: `web/src/App.tsx`
- Modify: `web/src/api/client.ts`
- Modify: `web/src/pages/Dashboard.tsx`
- Create: `web/src/pages/Users.tsx`
- Create: `web/src/pages/Keys.tsx`

- [ ] **Step 1: Keep login flow**

Ensure Login stores token and username after `/api/admin/login`.

Expected: existing behavior remains.

- [ ] **Step 2: Add navigation from Dashboard**

Dashboard should link to:

```text
/users
/keys
```

Expected: admin can reach minimum management pages.

- [ ] **Step 3: Add Users page**

Users page fetches `GET /api/admin/users` and renders username, email, display name, active status.

Expected: page proves user API is wired.

- [ ] **Step 4: Add Keys page**

Keys page fetches `GET /api/admin/keys` and renders name, masked key, status, created time.

Expected: page never displays full Key except create response if create UI is added.

- [ ] **Step 5: Verify**

Run:

```bash
npm ci --prefix web
npm run build --prefix web
```

Expected: pass.

## Task 10: Final Verification

**Files:**
- Modify: `docs/codex/design/phase1-fix/*` only if implementation discovers required plan updates.

- [ ] **Step 1: Run backend checks**

```bash
go test -race ./...
go test -tags=integration ./...
go build ./cmd/...
```

Expected: pass.

- [ ] **Step 2: Run frontend checks**

```bash
npm ci --prefix web
npm run build --prefix web
```

Expected: pass.

- [ ] **Step 3: Run container checks**

```bash
docker compose build
docker compose up -d
docker compose ps
```

Expected: all services running or healthy as applicable.

- [ ] **Step 4: Run HTTP smoke**

```bash
curl -f http://localhost:10080/health
curl -f http://localhost:10080/ready
curl -f http://localhost:10086/health
curl -f http://localhost:10086/ready
```

Expected: all return 200 in healthy environment.

- [ ] **Step 5: Shut down compose**

```bash
docker compose down
```

Expected: services stop cleanly.

