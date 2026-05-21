# Phase 2 技术选型

## 1. 选型原则

Phase 2 不更换 Phase 1 Fix 的基础栈。技术选择以“最小可验收链路”和“账本一致性”为优先级：

- Go/Gin 继续承载 Gateway、Control、Worker。
- PostgreSQL 是最终账本。
- Redis 是请求路径上的快速状态、缓存和原子计数。
- sqlc + pgx 继续作为数据访问层。
- testcontainers 继续作为集成测试基础设施。
- 前端只做构建兼容和必要入口，不作为 Phase 2 主战场。

## 2. 后端运行时

保留：**Go 1.25.x**

理由：

- 当前 `go.mod` 已声明 `go 1.25.0`。
- Phase 1 Fix 已将 Docker builder 目标对齐到 Go 1.25。
- Phase 2 不需要引入 Go 1.26 专属语法。

约束：

- 所有新增代码必须 `go test -race ./...` 通过。
- 请求链路避免全局可变状态；必须通过 Redis/PostgreSQL 共享状态。

## 3. HTTP 框架

保留：**Gin 1.12.x**

用途：

- Gateway `/v1/chat/completions`、`/v1/models`。
- Control `/api/admin/*` 最小管理 API。
- Health/ready 复用现有 `internal/pkg/server`。

补充要求：

- Gateway 使用中间件拆分鉴权、限流、预算、熔断和 request_id。
- SSE 流式响应使用 Gin 的 writer/flusher 能力，但流式解析放在独立 proxy/provider 包，避免 handler 变成大函数。

## 4. Provider 客户端

推荐：**标准库 `net/http` + 小型内部 Provider 接口**

理由：

- DeepSeek 提供 OpenAI-compatible HTTP API，标准库足够。
- 不引入 OpenAI SDK，避免 SDK 类型和错误语义绑死平台内部接口。
- 流式 SSE 只需要逐行解析 `data:` 事件，内部实现更容易控制 usage 捕获、客户端断开和上游取消。

实现边界：

- `internal/provider/interface.go` 定义 ChatRequest、ChatResponse、ChatUsage、StreamEvent、ProviderError。
- `internal/provider/deepseek/client.go` 实现 DeepSeek HTTP 调用。
- `internal/gateway/proxy` 或 `internal/gateway/handler` 只依赖 Provider 接口。

错误映射：

| 上游/平台错误 | HTTP | 平台错误码 |
|---|---:|---|
| 上游 401/403 | 502 | `provider_auth_error` |
| 上游 429 | 503 | `provider_rate_limited` |
| 上游 5xx | 502 | `provider_error` |
| 上游超时 | 504 | `provider_timeout` |
| Provider 熔断 | 503 | `provider_circuit_open` |
| 客户端断开 | 499 语义日志，不强行返回 | `client_cancelled` |

## 5. Token 估算

Phase 2 推荐：**先使用保守估算器，不引入 tokenizer 依赖**

理由：

- DeepSeek 成功响应通常会返回 usage，估算只用于 usage 缺失、流式中断和请求前预算预占。
- Go 生态 tokenizer 引入成本和模型差异较大，容易拖慢 Phase 2。
- 预算强约束需要偏保守，估算偏高比低估更安全。

估算规则：

- 输入：按 messages JSON 文本长度除以 3 后向上取整，最小为 1。
- 输出预占：优先请求 `max_tokens`；缺失时使用 Key `max_output_tokens`；再缺失使用配置默认 1024。
- 流式输出估算：按已转发文本长度除以 3 后向上取整。
- 所有估算写入 `usage_source=estimated`、`is_estimated=true`。

后续扩展：

- 如果需要更精确统计，可在 Phase 3/4 引入 tokenizer 包，并以同一 Estimator 接口替换。

## 6. 价格与金额精度

数据库：继续使用 **PostgreSQL DECIMAL**。

Redis：使用 **micros 整数** 表示金额。

理由：

- Redis INCRBY 不适合 Decimal。
- 使用 micros 可以避免浮点累计误差。
- 数据库写入 usage 时保留 DECIMAL 快照，满足历史价格不重算。

换算：

- `cost_micros = round(cost * 1_000_000)`。
- 预算 Redis 状态只比较 micros。
- API 响应展示可转回小数。

## 7. Redis

保留：**Redis 7.2-alpine**

Phase 2 用途：

- Key 鉴权缓存。
- RPM/TPM/并发限流。
- 预算预占和修正。
- Provider 熔断状态。
- 今日实时统计。
- Worker 临时锁。

原子性选择：

- 多预算策略预占使用 Lua 脚本，保证检查、写入、回滚在 Redis 内原子完成。
- 单计数器限流使用 pipeline 或 Lua 均可；并发递增和 TTL 设置建议用 Lua，避免进程崩溃后永久占用。

