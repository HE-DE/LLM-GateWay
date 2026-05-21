# Phase 3 技术选型

## 1. 选型原则

Phase 3 不替换 Phase 2 的基础栈。技术选择以“可管理、可查询、可导出”和“后台能力不影响 Gateway 主链路”为优先级：

- Go/Gin 继续承载 Control API 和 Worker。
- PostgreSQL 继续作为配置、usage、导出任务和审计的最终数据源。
- Redis 仅用于 Admin API 限流和短期状态，不作为报表最终账本。
- sqlc + pgx 继续作为数据访问层。
- React/Vite/TypeScript 继续作为 Web Console。
- 导出首期使用 CSV 本地文件，不引入对象存储、XLSX 库或队列平台。

## 2. 后端运行时

保留：**Go 1.25.x**

理由：

- 当前 `go.mod` 已声明 Go 1.25。
- Phase 1/2 已用 Go 1.25 完成 Docker build 和测试基线。
- Phase 3 主要是 Control API、查询和 Worker，不需要新语言特性。

约束：

- 所有新增代码必须通过 `go test -race ./...`。
- 导出 Worker 不得在内存中一次性加载 10 万行数据。
- 后台查询必须有分页和时间范围限制。

## 3. HTTP 框架

保留：**Gin 1.12.x**

用途：

- `/api/admin/*` 管理 API。
- 认证下载导出文件。
- 健康检查和就绪检查继续复用现有 server helper。

新增中间件：

- `internal/control/middleware/admin_ratelimit.go`：Redis 分钟窗口限流。
- `internal/control/middleware/security_headers.go`：后台安全响应头。

不引入：

- 独立 GraphQL 层。
- 新的 BFF 框架。

原因：

- 当前 REST API 已覆盖后台基础能力。
- Phase 3 的关键是查询、导出和安全，不需要改 API 范式。

## 4. 数据访问

保留：**sqlc + pgx**

新增或扩展 query 文件：

- `queries/users.sql`：分页、搜索、角色关联查询。
- `queries/keys.sql`：权限更新、轮换、模型白名单。
- `queries/usage.sql`：summary、daily、breakdown、events 查询。
- `queries/exports.sql`：导出任务创建、领取、心跳、完成、失败、取消、下载元数据。
- `queries/settings.sql`：系统设置读写和版本检查。
- `queries/audit.sql`：审计分页和筛选。
- `queries/worker.sql`：Export Worker 水位线或心跳。

约束：

- 所有动态筛选优先通过 SQL 参数表达。
- `group_by` 这类字段白名单后再拼接或拆成多个固定 sqlc 查询。
- 不把完整虚拟 Key、Provider 密钥、Prompt 或响应正文纳入查询返回。

## 5. 数据库迁移

新增迁移建议：

- `migrations/000003_phase3_admin_export.up.sql`
- `migrations/000003_phase3_admin_export.down.sql`

新增表：

| 表 | 用途 |
|---|---|
| `system_settings` | 系统设置当前值和版本 |
| `export_download_tokens` | 短期下载令牌，避免暴露文件路径 |

扩展表：

| 表 | 扩展 |
|---|---|
| `export_tasks` | 增加 `started_at`、`completed_at`、`expires_at`、`download_token_hash` 可选字段，或使用独立下载 token 表 |
| `key_allowed_models` | Phase 2 已存在，Phase 3 补 Control API |

如果为了保持范围更小，可以不修改 `export_tasks` 表结构，只使用现有 `heartbeat_at`、`status`、`file_path`、`file_size_bytes`、`record_count`、`error_message`、`params` 完成首期导出。`system_settings` 是 Phase 3 必需项，因为总纲要求系统设置版本控制。

## 6. 报表查询

推荐：**PostgreSQL 查询服务 + 受限参数**

查询源：

- 周期统计优先使用 `daily_aggregates`。
- 今日实时统计可从 Redis `stats:today:global` 读取，也可以在详情查询中直接查 `usage_events`。
- 明细分页使用 `usage_events` 时间范围和索引。

不引入：

- ClickHouse、Elasticsearch、OLAP 引擎。

原因：

- 当前目标规模约 50 人，预留 100-300 人。
- Phase 2 已有日聚合和分区管理。
- 引入分析数据库会增加运维和一致性成本。

性能限制：

- 默认查询范围不超过 31 天。
- 导出最大范围默认 366 天。
- 明细分页默认 50，最大 500。
- breakdown 限制 group_by 白名单和 limit。

## 7. 导出格式与文件

推荐：**标准库 `encoding/csv` + 本地受控目录**

理由：

