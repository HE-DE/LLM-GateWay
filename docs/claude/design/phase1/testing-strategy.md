# Phase 0+1 测试策略

> 基于 [LLM-Gateway 全局设计方案](../../ALL/LLM-Gateway.md) 第 21 章验收标准
> 覆盖范围：Phase 0+1 功能、性能、安全、数据一致性验收

## 1. 测试分层

```
┌──────────────────────────────────────────┐
│  E2E (docker compose up → 真实 HTTP 调用)  │  ← 5–10 条核心场景
├──────────────────────────────────────────┤
│  集成测试 (真实 DB + Redis，testcontainers)  │  ← API + 数据层全覆盖
├──────────────────────────────────────────┤
│  单元测试 (mock 外部依赖)                    │  ← domain + 核心逻辑
└──────────────────────────────────────────┘
```

### 各层目标

| 层 | 测试框架 | 耗时 | 覆盖率目标 | 频率 |
|---|---|---|---|---|
| 单元测试 | `testing` + `testify` | 秒级 | ≥80% (domain/logic) | 每次提交 |
| 集成测试 | `testcontainers-go` | 分钟级 | 所有 handler + repo | 每次 PR |
| E2E | `docker compose` + curl/Go test | 分钟级 | 核心场景 100% | 每次 release |

## 2. 单元测试

### 2.1 测试对象

| 被测包 | 测试重点 | 优先级 |
|---|---|---|
| `internal/gateway/middleware` | Key 鉴权逻辑、限流判断逻辑 | P0 |
| `internal/gateway/budget` | 预算预占/修正计算、并发安全 | P0 |
| `internal/gateway/proxy` | SSE 事件解析、usage 提取/估算 | P0 |
| `internal/domain` | Key 过期判断、模型权限匹配 | P1 |
| `internal/control/auth` | JWT 签发/校验、RBAC 权限判断 | P1 |
| `internal/worker/aggregator` | 聚合逻辑、水位线推进 | P1 |
| `internal/worker/reconciliation` | 对账逻辑、差异检测 | P1 |
| `internal/pkg/crypto` | Key 哈希、脱敏展示 | P0 |

### 2.2 测试结构

遵循 Go 约定：每个源文件对应一个 `_test.go` 文件，测试函数命名 `Test<Function>_<场景>`。

### 2.3 关键单元测试用例

**Key 鉴权**:
- 有效 Key → 提取 user_id, key_id, permissions
- 已禁用 Key → 返回 ErrKeyDisabled
- 已过期 Key → 返回 ErrKeyExpired
- 格式错误 Key → 返回 ErrKeyInvalid
- 不存在的 Key → 返回 ErrKeyNotFound

**预算预占 + 修正**:
- 预算充足 → 预占成功，修正后剩余 = 原剩余 - 实际消耗
- 预算不足 → 预占失败，拒绝请求
- 并发预占 → 预算不超支（并发 100 请求，总消耗 ≤ 预算）
- 修正小于预占 → 释放多余预占
- 修正大于预占 → 记录差异告警

**流式 usage 估算**:
- 上游返回完整 usage → 使用上游值，estimated = false
- 上游未返回 usage → 使用估算值，estimated = true
- 客户端中断 → usage 标记为部分，estimated = true
- 估算逻辑：输出 Token ≈ 输出字符数 / 平均字符 token 比

**Provider 熔断状态机**:
- Closed + 5 次连续失败 → Open
- Open + 30s → HalfOpen
- HalfOpen + 成功 → Closed
- HalfOpen + 失败 → Open

**Key 安全**:
- 相同明文 → 相同哈希
- 不同明文 → 不同哈希
- 脱敏展示：`sk-a1b2c3d4****wxyz`

## 3. 集成测试

### 3.1 测试基础设施

使用 `testcontainers-go` 在测试中自动启动 PostgreSQL 和 Redis 容器：

```go
func TestMain(m *testing.M) {
    // 启动 Postgres + Redis 容器
    // 运行迁移
    // 运行测试
    // 清理
}
```

### 3.2 测试对象

| 被测层 | 测试内容 |
|---|---|
| repo 层 | SQL 查询正确性、分区剪枝、幂等 |
| handler 层 | HTTP 请求完整链路、错误码、中间件链 |
| Worker | 幂等、水位线、异常恢复 |
| Provider | DeepSeek mock server 交互 |

### 3.3 关键集成测试用例

**Gateway 请求链路**:
```
POST /v1/chat/completions
  → Key 校验通过 → 限流通过 → 预算预占 OK
  → DeepSeek mock 返回 usage
  → 响应 200 + 正确的 response body
  → usage_events 有对应记录
  → Redis 预算状态被修正
```

**流式请求链路**:
```
POST /v1/chat/completions (stream: true)
  → SSE Content-Type 正确
  → 逐个 SSE chunk 到达客户端
  → 流结束后 usage_events 有记录
  → estimated 标记正确
```

**限流拒绝**:
```
连续请求超过 Key RPM
  → 第 N+1 次返回 429
  → 错误码 rate_limit_exceeded
  → TTL 到期后恢复可用
```

