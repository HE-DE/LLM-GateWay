# LLM-Gateway Phase 0 + Phase 1 审核报告

审核日期：2026-05-20  
审核角色：独立技术审核员  
审核范围：`docs/claude/design/phase1/design-details.md`、`tech-selection.md`、`testing-strategy.md`、`docs/superpowers/plans/2026-05-19-llm-gateway-phase1.md` 中的 Iteration 0（项目基础）与 Iteration 1（管理后台基础）。

## 总结结论

**未达到 Phase 0 与 Phase 1 的设计目标。**

当前仓库具备 Go module、三入口二进制、基础配置、部分数据库 schema、少量 Admin 登录/用户 API、React 登录页骨架；但存在多个阻断项：

- Docker 镜像无法构建，`docker compose up` 一键启动目标不成立。
- 初始 PostgreSQL 迁移无法执行，数据库基础设施目标不成立。
- 管理后台只实现登录、用户创建/列表的一小部分，角色关联、Key CRUD、审计闭环、登录限流均未达到 Phase 1 目标。
- 集成测试在 `integration` tag 下无法编译，测试策略没有落地。
- 前端不是设计指定的 React 18 + shadcn/ui，且只有登录页和占位仪表盘。

建议判定为：**Phase 0 未通过，Phase 1 未通过。**

## 关键阻断问题

### P0-1 数据库初始迁移无法执行

证据：

- [migrations/000001_initial_schema.up.sql](/home/fzy/software/work/LLM-Gateway/migrations/000001_initial_schema.up.sql:127) 将 `usage_events` 声明为 `PARTITION BY RANGE (created_at)`。
- 同表 [line 128](/home/fzy/software/work/LLM-Gateway/migrations/000001_initial_schema.up.sql:128) 使用 `id UUID PRIMARY KEY`，但主键没有包含分区键 `created_at`。
- [line 161](/home/fzy/software/work/LLM-Gateway/migrations/000001_initial_schema.up.sql:161) 又创建 `request_id` 全局唯一索引，也没有包含分区键。

实际验证：

```text
docker run postgres:16-alpine + psql < migrations/000001_initial_schema.up.sql
ERROR: unique constraint on partitioned table must include all partitioning columns
DETAIL: PRIMARY KEY constraint on table "usage_events" lacks column "created_at" which is part of the partition key.
```

影响：

- `make db-migrate` 无法成功。
- `docker compose up` 即使服务启动，也没有可用 schema。
- Phase 0 完成标准“PostgreSQL 初始 schema 迁移成功”不满足。

### P0-2 Docker 镜像无法构建

证据：

- [go.mod](/home/fzy/software/work/LLM-Gateway/go.mod:3) 要求 `go 1.25.0`。
- [Dockerfile](/home/fzy/software/work/LLM-Gateway/Dockerfile:1) 使用 `golang:1.22-alpine`。

实际验证：

```text
docker build -t llm-gateway-audit:local .
go: go.mod requires go >= 1.25.0 (running go 1.22.12; GOTOOLCHAIN=local)
```

影响：

- `docker compose build` 失败。
- Phase 0 完成标准“docker compose up 一键启动全部服务”不满足。

### P0-3 配置环境变量覆盖未按常规方式工作

证据：

- [internal/pkg/config/config.go](/home/fzy/software/work/LLM-Gateway/internal/pkg/config/config.go:67) 设置了 `LLM_GATEWAY` 前缀和 `AutomaticEnv()`，但没有 `SetEnvKeyReplacer` 将配置路径中的 `.` 映射为 `_`。

实际验证：

```text
LLM_GATEWAY_GATEWAY_PORT=12345 go test ./internal/pkg/config -run TestLoad_Defaults -count=1
ok
```

该测试仍通过，说明 `gateway.port` 仍为默认值 `10080`，`LLM_GATEWAY_GATEWAY_PORT` 没有覆盖配置。

影响：

- 计划中“Viper 配置加载 + 环境变量覆盖”未达标。
- 容器部署很难通过环境变量覆盖端口、DB、Redis、JWT secret 等配置。

### P1-1 登录/RBAC 未使用数据库角色，所有成功登录用户都被授予 admin

证据：

