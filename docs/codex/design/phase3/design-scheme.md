# Phase 3 设计方案

## 1. 背景

Phase 1 Fix 已建立用户、角色、虚拟 Key、审计、迁移、React 管理后台和基础 Worker。Phase 2 已完成 DeepSeek Gateway 主链路，包括虚拟 Key 鉴权、Provider 客户端、限流、预算预占和修正、usage 记账、实时统计、Worker 聚合、Reconciliation、分区管理和 Provider 熔断。

当前代码状态：

- `cmd/gateway` 已提供 OpenAI-compatible `/v1/chat/completions` 和 `/v1/models`。
- `cmd/control` 已提供基础用户、Key、Provider、模型、价格、预算、今日 usage 和审计 API。
- `cmd/worker` 已运行 Aggregator、Reconciliation 和 Partition Manager。
- PostgreSQL 已有 `usage_events`、`daily_aggregates`、`export_tasks`、`config_changes`、`audit_logs` 等表。
- Web Console 仅有 Dashboard、Users、Keys 三个基础页面。
- `export_tasks` 和 `config_changes` 目前还没有完整 Control API、Worker 处理和前端页面。

Phase 3 的核心不是继续扩展 Gateway 调用链路，而是让管理员能通过后台配置、查询、导出和审计 Phase 2 产生的数据。

## 2. 设计目标

### 2.1 功能目标

- 用户管理支持列表、创建、编辑、禁用、软删除和角色维护。
- Key 管理支持列表、创建、禁用、吊销、轮换、权限限额编辑和模型白名单。
- Provider、模型、价格和预算管理支持后台页面和 Control API 一致能力。
- 用量统计支持今日、最近 7 天、最近 15 天、本月、本年和自定义时间范围。
- 用量统计支持按用户、Key、Provider、模型维度查询和聚合。
- 报表导出支持创建任务、查看任务、取消任务、下载文件和失败原因查看。
- Export Worker 支持任务领取、心跳、超时恢复、CSV 文件生成和任务状态更新。
- Admin API 使用独立 Redis 限流，覆盖登录、管理写操作、审计查询和导出创建。
- 系统设置支持读写、乐观版本控制、变更原因和 `config_changes` 审计。
- Web Console 做到路由受保护、敏感信息脱敏展示、高风险操作二次确认和安全响应头。

### 2.2 稳定性目标

- Gateway 请求路径不依赖 Phase 3 页面功能；后台查询和导出不得阻塞 Gateway usage 写入。
- 导出任务由 Worker 异步处理，Control API 只创建任务和读取状态。
- Export Worker 使用 PostgreSQL 行锁或状态条件更新领取任务，避免多 Worker 重复导出。
- 运行中任务必须定期刷新 `heartbeat_at`，超时任务可被恢复为 failed 或 pending。
- 导出数据来自 PostgreSQL 最终账本和聚合表，口径与页面统计一致。
- Admin API 限流状态使用 Redis TTL，Redis 不可用时后台写操作和导出创建返回 503。

### 2.3 安全目标

- 后台所有 `/api/admin/*` 接口继续强制 JWT 认证和 RBAC。
- 导出文件不得包含完整虚拟 Key、真实 DeepSeek Key、完整 Prompt 或响应正文。
- Provider API Key 只允许写入，不允许明文读出；页面只展示存在状态和脱敏摘要。
- 导出下载使用短期令牌或受保护接口，不使用裸文件路径。
- 管理后台写操作、导出创建、下载和系统设置变更都写入审计日志。
- 前端不使用 `dangerouslySetInnerHTML` 展示后台数据。

### 2.4 非目标

以下内容不纳入 Phase 3：

- 备份调度、备份失败告警和恢复演练。
- 审计日志、配置变更、导出文件的长期清理策略自动化。
- 监控面板完善、告警规则完善和容量评估。
- 生产 HTTPS、WAF、Zero Trust 接入。
- Prompt 内容审计和导出。
- 内网 SGLang Provider、本地模型管理和混合路由。

## 3. 方案选择

### 3.1 方案 A：一次性完成全量后台、告警和运维治理

优点：

- 更接近最终生产管理平台。
- 告警、清理和备份能力同步具备。

缺点：

- 范围横跨 Phase 3 和 Phase 4，容易拖慢首期可验收闭环。
- 会把注意力从管理、查询、导出的核心验收转移到运维长期治理。
- 前端页面、Worker、清理策略和告警系统耦合过大。

### 3.2 方案 B：先完成管理、统计和导出闭环

优点：

- 直接覆盖 Phase 3 的“可管理、可查询、可导出”目标。
- 复用 Phase 2 的数据库、Redis、Worker 和 React/Vite 基线。
- 可以用现有 testcontainers 验证导出数据与统计口径一致。
- 不影响 Gateway 主链路稳定性。

缺点：

- 导出文件清理和长期保留策略仍需 Phase 4 继续完善。
- 前端安全先做基础防护，不替代生产级网关和安全代理。

### 3.3 方案 C：先补完整前端页面，延后导出 Worker

优点：

- 后台体验提升明显。
- 风险主要集中在前端。

