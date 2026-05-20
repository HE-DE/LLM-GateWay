# Phase 0+1 设计细节方案

> 基于 [LLM-Gateway 全局设计方案](../../ALL/LLM-Gateway.md) 第 4-20 章
> 覆盖范围：Phase 0（项目基础与安全基线）+ Phase 1（DeepSeek Gateway MVP）

## 1. 系统架构

### 1.1 四平面架构（首期单机部署）

全局设计定义四个平面，首期均部署在同一主机：

| 平面 | 组件 | 进程 |
|---|---|---|
| Gateway Plane | 公网 LLM 请求入口（鉴权、限流、预算、代理、usage 采集） | `cmd/gateway` 端口 10080 |
| Control Plane | 管理 API + 前端静态资源 | `cmd/control` 端口 10086 |
| Data Plane | PostgreSQL 16 + Redis 7 | Docker 容器 |
| Operations Plane | 健康检查、监控、日志、备份 | 所有进程 + Compose 编排 |

### 1.2 部署拓扑

```
用户/Agent ──> HTTPS ──> [Nginx/Caddy :443] ──> [gateway :10080]
                                                    │
管理后台 ──> HTTPS ──> [Nginx/Caddy :443] ──> [control :10086]
                                                    │
                              ┌─────────────────────┤
                              │                     │
                         [PostgreSQL :5432]   [Redis :6379]
                              │
                         [worker (定时任务)]
```

### 1.3 请求流

```
POST /v1/chat/completions
  → Gateway 接收
  → 提取 Authorization: Bearer <virtual-key>
  → Key 校验（缓存优先，数据库兜底）
  → 权限检查（模型白名单、流式权限）
  → 限流检查（Redis 计数器）
  → 预算预占（Redis 原子操作）
  → 转发到 DeepSeek
  → 捕获 usage（非流式：从响应体；流式：从 SSE 事件或估算）
  → 预算修正
  → usage 明细写入 PostgreSQL
  → 更新实时统计缓存
  → 返回响应
```

## 2. 项目结构

```
llm-gateway/
├── cmd/
│   ├── gateway/main.go          # Gateway 入口
│   ├── control/main.go          # Control Plane 入口
│   └── worker/main.go           # Worker 入口（Cron/Ticker）
├── internal/
│   ├── gateway/
│   │   ├── handler.go           # /v1/chat/completions, /v1/models 等
│   │   ├── middleware/
│   │   │   ├── auth.go         # Key 鉴权中间件
│   │   │   ├── ratelimit.go    # 限流中间件
│   │   │   └── audit.go        # 调用审计中间件
│   │   ├── proxy/
│   │   │   ├── deepseek.go     # DeepSeek 转发
│   │   │   └── sse.go          # SSE 流式处理
│   │   └── budget/
│   │       ├── precheck.go     # 请求前预算预占
│   │       └── reconcile.go    # 请求后预算修正
│   ├── control/
│   │   ├── handler/
│   │   │   ├── auth.go         # 登录/登出/刷新
│   │   │   ├── user.go         # 用户 CRUD
│   │   │   ├── key.go          # Key CRUD + 轮换
│   │   │   ├── model.go        # 模型管理
│   │   │   ├── price.go        # 价格配置
│   │   │   ├── budget.go       # 预算策略
│   │   │   ├── usage.go        # 用量查询
│   │   │   └── system.go       # 系统设置
│   │   ├── auth/
│   │   │   ├── jwt.go          # JWT 签发与校验
│   │   │   └── rbac.go         # 角色权限判断
│   │   └── service/
│   │       ├── user_svc.go
│   │       ├── key_svc.go
│   │       └── ...
│   ├── worker/
│   │   ├── aggregator.go       # usage 明细 → 日聚合
│   │   ├── reconciliation.go   # 预算对账
│   │   ├── partition.go        # 自动分区
│   │   └── export.go           # 报表导出（Phase 3 重点建设）
│   ├── domain/                  # 领域模型（所有组件共享）
│   │   ├── user.go
│   │   ├── key.go
│   │   ├── model.go
│   │   ├── provider.go
│   │   ├── usage.go
│   │   └── budget.go
│   ├── repo/                    # 数据访问层
│   │   ├── user_repo.go
│   │   ├── key_repo.go
│   │   ├── model_repo.go
│   │   ├── usage_repo.go
│   │   ├── budget_repo.go
│   │   └── audit_repo.go
│   ├── provider/                # Provider 抽象
│   │   ├── interface.go        # LLMProvider 接口
│   │   └── deepseek/
│   │       └── client.go       # DeepSeek HTTP 客户端
│   └── pkg/                     # 跨域工具
│       ├── config/              # 配置结构 + Viper 加载
│       ├── apperror/            # 统一错误码
│       ├── server/              # HTTP Server 启动器封装
│       └── crypto/              # Key 哈希/脱敏
├── migrations/                  # SQL 迁移（golang-migrate）
│   ├── 000001_users.up.sql
│   ├── 000001_users.down.sql
│   └── ...
├── queries/                     # sqlc 查询文件
│   ├── users.sql
│   ├── keys.sql
│   ├── usage.sql
│   └── ...
├── web/                         # React 管理后台
│   ├── src/
│   │   ├── pages/
│   │   │   ├── Login.tsx
│   │   │   ├── Dashboard.tsx
│   │   │   ├── users/
│   │   │   ├── keys/
│   │   │   ├── models/
│   │   │   ├── budget/
│   │   │   └── usage/
│   │   ├── components/
│   │   ├── api/                 # 后端 API 封装
│   │   └── store/               # 状态管理
│   └── package.json
├── docker-compose.yml
├── Dockerfile
├── config.yaml.example          # 配置文件模板
├── go.mod
├── go.sum
└── Makefile
```