- [internal/control/handler/auth.go](/home/fzy/software/work/LLM-Gateway/internal/control/handler/auth.go:61) 生成 JWT 时硬编码 `[]string{"admin"}`。
- [internal/control/auth/rbac.go](/home/fzy/software/work/LLM-Gateway/internal/control/auth/rbac.go:33) RBAC 只检查 JWT claims 中的角色，不查询数据库角色关联。
- 迁移创建了 `roles` 和 `user_roles` 表，但没有 seed `super_admin/admin/user`，也没有查询用户角色的 SQL。

影响：

- “普通用户无法访问管理 API”不成立：任何能登录的用户都会获得 `admin`。
- “可创建用户并分配角色”未实现。
- Phase 1 RBAC 目标未达标。

### P1-2 管理 API 只实现了用户创建/列表，远未覆盖 Phase 1 基础管理能力

证据：

- [cmd/control/main.go](/home/fzy/software/work/LLM-Gateway/cmd/control/main.go:58) 只注册了 `/api/admin/login`。
- [cmd/control/main.go](/home/fzy/software/work/LLM-Gateway/cmd/control/main.go:63) 和 [line 64](/home/fzy/software/work/LLM-Gateway/cmd/control/main.go:64) 只注册了 `POST /api/admin/users`、`GET /api/admin/users`。
- 未发现 `/api/admin/departments`、`/api/admin/projects`、`/api/admin/keys`、`/api/admin/audit`、`/api/admin/system` 等设计接口实现。

影响：

- Iteration 1 的用户/部门/项目 CRUD、Key 基础 CRUD、审计查询、系统设置均未完成。
- 用户更新/删除、角色分配也未完成。

### P1-3 审计日志基础设施未接入管理写操作

证据：

- [internal/control/handler/audit.go](/home/fzy/software/work/LLM-Gateway/internal/control/handler/audit.go:13) 只提供 `AuditWrite` 函数。
- `rg "AuditWrite"` 只找到函数定义，未在用户创建等写操作中调用。
- [internal/control/handler/user.go](/home/fzy/software/work/LLM-Gateway/internal/control/handler/user.go:28) 创建用户后直接返回响应，没有写 `audit_logs`。

影响：

- “所有管理写操作进入 audit_logs”未达标。
- 安全验收“管理写操作审计”未达标。

### P1-4 登录暴力破解防护未实现

证据：

- [cmd/control/main.go](/home/fzy/software/work/LLM-Gateway/cmd/control/main.go:38) Control 只连接 PostgreSQL，没有 Redis client。
- [internal/control/handler/auth.go](/home/fzy/software/work/LLM-Gateway/internal/control/handler/auth.go:38) 登录逻辑只查用户和 bcrypt 校验，没有失败计数/限流。

影响：

- Iteration 1 “连续错误 5 次后限流”未达标。
- 安全设计“登录暴力破解防护”未落地。

### P1-5 集成测试层不可用

证据：

- [internal/repo/user_repo_test.go](/home/fzy/software/work/LLM-Gateway/internal/repo/user_repo_test.go:61) 定义 `ctx := context.Background()` 后未使用。

实际验证：

```text
go test -tags=integration ./...
internal/repo/user_repo_test.go:61:2: declared and not used: ctx
FAIL github.com/company/llm-gateway/internal/repo [build failed]
```

影响：

- 测试策略要求的 testcontainers 集成测试没有可运行基线。
- Repo/handler/worker/provider 集成覆盖均未达成。

## Phase 0 逐项审核