**预算拒绝**:
```
预算消耗完毕后
  → 新请求返回 402
  → 错误码 budget_exceeded
  → 上调预算后恢复可用
```

**Worker 幂等**:
```
同一批次 usage_events
  → Aggregator 运行两次
  → daily_aggregates 数据不重复
  → 水位线正确推进
```

**审计日志**:
```
执行管理操作（创建用户、禁用 Key）
  → audit_logs 有对应记录
  → 记录包含操作人、时间、操作类型、目标
```

## 4. E2E 测试

### 4.1 环境

`docker compose up` 完整环境（PostgreSQL + Redis + Gateway + Control + Worker）

### 4.2 E2E 场景

| # | 场景 | 验收标准 |
|---|---|---|
| 1 | 管理员创建用户 + 生成 Key → 用户调用 DeepSeek | 返回 LLM 响应，usage_events 有记录 |
| 2 | 流式调用正常完成 | 每个 SSE chunk 逐步返回，最终 usage 准确 |
| 3 | 超预算调用被拒绝 | 返回 HTTP 402 + budget_exceeded |
| 4 | Key 禁用后调用失败 | 禁用后立即返回 401 |
| 5 | 管理后台登录 + 查看用量 | 仪表盘数据与 usage_events 一致 |
| 6 | 模拟 Gateway crash 后对账修复 | Reconciliation Worker 修正预算偏差 |
| 7 | /health 和 /ready 可达 | 返回 200 |
| 8 | 错误 Key 调用被拒绝 | 返回 401 |

## 5. 性能验收测试

### 5.1 指标目标

| 指标 | 目标 | 测试方式 |
|---|---|---|
| Key 校验延迟 | < 1ms（缓存命中） | Benchmark 测试 |
| Gateway 非流式额外延迟 | < 50ms（含 Key 校验 + 限流 + 预算） | 集成测试计时 |
| 流式首 Token 额外延迟 | < 20ms | 集成测试计时 |
| 今日统计查询 | < 2s（1000 条聚合数据） | 集成测试计时 |

### 5.2 Benchmark 测试

- `BenchmarkKeyValidation` — Key 校验吞吐
- `BenchmarkRateLimitCheck` — 限流检查吞吐
- `BenchmarkBudgetPrecommit` — 预算预占原子操作

## 6. 安全验收测试

### 6.1 测试清单

| # | 测试项 | 验收标准 |
|---|---|---|
| 1 | DeepSeek 真实密钥不暴露 | 所有 API 响应、错误消息、日志中无真实 Key |
| 2 | 虚拟 Key 不明文存储 | 数据库 virtual_keys 表无明文 |
| 3 | 日志不泄露完整 Key | slog 输出中 Key 被脱敏 |
| 4 | Admin API RBAC | 普通用户 Token 不能访问管理 API |
| 5 | 管理写操作审计 | 每次写操作 audit_logs 有记录 |
| 6 | 强制 HTTPS | HTTP 访问返回重定向或拒绝（生产配置） |
| 7 | Prompt 审计默认关闭 | usage_events 中 prompt_content 为空 |
| 8 | 管理后台 CSRF | 无 Cookie 的请求无法执行写操作 |
| 9 | 配置缓存降级 | 数据库不可达超阈值后拒绝服务 |

## 7. 数据一致性验收测试

| # | 测试项 | 验收标准 |
|---|---|---|
| 1 | usage 不重复计费 | 相同 request_id 重复提交不产生多条 usage |
| 2 | 聚合幂等 | 相同批次重复聚合 daily_aggregates 不重复计算 |
| 3 | 预算闭环 | 预占值 + 修正值 = 实际消耗值（对账后） |
| 4 | 分区自动创建 | 跨月边界用法写入不因分区缺失而失败 |
| 5 | 历史价格不重算 | 旧请求的 usage 成本不因价格变更而变化 |

## 8. CI 集成

### 8.1 CI Pipeline

```
Pull Request / Push to main:
  1. golangci-lint
  2. go test -race ./... (单元测试)
  3. go test -tags=integration ./... (集成测试，含 testcontainers)
  4. go build ./cmd/...
  5. docker compose build
```

### 8.2 覆盖率检查

- CI 中运行 `go test -coverprofile=coverage.out ./...`
- 目标总体覆盖率 ≥ 70%
- domain/logic 层目标 ≥ 80%
- 覆盖率不达标标为警告（Phase 0+1 不阻塞合并，Phase 2 升级为阻塞）

## 9. 测试文件组织

```
internal/
├── domain/
│   ├── key.go
│   └── key_test.go             # 领域模型单元测试
├── gateway/
│   ├── handler.go
│   ├── handler_test.go         # 单元测试（mock）
│   └── handler_integration_test.go  # 集成测试（testcontainers）
├── repo/
│   ├── user_repo.go
│   └── user_repo_test.go       # 集成测试（需要 DB）
├── control/
│   └── ...
└── worker/
    └── ...
test/                            # E2E 测试脚本
├── e2e/
│   ├── main_test.go            # E2E 测试主入口
│   └── docker-compose.yml      # E2E 专用 Compose（可选覆盖）
```
