# Phase 2 设计方案

## 1. 背景

Phase 1 Fix 的目标是修复 Phase 0 + Phase 1 基础闭环，使项目具备可构建、可迁移、可登录、可管理用户和虚拟 Key、可审计的基线。Phase 2 在此基础上实现 `docs/ALL/LLM-Gateway.md` 中定义的“预算、对账与稳定性”目标。

当前代码已经存在：

- `cmd/gateway`、`cmd/control`、`cmd/worker` 三个进程入口。
- PostgreSQL 16、Redis 7.2、sqlc、testcontainers 基线。
- 用户、角色、虚拟 Key、审计、Provider、模型、价格、预算、usage、日聚合、Worker 水位线等初始 schema。
- `usage_events` 分区表和 `daily_aggregates` 聚合表。
- `budget_policies` 表和预算领域类型，但没有预算运行态。
- Gateway 目前只有 `/health` 和 `/ready`，尚未实现 LLM 调用链路。
- Worker 目前只有 heartbeat，尚未实现聚合、对账和分区管理。

Phase 2 不应继续停留在管理 API，而应打通用户使用虚拟 Key 调用 DeepSeek、平台记录 usage、执行预算硬约束、Worker 对账修复偏差的主链路。

## 2. 设计目标

### 2.1 功能目标

- 支持 `POST /v1/chat/completions`，兼容 OpenAI 风格请求与响应。
- 支持非流式请求转发到 DeepSeek，并从响应中捕获 usage。
- 支持流式 SSE 请求转发，正常结束时捕获最终 usage，缺失或中断时估算并标记。
- 支持 `GET /v1/models` 返回当前可用模型。
- Gateway 使用虚拟 Key 鉴权，识别用户、Key、权限、模型范围和限流配置。
- Key 禁用、吊销、过期后在短时间内对 Gateway 生效。
- 支持 Key 级 RPM、TPM 和并发限制。
- 支持预算策略的请求前校验、预算预占、请求后修正和超限拒绝。
- 每个进入 Gateway 的请求都形成可追踪记录；产生上游调用的请求写入 `usage_events`。
- 支持今日实时统计缓存，并由 Worker 增量聚合到 `daily_aggregates`。
- 支持 Reconciliation Worker 扫描未完成预算修正的 usage，修复预算预占和实际消耗偏差。
- 支持 DeepSeek Provider 熔断，熔断状态可拒绝新请求并进入指标和日志。

### 2.2 稳定性目标

- Gateway 保持无状态，运行态限制、预占、熔断和实时统计写入 Redis。
- PostgreSQL 是最终账本，Redis 是请求路径上的快速状态和缓存。
- Redis 状态必须设置 TTL 或具备恢复策略，避免永久脏状态。
- 请求链路中的预算预占和修正必须具备 request_id 级幂等。
- Worker 任务具备水位线、批次大小、心跳和可重复执行能力。
- 数据库或 Redis 不可用时，`/ready` 返回 503，实例不可接收新流量。

### 2.3 非目标

以下内容不纳入 Phase 2：

- 完整预算管理页面、价格管理页面和用量报表页面。
- CSV/XLSX 导出、Export Worker、导出文件生命周期。
- 部门、项目的完整管理后台体验。
- 价格审批、预算审批、双人复核。
- 生产级 HTTPS 反向代理、WAF、Zero Trust 接入。
- 备份调度、恢复演练、清理归档。
- 内网 SGLang、多 Provider 路由和 Provider 竞价。
- Prompt 内容审计。字段继续预留，默认不保存完整 Prompt。

## 3. 方案选择

### 3.1 方案 A：一次性完成 Gateway、预算、Worker、后台页面

优点：

- 用户能直接在后台配置并查看完整状态。
- 接近最终产品形态。

缺点：

- 范围过大，容易再次出现“文档完成但链路不可验收”。
- 前端、报表、导出会分散 Gateway 和预算强约束的注意力。
- 难以用一个阶段稳定验证请求链路一致性。

### 3.2 方案 B：先完成请求链路和强一致账本，再补最小管理 API

优点：