缺点：

- 无法满足“平台可以导出报表”的首期验收。
- 页面查询缺少异步导出和大数据量保护。

### 3.4 推荐方案

推荐采用方案 B。

Phase 3 应以后台管理、统计查询和异步导出为闭环。前端页面需要覆盖主要运维入口，但不追求复杂可视化和完整告警；Worker 需要完成 Export Worker 的核心处理，但导出文件自动清理、备份和长期归档留给 Phase 4。

## 4. 总体架构

Phase 3 在现有四平面上扩展：

| 平面 | Phase 3 职责 |
|---|---|
| Gateway Plane | 不新增主链路能力，仅受系统设置和后台配置结果影响 |
| Control Plane | 用户、Key、Provider、模型、价格、预算、usage、导出、系统设置和审计 API |
| Data Plane | PostgreSQL 保存配置、usage、聚合、导出任务、配置变更和审计；Redis 保存 Admin API 限流 |
| Operations Plane | Worker 处理 Export 任务，健康检查包含 Worker 心跳可观测数据 |
| Web Console | 管理页面、统计页面、导出页面、安全交互和敏感信息脱敏 |

后台数据流：

```text
Admin Browser
  -> Control /api/admin/*
  -> JWT Auth + RBAC
  -> Admin Rate Limit
  -> Handler validation
  -> PostgreSQL query/update
  -> Audit log for writes
  -> JSON response
```

导出数据流：

```text
Admin Browser
  -> POST /api/admin/exports
  -> validate filters + permission
  -> insert export_tasks(pending)
  -> Worker claims task
  -> query usage/daily aggregates
  -> write CSV file under controlled directory
  -> update export_tasks(success/failed, heartbeat_at, record_count, file_size)
  -> Admin downloads through authenticated endpoint
```

系统设置数据流：

```text
Admin Browser
  -> GET /api/admin/settings
  -> PUT /api/admin/settings/:key with expected_version + reason
  -> optimistic update
  -> insert config_changes(old_value, new_value, reason)
  -> audit log
```

## 5. Control API 设计

### 5.1 用户与角色

保留现有用户 API，补齐：

- 分页参数 `limit`、`offset`。
- 角色读取和替换的页面支撑。
- 禁用用户时不删除 usage 历史。
- 删除用户继续使用软删除。

高风险操作：

- 禁用用户、删除用户、替换角色需要前端二次确认。
- 所有写操作写入 `audit_logs`。

### 5.2 Key 管理

Key 管理补齐：

- 更新 Key 名称、过期时间和状态。
- 更新 `key_permissions`：RPM、TPM、并发、最大输出 Token、是否允许流式。
- Key 轮换：生成新虚拟 Key，旧 Key 进入 `revoked` 或 `disabled`。
- 模型白名单：维护 `key_allowed_models`。

安全要求：

- 只有创建或轮换响应返回完整虚拟 Key，一次性展示。
- 列表和导出只展示 `masked_key` 和 `key_prefix`。
- 禁用、吊销、权限和模型白名单变更后清理 Gateway key auth cache。

### 5.3 Provider、模型、价格、预算

Provider：

- 支持列表、创建、编辑、启停。
- `api_key_encrypted` 写入后不返回明文。
- 熔断状态只允许系统或超级管理员重置。

模型：

- 支持列表、创建、编辑、启停。
- 平台模型名唯一，作为 Gateway 对外模型名。

价格：

- 支持列表和创建新价格版本。
- 历史价格不原地修改；通过 `effective_from`、`effective_until`、`version` 控制。
- usage 成本快照不因价格变更重算。

预算：

- 支持列表、创建、启停。
- Phase 3 只编辑策略元数据和开关，不直接修改 Redis 运行态。
- 已生效预算修改通过创建新策略或停用旧策略完成，避免正在进行的预占状态不一致。

### 5.4 用量统计

新增查询 API：

| 路径 | 说明 |
|---|---|
| `GET /api/admin/usage/summary` | 时间范围总览 |
| `GET /api/admin/usage/daily` | 按日聚合趋势 |
| `GET /api/admin/usage/breakdown` | 按 user/key/provider/model 维度聚合 |
| `GET /api/admin/usage/events` | usage 明细分页 |

查询参数：

- `preset=today|7d|15d|month|year|custom`
- `start_at`、`end_at`
- `user_id`
- `key_id`
- `provider_id`
- `model_id`
- `status`
- `usage_source`
- `group_by=user|key|provider|model`
- `limit`、`offset`

口径：

- 统计优先使用 `daily_aggregates`。
- 当查询包含今日或最近未聚合窗口时，可合并 Redis 今日统计或直接查询 `usage_events`。
- 导出和页面统计使用同一套查询服务，避免口径分裂。

### 5.5 导出 API

新增 API：

| 路径 | 方法 | 说明 |
|---|---|---|
| `/api/admin/exports` | POST | 创建导出任务 |
| `/api/admin/exports` | GET | 列出导出任务 |
| `/api/admin/exports/:id` | GET | 获取任务详情 |
| `/api/admin/exports/:id/cancel` | POST | 取消 pending/running 任务 |
| `/api/admin/exports/:id/download` | GET | 认证下载成功文件 |