| 项目 | 设计/计划目标 | 实现状态 | 结论 |
|---|---|---:|---|
| Go module + 三入口 | `cmd/gateway`、`cmd/control`、`cmd/worker` 可编译 | 三入口存在，本地 `go build ./cmd/...` 通过 | 通过 |
| 目录骨架 | gateway/control/worker/domain/repo/provider/pkg 等骨架 | 多数目录存在，但 `internal/gateway`、`internal/worker`、`provider` 实现缺失 | 部分通过 |
| Docker Compose | postgres、redis、gateway、control、worker 一键启动 | Compose 文件存在，但 Docker build 因 Go 版本失败 | 不通过 |
| PostgreSQL schema | 初始迁移成功 | 迁移在 `usage_events` 分区表主键处失败 | 不通过 |
| sqlc 配置 | `sqlc generate` 无错误 | `sqlc generate` 通过 | 通过 |
| 配置加载 | 默认值、文件覆盖、环境变量覆盖 | 默认值/文件覆盖有测试；环境变量覆盖未按预期工作 | 部分通过 |
| slog 初始化 | JSON/text 可切换，敏感字段脱敏 | 基础实现存在，仅脱敏 `api_key`/`key_hash`，未覆盖 prompt/response/Authorization | 部分通过 |
| Makefile | build/test/lint/dev/db-migrate/sqlc | 文件存在；`dev` 依赖 `.air.toml` 未提供，`lint` 依赖未配置 `.golangci.yml` | 部分通过 |
| `.golangci.yml` + CI | lint 规则与 CI 基础 | 未发现 `.golangci.yml` 或 CI 配置 | 不通过 |
| `/health` | Gateway health 200 | Gateway 实现；Control 也有 health | 通过 |
| `/ready` | 检查 DB + Redis，异常 503 | Gateway 实现；Control 没有 ready；未做端到端验证，且 Docker/DB 迁移阻断 | 部分通过 |
| Worker 基础 | 常驻 worker，为后续 cron 做准备 | [cmd/worker/main.go](/home/fzy/software/work/LLM-Gateway/cmd/worker/main.go:54) 5 秒后自动退出 | 不通过 |

Phase 0 总体结论：**不通过**。主要阻断是 Docker 构建失败和数据库迁移失败。

## Phase 1 逐项审核

| 项目 | 设计/计划目标 | 实现状态 | 结论 |
|---|---|---:|---|
| 用户 CRUD API | `/api/admin/users` RESTful | 只有 Create/List；无 Get/Update/Delete；无角色分配 | 部分通过 |
| 部门/项目 CRUD | `/api/admin/departments`、`/api/admin/projects` | 未实现 | 不通过 |
| 角色定义 + 用户角色关联 | seed `super_admin/admin/user`，用户可分配角色 | 表存在；无 seed、无查询、无分配 API | 不通过 |
| 登录 + JWT | `/api/admin/login` 返回 token，错误密码 401 | 基础实现存在 | 部分通过 |
| RBAC | 普通用户不能访问管理 API | 角色硬编码为 `admin`，无法表达普通用户 | 不通过 |
| 审计日志 | 所有管理写操作写入 `audit_logs` | 函数存在但未接入 | 不通过 |
| React 初始化 | Vite + TypeScript + shadcn/ui | Vite/TS 存在；依赖为 React 19，不是 React 18；未使用 shadcn/ui | 部分通过 |
| 登录页 | 可输入用户名密码登录，成功跳转 | 页面存在，调用登录接口并存 token | 部分通过 |
| 管理后台基础 | 可创建用户、分配角色、基础管理 | 只有占位 Dashboard，无用户管理页面/角色页面/Key 页面 | 不通过 |
| 密码哈希 | bcrypt 存储 | 创建用户使用 bcrypt | 通过 |
| 登录速率限制 | Redis 计数限制错误登录 | 未实现 | 不通过 |
| Key 基础 CRUD | 虚拟 Key 管理基础 | 只有 sqlc 查询，无 handler/service/API | 不通过 |

Phase 1 总体结论：**不通过**。当前只能算认证与用户 API 的早期原型，未形成“管理后台基础”。

## 技术选型符合度

| 技术项 | 设计目标 | 当前实现 | 结论 |
|---|---|---:|---|
| Go | 1.22+ | `go.mod` 为 1.25.0，本地 Go 1.26 可跑 | 通过，但与 Dockerfile 冲突 |
| Gin | 1.10+ | v1.12.0 | 通过 |
| PostgreSQL | 16 | Compose 使用 `postgres:16-alpine` | 通过 |
| Redis | 7.2+ | Compose 使用 `redis:7-alpine`，不是明确 7.2+ | 部分通过 |
| React + TypeScript | React 18 + TS 5.x | React 19 + TS 6 | 偏离 |
| Vite | 6.x | Vite 8 | 偏离 |
| shadcn/ui | latest | 未引入 Radix/shadcn 组件 | 不通过 |
| sqlc + pgx | sqlc + pgx/v5 | 已使用 | 通过 |
| golang-migrate | 迁移工具 | Makefile 依赖外部 `migrate`，未纳入镜像/工具管理 | 部分通过 |
| Viper | 配置管理 | 已使用，但环境变量覆盖有缺陷 | 部分通过 |
| slog | 结构化日志 | 已使用 | 部分通过 |
| testcontainers | 集成测试 | 依赖存在，测试不可编译 | 不通过 |