- 直接覆盖 Phase 2 的核心风险：预算并发超支、流式 usage 丢失、Redis 状态偏差、Provider 异常。
- 可以用 DeepSeek mock server 和 testcontainers 做可重复验证。
- 保持变更聚焦，符合当前代码基线。

缺点：

- 管理后台页面暂时仍不完整。
- 管理员配置预算和模型时可能需要通过 API 或 seed 数据完成。

### 3.3 方案 C：先做 Worker 聚合和统计，延后 Gateway 代理

优点：

- 改动相对局部。
- 可以复用已有 usage schema。

缺点：

- 没有真实请求链路，预算和对账缺少生产语义。
- 无法验收“用户通过虚拟 Key 调用 DeepSeek”和“超预算拒绝”。

### 3.4 推荐方案

推荐采用方案 B。

Phase 2 的成功标准不是页面完整，而是平台能在请求路径上可靠执行鉴权、限流、预算、转发、usage 写入和对账。管理后台只补充必要 API：Provider、模型、价格、预算的最小 CRUD 或 seed 能力，确保链路可配置、可测试、可审计。

## 4. 总体架构

Phase 2 仍保持四平面架构：

| 平面 | Phase 2 职责 |
|---|---|
| Gateway Plane | 虚拟 Key 鉴权、权限检查、限流、预算预占、DeepSeek 转发、usage 捕获、预算修正、实时统计缓存 |
| Control Plane | 最小 Provider、模型、价格、预算配置 API；继续提供用户、Key、审计管理 |
| Data Plane | PostgreSQL 保存最终账本；Redis 保存鉴权缓存、限流计数、预算运行态、熔断状态、实时统计 |
| Operations Plane | 健康检查、就绪检查、Worker 心跳、熔断日志、基础指标端点 |

请求链路：

```text
Client
  -> Gateway /v1/chat/completions
  -> RequestID
  -> KeyAuth
  -> ModelPermission
  -> RateLimit
  -> BudgetPrecheck + Reserve
  -> CircuitBreaker
  -> DeepSeek Provider
  -> UsageCapture
  -> BudgetFinalize
  -> UsageEvent insert
  -> RealtimeStats update
  -> Response
```

Worker 链路：

```text
usage_events
  -> Aggregator Worker
  -> daily_aggregates

usage_events(reconciliation_status = pending)
  -> Reconciliation Worker
  -> budget runtime state repaired
  -> usage_events.reconciliation_status = completed/skipped

calendar window
  -> Partition Manager
  -> future usage_events_YYYYMMDD partitions
```

## 5. Gateway 设计

### 5.1 对外 API

| 路径 | 方法 | 说明 |
|---|---|---|
| `/v1/chat/completions` | POST | OpenAI-compatible chat completions，支持 `stream=false/true` |
| `/v1/models` | GET | 返回当前 Key 可用的平台模型 |
| `/health` | GET | 存活检查 |
| `/ready` | GET | 数据库、Redis、配置和 Provider 基础可用性检查 |

### 5.2 Key 鉴权

Gateway 从 `Authorization: Bearer <virtual-key>` 中提取虚拟 Key。

处理规则：

- 格式错误返回 401 `invalid_api_key`。
- Key hash 不存在返回 401 `invalid_api_key`。
- Key 状态为 `disabled`、`revoked`、`expired` 返回 401，并区分错误码。
- Key 用户不存在或已停用返回 403 `user_disabled`。
- Key 权限和用户信息写入请求上下文。

缓存策略：

- Redis key：`keyauth:{sha256}`。
- TTL：默认 5 分钟。
- 缓存内容：key_id、user_id、status、expires_at、permissions、updated_at。
- 禁用、吊销、权限修改后，Control API 必须删除对应 `keyauth:{sha256}`。
- Redis 不可用时 Gateway 不应静默绕过限流和预算；实例 ready 失败，并在请求时返回 503。

### 5.3 模型权限

Phase 2 使用最小模型权限策略：

- 如果 Key 没有显式模型白名单，允许使用所有启用模型。
- 如果后续迁移新增 `key_allowed_models`，则按白名单过滤。
- 请求中的 `model` 必须匹配 `models.platform_name`。
- 模型禁用或 Provider 禁用时返回 403 `model_not_available`。