## 3. 核心组件设计

### 3.1 Public Gateway

**入口**：`cmd/gateway`

**职责**：
1. 接收公网 LLM 调用（OpenAI-compatible API）
2. 验证虚拟 API Key
3. 识别用户、Key、模型和权限范围
4. 执行限流和预算控制
5. 转发到 DeepSeek
6. 捕获 usage 信息
7. 处理流式请求的 connection lifecycle
8. 写入 usage 明细
9. 更新实时统计缓存

**对外 API**：

| 路径 | 方法 | 说明 |
|---|---|---|
| `/v1/chat/completions` | POST | 对话补全（非流式 + 流式） |
| `/v1/models` | GET | 列出可用模型 |
| `/health` | GET | 存活检查 |
| `/ready` | GET | 就绪检查 |

**中间件链**：`Recovery → RequestID → KeyAuth → RateLimit → BudgetPrecheck → Proxy → UsageCapture`

**无状态设计**：Gateway 不持有连接级以上的状态。所有限流和预算状态在 Redis 中，持久状态在 PostgreSQL 中。

### 3.2 Control Plane

**入口**：`cmd/control`

**职责**：用户/Key/模型/价格/预算 CRUD，管理后台 API，前端静态资源托管

**对外 API**（前缀 `/api/admin`）：

| 路径 | 方法 | 说明 |
|---|---|---|
| `/api/admin/login` | POST | 登录获取 JWT |
| `/api/admin/users` | CRUD | 用户管理 |
| `/api/admin/departments` | CRUD | 部门管理 |
| `/api/admin/projects` | CRUD | 项目管理 |
| `/api/admin/keys` | CRUD | 虚拟 Key 管理 |
| `/api/admin/models` | CRUD | 模型管理 |
| `/api/admin/prices` | CRUD | 价格配置 |
| `/api/admin/budgets` | CRUD | 预算策略 |
| `/api/admin/usage` | GET | 用量查询（聚合） |
| `/api/admin/audit` | GET | 审计日志查询 |
| `/api/admin/system` | GET/PUT | 系统设置 |

**前端托管**：`web/dist/` 构建产物由 Control Plane 以静态文件方式提供服务。

### 3.3 Workers

**入口**：`cmd/worker`

启动后根据配置运行定时任务：

| 任务 | 默认间隔 | 职责 |
|---|---|---|
| Aggregator | 每 5 分钟 | 将 usage 明细增量聚合到日聚合表 |
| Reconciliation | 每 10 分钟 | 扫描未完成预算修正的记录并修复 |
| Partition Manager | 每天凌晨 2:00 | 检查并创建未来 7 天的 usage 分区 |
| Export | 按队列消费 | 报表生成任务（Phase 3 完善，Phase 1 仅骨架） |

Worker 使用 PostgreSQL 中的 `worker_watermarks` 表保证幂等。

### 3.4 Provider 抽象

虽然首期只有 DeepSeek，但内部保留 Provider 接口：

```go
type LLMProvider interface {
    ChatCompletion(ctx context.Context, req *ChatRequest) (*ChatResponse, error)
    ChatCompletionStream(ctx context.Context, req *ChatRequest) (<-chan *SSEEvent, error)
    ListModels(ctx context.Context) ([]*Model, error)
}
```

后续新增 SGLang Provider 只需实现此接口。

## 4. 数据库设计

### 4.1 核心表

| 表名 | 用途 | 关键约束 |
|---|---|---|
| `users` | 平台用户与服务账号 | email UNIQUE, 软删除 |
| `departments` | 部门 | name UNIQUE |
| `projects` | 项目 | department_id FK |
| `roles` | 角色定义 | name UNIQUE |
| `user_roles` | 用户-角色关联 | 多对多 |
| `virtual_keys` | 虚拟 Key | 只存哈希，明文仅创建时展示一次 |
| `key_permissions` | Key 权限 | 模型白名单、限流参数、预算绑定 |
| `providers` | 上游 Provider（首期仅 DeepSeek） | 类型、endpoint、状态 |
| `models` | 平台模型定义 | 关联 provider_id |
| `model_prices` | 价格配置 | 输入/输出/缓存命中/缓存未命中单价 |
| `budget_policies` | 预算策略 | 日/月/年/总额、Token/金额 |
| `usage_events` | usage 明细 | **按日期分区**，每请求一行 |
| `daily_aggregates` | 日聚合统计 | (date, user_id, key_id, model_id) UNIQUE |
| `audit_logs` | 审计日志 | 操作人、操作类型、目标、时间 |
| `export_tasks` | 导出任务 | 状态、文件路径、行数 |
| `config_changes` | 配置变更记录 | 旧值、新值、操作人、原因 |
| `worker_watermarks` | Worker 水位线 | task_name UNIQUE, last_processed_key |