## 测试策略符合度

当前测试与策略差距较大：

- 单元测试只覆盖 `internal/control/auth` 和 `internal/pkg/config`，未覆盖 gateway middleware、budget、proxy、domain key、crypto 等 P0/P1 重点。
- 集成测试启用后编译失败。
- 没有 E2E 测试目录或脚本。
- 没有性能 benchmark。
- 没有安全验收测试。
- 没有 CI 配置和覆盖率检查。

已执行验证命令：

```text
go build ./cmd/...                    PASS
go test ./...                         PASS
go test -race ./...                   PASS
sqlc generate                         PASS
docker compose config --quiet         PASS, 但提示 version 字段 obsolete
npm ci && npm run build               PASS
go test -tags=integration ./...       FAIL
docker build -t llm-gateway-audit:local . FAIL
postgres:16 执行初始迁移              FAIL
```

说明：

- `npm run build` 需要先执行 `npm ci`；验证后已删除本次生成的 `web/node_modules` 和 `web/dist`。
- 临时 Postgres 容器已删除。

## 其他风险与偏差

- [cmd/control/main.go](/home/fzy/software/work/LLM-Gateway/cmd/control/main.go:53) 用 `router.Static("/", "web/dist")` 挂载 SPA，但当前仓库不保留 `web/dist`；Dockerfile 也没有构建前端或复制 dist，容器内 Control 无法提供前端静态资源。
- [cmd/worker/main.go](/home/fzy/software/work/LLM-Gateway/cmd/worker/main.go:58) Worker 5 秒后退出，不符合 Compose 中长期运行服务的预期。
- `users.department_id` 没有外键约束到 `departments(id)`，与设计的数据一致性目标不完全一致。
- `key_permissions` 没有模型白名单字段/表，无法支撑模型权限匹配。
- `virtual_keys` schema 只保存 hash/prefix，方向正确；但 Key 生成、一次性明文展示、Redis 缓存、禁用立即生效等均未实现。
- Control 没有 `/ready`，只有 Gateway 有 DB + Redis ready；管理面自身数据库可用性无法被编排/探针检查。
- `router.Static("/", "web/dist")` 放在 API 路由前，存在路由匹配/SPA fallback 行为不确定风险，需要用真实 HTTP 测试确认。
- `go test -race ./...` 会扫描 `web/node_modules` 中的 Go 包；仓库若保留 node_modules 会污染 Go 测试范围，应通过目录布局或命令规避。

## 建议修复顺序

1. 先修 Phase 0 阻断项：统一 Go 版本与 Dockerfile；修正分区表主键/唯一约束；确保 `docker compose build` 和 `make db-migrate` 可重复通过。
2. 补齐配置环境变量覆盖：增加 env key replacer，并用测试覆盖 `LLM_GATEWAY_DATABASE_HOST`、`LLM_GATEWAY_CONTROL_JWT_SECRET` 等。
3. 让 Worker 成为长期运行进程，即使任务只是 ticker/heartbeat 骨架，也不能 5 秒退出。
4. 建立角色 seed、用户角色查询和分配 API；登录 JWT 必须来自数据库角色，而不是硬编码 `admin`。
5. 将审计写入接入所有管理写操作，至少先覆盖创建用户、更新用户、禁用/创建 Key。
6. 补齐 Phase 1 最小 API：用户完整 CRUD、角色分配、Key 创建/禁用/吊销、审计查询。
7. 修复 integration 测试编译问题，并让 testcontainers 测试实际运行迁移和 repo CRUD。
8. 明确前端技术栈是否接受 React 19/Vite 8；若不接受，回退到设计选型；若接受，更新设计文档。