### 5.4 限流与并发

Phase 2 覆盖 Key 级限制：

| 维度 | Redis key | TTL |
|---|---|---|
| Key RPM | `ratelimit:key:{key_id}:rpm:{yyyyMMddHHmm}` | 2 分钟 |
| Key TPM | `ratelimit:key:{key_id}:tpm:{yyyyMMddHHmm}` | 2 分钟 |
| Key 并发 | `ratelimit:key:{key_id}:concurrent` | 请求期间维护，另设兜底 TTL |

规则：

- RPM 在请求进入时消耗 1。
- TPM 对非流式请求在请求后按实际 total_tokens 补记；在请求前可用估算 Token 做粗校验。
- 并发在进入 Provider 调用前递增，完成、失败、panic、客户端断开时递减。
- 超限返回 429，错误码区分 `request_rate_limited`、`token_rate_limited`、`concurrency_limited`。

## 6. DeepSeek Provider 设计

### 6.1 Provider 接口

新增 `internal/provider` 包，定义平台内部请求、响应、usage、错误和流式事件。

接口边界：

- `ChatCompletion(ctx, req)`：非流式调用。
- `ChatCompletionStream(ctx, req)`：返回可消费的 SSE 事件流。
- `ListModels(ctx)`：首期可从数据库模型表返回，Provider 可只提供健康探测。

### 6.2 DeepSeek 客户端

实现 `internal/provider/deepseek`：

- `base_url` 来自配置或 Provider 表。
- 真实 API Key 只存在服务端配置或加密字段，不返回前端，不进入日志。
- 请求路径为 DeepSeek OpenAI-compatible chat completions。
- 原样透传常用 OpenAI 字段，平台只读取 `model`、`stream`、`messages`、`max_tokens` 等必要字段。
- 请求体大小受 Gateway 限制，避免大请求拖垮代理。
- 上游错误映射为统一错误响应，并记录 `error_type`。

### 6.3 Usage 捕获

非流式：

- DeepSeek 响应成功且包含 `usage` 时，写入上游返回 usage。
- 响应成功但 usage 缺失时，按估算写入，`usage_source=estimated`、`is_estimated=true`。
- 上游失败时写入失败 usage 记录，Token 为 0，`request_status=error`。

流式：

- Gateway 设置或透传可返回最终 usage 的流式选项。
- 记录首个有效 chunk 到达时间作为 `first_token_latency_ms`。
- 正常结束时如捕获最终 usage，使用上游 usage。
- 客户端断开时取消上游 context，写入 `request_status=interrupted`。
- 最终 usage 缺失时估算输出 Token，标记 estimated。

### 6.4 成本计算

成本计算在写入 `usage_events` 前完成：

- 按 `models.platform_name` 查当前生效价格。
- 使用 `input_tokens`、`output_tokens`、`cache_hit_input_tokens`、`cache_miss_input_tokens` 计算上游成本和内部成本。
- 历史 usage 保存成本快照，不因后续价格变更重算。
- Phase 2 默认币种沿用 `model_prices.currency`；如缺失则使用 `CNY`。

## 7. 预算设计

### 7.1 预算对象

Phase 2 优先支持：

- Key 预算。
- 用户预算。
- 全局预算。

部门、项目、模型预算保留 schema 和服务接口位置，但如果当前代码没有部门、项目完整管理能力，本阶段不作为硬验收。

### 7.2 预算周期

支持：

- 日预算。
- 月预算。
- 年预算。
- 总预算。

预算可按金额或 Token 控制。若同一目标同时有金额和 Token 限制，任一超限都拒绝。

### 7.3 Redis 运行态

预算运行态保存累计已用、预占和 request_id 映射：

| Key | 说明 | TTL |
|---|---|---|
| `budget:{policy_id}:{period_key}:used_tokens` | 周期已用 Token | 到周期结束后延长 2 天 |
| `budget:{policy_id}:{period_key}:used_cost_micros` | 周期已用金额，使用 micros 整数 | 到周期结束后延长 2 天 |
| `budget:{policy_id}:{period_key}:reserved_tokens` | 周期预占 Token | 到周期结束后延长 2 天 |
| `budget:{policy_id}:{period_key}:reserved_cost_micros` | 周期预占金额 | 到周期结束后延长 2 天 |
| `budget:req:{request_id}` | 请求预占详情和完成状态 | 24 小时 |