- CSV 足以满足首期导出验收。
- 标准库稳定，无额外依赖。
- XLSX 会引入内存、格式和依赖复杂度，后续可作为增强。

文件策略：

- 默认目录：`exports/`，通过配置覆盖。
- 文件名：`{export_task_id}.csv`。
- 临时文件：`{export_task_id}.tmp`，成功后原子 rename。
- CSV 编码：UTF-8。
- 字段固定，不由用户自定义列。

安全策略：

- 下载必须经 `/api/admin/exports/:id/download`。
- Control API 校验 JWT、RBAC 和任务归属权限。
- 不暴露本地文件路径。
- 导出内容只包含脱敏 Key 标识。

## 8. Export Worker

推荐：**现有 Worker 进程内 ticker + PostgreSQL 任务状态 + Redis 临时锁**

理由：

- Phase 2 Worker 已有 ticker、Redis lock 和水位线模式。
- 导出任务量预计低，PostgreSQL 任务表足够。
- 不需要 Asynq、Temporal、Kafka 或 RabbitMQ。

任务领取：

- 使用 `SELECT ... FOR UPDATE SKIP LOCKED` 领取 pending 任务。
- 或使用 `UPDATE ... WHERE id = (SELECT ...) RETURNING *` 原子领取。
- 多 Worker 副本不会重复生成同一任务。

心跳：

- 导出 Worker 每处理固定行数或固定时间刷新 `heartbeat_at`。
- 超过 `export.task_timeout_seconds` 的 running 任务标记 failed，错误码 `export_timeout`。

失败处理：

- 错误信息保存短摘要。
- 不保存 SQL、文件系统绝对路径、完整查询参数中的敏感字段。

## 9. Admin API 限流

推荐：**Redis INCR + EXPIRE 分钟窗口**

理由：

- 已有 Redis 依赖。
- 后台限流只需粗粒度保护。
- 与 Gateway 限流隔离，避免 Key 调用限流和管理后台限流互相影响。

实现：

- `admin:ratelimit:login:{ip_or_username}:{minute}`
- `admin:ratelimit:user:{user_id}:{minute}`
- `admin:ratelimit:audit:{user_id}:{minute}`
- `admin:ratelimit:export:{user_id}:{minute}`

TTL：

- 分钟窗口 key 设置 2 分钟 TTL。
- Redis 不可用时，登录可沿用现有登录 limiter；其他后台高风险操作返回 503。

## 10. 系统设置

推荐：**PostgreSQL `system_settings` + 乐观版本**

字段：

- `config_key VARCHAR(128) PRIMARY KEY`
- `config_value JSONB NOT NULL`
- `version INT NOT NULL`
- `description TEXT NOT NULL DEFAULT ''`
- `updated_by UUID REFERENCES users(id)`
- `updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`

更新：

- 请求携带 `expected_version`。
- SQL 条件包含 `version = $expected_version`。
- 成功后 `version = version + 1`。
- 同步写入 `config_changes` 和 `audit_logs`。

不使用：

- 配置文件热加载。
- Redis 作为配置主存储。

原因：

- 总纲要求数据库是运行时配置源。
- 版本冲突必须可审计。

## 11. 前端

保留：**React 19 + Vite 8 + TypeScript**

新增：

- 页面级路由和共享后台 layout。
- API client 类型化响应。
- 表格、筛选栏、分页、确认弹窗和表单组件。

不引入：

- 大型组件库。
- 状态管理框架。
- 图表库作为阻塞项。

原因：

- 当前前端体量小，Phase 3 可以用原生 React state 和 CSS 完成后台工具体验。
- 复杂图表和组件库会增加构建体积和集成风险。

安全要求：

- JWT 当前仍存 `localStorage`，Phase 3 至少降低暴露面：不引入第三方脚本、不使用 HTML 注入、登出清理、401 统一跳转。
- 如果改为 HttpOnly Cookie，需要同步 CSRF token 机制，范围较大。Phase 3 可将 Cookie 化列为后续增强，先实现 CSRF header 校验和安全头。

## 12. 测试工具

保留：

- Go `testing`
- `testify`
- `testcontainers-go`
- PostgreSQL 和 Redis testcontainers
- Vite/TypeScript build

新增：

- Export Worker integration tests。
- Usage query service tests。
- Admin rate limit middleware tests。
- Settings optimistic lock tests。
- Frontend API client and page smoke tests，如当前工具链不具备前端 test runner，则以 TypeScript build 覆盖静态验证。

不引入：

- Playwright 作为 Phase 3 阻断项。
- k6/Locust 作为 Phase 3 阻断项。

原因：

- Phase 3 验收主要靠 API、Worker 和构建。
- 浏览器 E2E 可以在后续 UI 稳定后补充。