生命周期：

| 类型 | TTL |
|---|---|
| Key 鉴权缓存 | 5 分钟 |
| RPM/TPM 分钟窗口 | 2 分钟 |
| 并发计数 | 请求期间维护，兜底 TTL 10 分钟 |
| request_id 预算预占详情 | 24 小时 |
| 日预算运行态 | 周期结束 + 2 天 |
| 月预算运行态 | 周期结束 + 2 天 |
| 年预算运行态 | 周期结束 + 2 天 |
| 今日实时统计 | 当日结束 + 2 天 |
| Provider 熔断状态 | 持续刷新，无固定 TTL；冷启动从数据库恢复 |

## 8. PostgreSQL 与迁移

保留：**PostgreSQL 16 + golang-migrate + sqlc**

Phase 2 新增迁移建议：

- `000002_phase2_gateway_runtime.up.sql`
- `000002_phase2_gateway_runtime.down.sql`

建议新增表：

| 表 | 用途 |
|---|---|
| `key_allowed_models` | Key 模型白名单 |
| `budget_reservations` | request_id 预算预占幂等和 Redis 丢失后的补偿依据 |
| `gateway_request_logs` | 记录未进入 usage_events 的拒绝请求和错误摘要 |
| `provider_health_events` | 记录 Provider 熔断和恢复事件 |
| `usage_aggregation_marks` | 保障 daily_aggregates 增量聚合幂等 |

如果为了控制范围暂不新增全部表，最低必须新增 `budget_reservations` 或等价幂等机制。仅靠 Redis request key 无法覆盖 Redis 数据丢失后的预算修复。

sqlc 要求：

- 新增 `queries/providers.sql`
- 新增 `queries/models.sql`
- 新增 `queries/prices.sql`
- 新增 `queries/budgets.sql`
- 扩展 `queries/usage.sql`
- 必要时新增 `queries/gateway_logs.sql`
- 修改后运行 `sqlc generate`

## 9. Worker 调度

Phase 2 推荐：**进程内 ticker + PostgreSQL 水位线 + Redis 临时锁**

理由：

- 当前 Worker 是单进程 heartbeat 骨架。
- 首期单机部署不需要引入 cron 框架或消息队列。
- Redis 锁能避免后续多 Worker 副本重复执行。

任务：

| 任务 | 默认间隔 | 锁 key | 水位线 |
|---|---:|---|---|
| Aggregator | 60 秒 | `worker:lock:aggregator` | `worker_watermarks.aggregator` |
| Reconciliation | 60 秒 | `worker:lock:reconciliation` | 不完全依赖水位线，按 pending 时间窗口扫描 |
| Partition Manager | 1 小时 | `worker:lock:partition` | `worker_watermarks.partition` |

不选择 Asynq、Temporal、Kafka 的原因：

- Phase 2 请求量目标约 50 人，预留 100-300 人，不需要引入分布式任务平台。
- 预算对账依赖数据库最终账本，定时扫描足够。
- 引入队列会增加运维面和测试复杂度。

## 10. Gateway 指标

Phase 2 推荐：**先使用 expvar 或内部 JSON 指标端点，不引入 Prometheus 客户端作为阻断项**

最低指标：

- 请求数、成功数、失败数。
- Key 鉴权失败数。
- 限流拒绝数。
- 预算拒绝数。
- Provider 错误数。
- 熔断状态。
- usage estimated 数。
- Reconciliation 修复数。
- Aggregator 处理数。

如果项目已有 Prometheus 规划，指标命名和标签设计应保持可迁移：

- `llm_gateway_requests_total`
- `llm_gateway_tokens_total`
- `llm_gateway_budget_rejections_total`
- `llm_gateway_provider_circuit_state`
- `llm_gateway_worker_runs_total`

## 11. 前端

保留：**React 19 + Vite 8 + TypeScript 6 的当前基线**

Phase 2 前端要求：

- `npm run build --prefix web` 继续通过。
- Dashboard 可以展示今日请求数、Token、成本和 Provider 状态；如果 API 尚未返回数据，则展示零值。
- 不强制实现完整预算、模型、价格页面。

原因：

- Phase 2 的风险在请求路径和账本一致性，不在 UI 完整性。
- 前端完整管理属于 Phase 3。

## 12. 测试工具

保留：

- Go `testing`
- `testify`
- `testcontainers-go`
- `httptest`
- Redis testcontainer
- PostgreSQL testcontainer

新增测试辅助：

- DeepSeek mock server，覆盖非流式、流式、错误、超时、usage 缺失。
- Redis Lua 脚本单元测试或集成测试。
- 并发预算测试。

不引入：

- Playwright：Phase 2 不验收完整 UI。
- k6/Locust：Phase 2 用 Go benchmark 和集成并发测试即可。