金额使用 micros 整数，避免 Redis 浮点累计误差。数据库仍可使用 DECIMAL 保存最终账本。

### 7.4 预占策略

请求前估算预占：

- 优先使用请求的 `max_tokens` 作为输出上限。
- 输入 Token 在 Phase 2 初期可用保守估算，后续替换为 tokenizer。
- 预占金额按当前价格计算。
- 无法估算时使用 Key 的 `max_output_tokens` 和配置默认输入估算值。

预占必须是原子操作。对一个请求涉及多个预算策略时，必须全部成功才允许调用 Provider；任一失败时回滚已经成功的预占。

### 7.5 修正策略

请求完成后：

- 从 `budget:req:{request_id}` 读取预占详情。
- 按实际 Token 和金额修正 used/reserved。
- 标记 `budget:req:{request_id}` 为 completed。
- `usage_events.reconciliation_status` 写入 `completed`。

如果修正失败：

- `usage_events.reconciliation_status` 保持 `pending`。
- Reconciliation Worker 后续修复。

### 7.6 超限策略

Phase 2 默认硬停止：

- 预算不足返回 402，错误码 `budget_exceeded`。
- `alert_only` 策略只记录日志和指标，不拒绝请求。
- `reduce_rate` 本阶段只保留枚举，不实现动态降速；配置为该策略时按 `block` 处理并记录告警，避免误放量。

## 8. Usage 与统计设计

### 8.1 Usage 明细

每次上游调用写一条 `usage_events`。

字段要求：

- `request_id` 来自请求头 `X-Request-ID` 或平台生成。
- `request_status` 区分 success、error、interrupted、timeout、rejected。
- `usage_source` 区分 upstream、estimated、manual。
- `is_estimated` 与 usage_source 保持一致。
- `reconciliation_status` 表示预算修正状态，不代表聚合状态。
- 默认不写 `prompt_content`。

被 Key 鉴权、权限、限流、预算、熔断拒绝的请求可以记录轻量拒绝日志和指标。由于当前 `usage_events` 要求 key_id、provider_id、model_id 非空，Phase 2 不强行把所有拒绝写入 `usage_events`，避免引入大量 nullable schema 改动；需要审计拒绝请求时后续可新增 `gateway_request_logs`。

### 8.2 今日实时统计

Redis 保存今日实时统计：

| Key | 说明 |
|---|---|
| `stats:today:key:{key_id}` | Key 今日请求数、Token、成本 |
| `stats:today:user:{user_id}` | 用户今日请求数、Token、成本 |
| `stats:today:model:{model_id}` | 模型今日请求数、Token、成本 |
| `stats:today:global` | 全局今日请求数、Token、成本 |

实时统计用于 Phase 2 验收和后续管理后台看板。历史统计以 `daily_aggregates` 为准。

### 8.3 日聚合

Aggregator Worker 按水位线增量扫描 `usage_events`：

- 只处理 `request_status` 已终态的记录。
- 按 date、user_id、key_id、model_id、provider_id 聚合。
- 使用 upsert 增量更新 `daily_aggregates`。
- 水位线记录到 `worker_watermarks.task_name='aggregator'`。
- 重跑同一批次不能重复计费。推荐使用处理状态表或基于稳定 ID 范围的批次事务；如果暂不新增表，必须在计划中先补充可幂等机制。

## 9. Reconciliation Worker 设计

Reconciliation Worker 只修正预算运行态，不修改 usage Token 和成本。

扫描规则：

- 冷启动扫描最近 24 小时 `reconciliation_status='pending'` 的 usage。
- 常规运行扫描最近 2 小时。
- 每批限制数量，避免长事务。
- 对每条 usage 根据 request_id 检查 `budget:req:{request_id}`。
- 如果请求未完成预算修正，则执行修正并标记 usage completed。
- 如果找不到预占记录，但 usage 已存在，则按实际 usage 补记 used，并标记 completed，同时记录 `reconciliation_missing_reservation` 指标。
- 对账失败超过阈值写入日志和 Worker 心跳状态。