导出类型：

- `usage_summary`
- `usage_events`
- `budget_report`

Phase 3 先支持 CSV。XLSX 可作为后续增强，不作为第三阶段阻塞。

导出限制：

- 单任务最大时间范围默认 366 天。
- 单文件最大行数默认 100000。
- 同一管理员创建导出任务限流。
- `running` 任务超时后由 Worker 标记 failed 或重新置为 pending，策略在 implementation plan 中固定。

### 5.6 系统设置

新增 `system_settings` 表或等价 schema：

- `config_key`
- `config_value`
- `version`
- `description`
- `updated_by`
- `updated_at`

设置 API：

- `GET /api/admin/settings`
- `PUT /api/admin/settings/:key`

更新规则：

- 请求必须携带 `expected_version`。
- 版本不匹配返回 409。
- 请求必须携带 `reason`。
- 每次成功更新写入 `config_changes` 和 `audit_logs`。

Phase 3 首批设置：

- `export.max_rows`
- `export.max_range_days`
- `export.task_timeout_seconds`
- `admin.rate_limit_per_minute`
- `web.session_timeout_minutes`

## 6. Export Worker 设计

### 6.1 任务状态

沿用 `export_tasks.status`：

- `pending`
- `running`
- `success`
- `failed`
- `cancelled`
- `expired`

Phase 3 不自动清理过期文件，但保留 `expired` 状态供 Phase 4 使用。

### 6.2 任务领取

Worker 每个 tick 执行：

1. 恢复超时任务。
2. 使用事务领取一条 `pending` 任务。
3. 状态更新为 `running`，刷新 `heartbeat_at`。
4. 按任务参数生成 CSV。
5. 成功后写入 `file_path`、`file_size_bytes`、`record_count` 和 `success`。
6. 失败后写入脱敏错误摘要和 `failed`。

领取语义使用 `FOR UPDATE SKIP LOCKED` 或状态条件更新，保证多 Worker 副本不会处理同一任务。

### 6.3 文件存储

Phase 3 使用本地目录，默认 `exports/`：

- Docker compose 可挂载命名 volume 或 repo 外路径。
- 文件名使用任务 ID，不使用用户输入。
- 下载必须通过 Control API 验证权限。
- CSV 使用 UTF-8，字段按固定顺序输出。

Phase 3 不引入对象存储；对象存储和导出文件生命周期清理由 Phase 4 处理。

## 7. Admin API 限流

Admin API 限流独立于 Gateway Key 限流。

Redis key：

| 类型 | Key | TTL |
|---|---|---|
| 登录失败 | `admin:ratelimit:login:{username_or_ip}:{yyyyMMddHHmm}` | 2 分钟 |
| 管理用户请求 | `admin:ratelimit:user:{user_id}:{yyyyMMddHHmm}` | 2 分钟 |
| 管理全局请求 | `admin:ratelimit:global:{yyyyMMddHHmm}` | 2 分钟 |
| 审计查询 | `admin:ratelimit:audit:{user_id}:{yyyyMMddHHmm}` | 2 分钟 |
| 导出创建 | `admin:ratelimit:export:{user_id}:{yyyyMMddHHmm}` | 2 分钟 |

超限返回 429，错误码 `admin_rate_limited`。

## 8. Web Console 设计

页面范围：

- Dashboard：今日与周期统计、Provider 状态、Worker 心跳摘要。
- Users：用户列表、创建、编辑、禁用、删除、角色管理。
- Keys：Key 列表、创建、禁用、吊销、轮换、权限和模型白名单。
- Providers：Provider 列表、创建、编辑、启停。
- Models：模型和价格配置。
- Budgets：预算策略列表、创建、启停。
- Usage：统计筛选、趋势和明细。
- Exports：任务列表、创建、取消、下载。
- Audit：审计日志查询。
- Settings：系统设置版本化编辑。

前端交互要求：

- 页面以后台工具为主，采用紧凑表格、筛选栏和表单抽屉或模态框。
- 高风险操作使用确认弹窗。
- 完整虚拟 Key 只在创建或轮换后一次性展示。
- Provider 密钥永不展示明文。
- 错误提示不展示后端堆栈或敏感字段。

## 9. 验收标准

Phase 3 完成后应满足：

- 管理员能通过 Web Console 完成用户、Key、Provider、模型、价格和预算日常管理。
- 管理员能按常用时间范围和维度查询 usage。
- 管理员能创建导出任务，Worker 能生成 CSV，后台可下载。
- 导出文件与页面统计口径一致，不包含完整 Key、真实 DeepSeek Key、Prompt 或响应正文。
- Export Worker 运行中任务有心跳，超时任务能被修复。
- Admin API 限流生效，登录、导出创建和审计查询有独立限制。
- 系统设置更新具备版本冲突检测、变更原因、配置变更记录和审计日志。
- `go test -race ./...`、`go test -tags=integration ./...`、`npm run build --prefix web` 和 compose smoke 全部通过。