### 4.2 usage_events 分区策略

- 按 `created_at` 字段 RANGE 分区，每天一个分区
- Partition Manager 自动提前创建未来 7 天分区
- 分区表名：`usage_events_YYYYMMDD`
- 索引包含 `(created_at, user_id)`, `(key_id, created_at)`, `(reconciliation_status, created_at)`

### 4.3 virtual_keys 安全存储

- 明文 Key 使用 `SHA-256` 哈希后存储 `key_hash` 字段
- 存储 `key_prefix`（前 8 位明文）用于管理后台展示和用户识别自己的 Key
- 管理后台展示：`sk-a1b2****c3d4`
- 每次 API 调用时，Gateway 对请求中的 Key 做 SHA-256，与数据库 `key_hash` 比对
- Key 校验使用 Redis 缓存 `key_hash → (user_id, status, permissions)` 映射，缓存有效期 5 分钟

## 5. 限流设计

### 5.1 限流维度

| 维度 | 计数器 Key | TTL |
|---|---|---|
| 全局 RPM | `ratelimit:global:rpm:{minute}` | 2 min |
| Key RPM | `ratelimit:key:{key_hash}:rpm:{minute}` | 2 min |
| Key TPM | `ratelimit:key:{key_hash}:tpm:{minute}` | 2 min |
| Key 并发 | `ratelimit:key:{key_hash}:concurrent` | 无 TTL（增减维护） |

### 5.2 实现方式

- RPM/TPM：Redis INCR + EXPIRE
- 并发：连接建立时 INCR，连接关闭时 DECR
- 超限返回 HTTP 429 + 明确错误码 `rate_limit_exceeded`

## 6. 预算控制设计

### 6.1 四阶段流程

| 阶段 | 操作 | 存储 |
|---|---|---|
| 请求前校验 | 检查预算剩余是否 > 0 | Redis |
| 预算预占 | 原子减少可用额度 | Redis Lua 脚本 |
| 实际修正 | 根据上游返回的 usage 修正预占 | Redis + PostgreSQL |
| 对账恢复 | Worker 扫描异常记录并修复 | PostgreSQL |

### 6.2 Redis 预算 Key 结构

```
budget:{budget_id}:{period}:{period_key}  → 剩余额度
budget:{budget_id}:{period}:{period_key}:precommit → 预占总和
```

### 6.3 硬停止策略

- 日/月/年预算耗尽 → 拒绝新请求，返回 HTTP 402 + `budget_exceeded`
- 每 5 分钟检查一次是否因对账释放了新额度

## 7. Provider 熔断

虽然首期只有一个 Provider，仍然实现熔断状态机：

**状态转换**：
- `Closed` → 连续失败 ≥ 5 次（30 秒窗口）→ `Open`
- `Open` → 等待 30 秒 → `HalfOpen`
- `HalfOpen` → 探测请求成功 → `Closed`
- `HalfOpen` → 探测请求失败 → `Open`

熔断期间拒绝新请求，返回 HTTP 503 + `provider_circuit_open`。

## 8. 流式代理设计

### 8.1 SSE 转发链路

```
Client ──SSE──> Gateway ──SSE──> DeepSeek
                    │
                    ├── 记录 first_token_latency
                    ├── 监控客户端断开（ctx.Done()）
                    ├── 客户端断开时取消上游请求
                    └── 流结束后收集最终 usage
```

### 8.2 usage 估算

当流式响应结束时上游未返回 usage：
- 根据 `usage.prompt_tokens` 中的实际输入 Token 数 + 输出 Token 估算（输出长度 × 平均 Token/字符比）
- 标记 `estimated = true`

## 9. 安全设计

| 安全措施 | 实现方式 |
|---|---|
| 虚拟 Key 不明文存储 | SHA-256 哈希 |
| 日志脱敏 | slog ReplaceAttr 过滤 Key / Prompt / Response |
| DeepSeek 密钥保护 | 仅服务端 Viper 配置 / 环境变量 |
| 管理后台 CSRF | SameSite Cookie + Token Header |
| 前端 XSS 防护 | React 默认转义 + CSP Header |
| 强制 HTTPS | Nginx/Caddy 配置 |
| 登录暴力破解防护 | Redis 计数器限制登录尝试速率 |
| Prompt 审计 | 默认关闭，数据库字段预留 |