## 10. Provider 熔断设计

熔断状态存储在 Redis，并异步同步到 `providers.circuit_state`，数据库用于管理面展示和冷启动参考。

状态：

- `closed`：正常请求。
- `open`：拒绝新请求，只允许探测。
- `half_open`：允许少量探测请求。

默认阈值：

- 30 秒窗口内连续失败 5 次进入 open。
- open 至少保持 30 秒后进入 half_open。
- half_open 连续成功 2 次恢复 closed。
- half_open 任一失败回到 open。

只统计 Provider 维度错误，不把 Key 认证、限流、预算拒绝计入 Provider 失败。

## 11. Control Plane 最小补充

Phase 2 为了链路可配置，需要补充最小 API：

| API | 目标 |
|---|---|
| `GET/POST /api/admin/providers` | 查看和创建 DeepSeek Provider |
| `PUT /api/admin/providers/:id` | 启停 Provider，更新 base_url 和密钥引用 |
| `GET/POST /api/admin/models` | 查看和创建平台模型 |
| `PUT /api/admin/models/:id` | 启停模型，更新上游模型名和 Token 限制 |
| `GET/POST /api/admin/prices` | 查看和创建模型价格 |
| `GET/POST /api/admin/budgets` | 查看和创建预算策略 |
| `PUT /api/admin/budgets/:id` | 启停预算策略 |
| `GET /api/admin/usage/today` | 查询今日实时统计 |

这些 API 继续使用 JWT + RBAC，写操作进入 `audit_logs`。前端页面不是 Phase 2 必须项。

## 12. 数据迁移原则

Phase 2 应新增迁移，不再修改 `000001_initial_schema.up.sql`，除非当前仓库尚未部署且团队明确允许重写初始迁移。

建议新增：

- `budget_runtime_events` 或 `budget_reservations`，用于预算 request_id 级幂等和对账。若选择只用 Redis，需要文档明确 Redis 丢失后的补偿口径。
- `key_allowed_models`，支持 Key 模型白名单。
- `gateway_request_logs`，记录未进入 usage_events 的拒绝请求和错误摘要。
- `provider_health_events`，记录熔断状态变化。
- Worker 幂等辅助表，例如 `usage_aggregation_marks` 或聚合批次表。

新增表必须有 down 迁移、sqlc 查询和集成测试。

## 13. 安全要求

- DeepSeek 真实密钥不得出现在 API 响应、日志、审计 detail、前端状态或导出文件。
- 虚拟 Key 仍只保存 hash 和 prefix。
- Prompt 默认不落库、不进入日志。
- Authorization、API Key、password、prompt、response 字段继续由 slog 脱敏。
- Gateway 错误响应不得包含上游完整错误体中的敏感字段。
- 预算超限、Provider 熔断、限流拒绝不暴露内部 Redis key 或数据库 ID。

## 14. 验收标准

Phase 2 完成必须同时满足：

- `POST /v1/chat/completions` 非流式请求使用虚拟 Key 调用 mock DeepSeek 成功，响应返回给客户端。
- 非流式成功请求写入 `usage_events`，Token、成本、usage_source、reconciliation_status 正确。
- 流式请求能逐 chunk 返回，正常结束后写入 usage；usage 缺失或客户端断开时写入 estimated usage。
- 错误 Key、禁用 Key、过期 Key 返回 401；普通用户 JWT 不参与 Gateway Key 鉴权。
- Key RPM、TPM、并发任一超限返回 429。
- 预算不足返回 402，预算充足时可预占并在请求后修正。
- 并发请求下预算不会超过硬限制。
- Reconciliation Worker 能修复 pending usage 对应的预算状态。
- Provider 连续失败后进入熔断，新请求返回 503；半开探测成功后恢复。
- Aggregator Worker 能把 usage 增量聚合到 `daily_aggregates`，重复运行不重复累计。
- Redis 中限流、预算预占、实时统计 key 均具备 TTL 或明确生命周期。
- 所有新增管理写操作进入 `audit_logs`。
- `go test -race ./...`、`go test -tags=integration ./...`、`npm run build --prefix web`、`docker compose build` 通过。
