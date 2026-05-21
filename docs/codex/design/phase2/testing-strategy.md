# Phase 2 测试策略

## 1. 测试目标

Phase 2 测试证明四件事：

1. 用户能通过虚拟 Key 经 Gateway 调用 DeepSeek-compatible 上游。
2. usage、成本、预算、限流和熔断在成功、失败、流式、中断场景下口径正确。
3. Redis 短暂丢失或请求中断后，Reconciliation Worker 能修复预算偏差。
4. Aggregator Worker 能幂等聚合，不重复计费。

## 2. 测试分层

```text
E2E smoke
  docker compose build/up
  seed Provider/Model/Price/Budget/Key
  mock DeepSeek
  curl Gateway

Integration
  testcontainers PostgreSQL + Redis
  migrations + sqlc + Gateway handler + Worker
  httptest DeepSeek mock server

Unit
  provider parser
  usage estimator
  budget calculator
  Redis Lua scripts
  circuit breaker state machine
```

## 3. 单元测试

### 3.1 Key 鉴权

目标：

- 无 Authorization 返回 401。
- 非 Bearer 格式返回 401。
- 不存在 Key 返回 401。
- disabled/revoked/expired Key 返回 401。
- active Key 返回 key_id、user_id、permissions。
- Redis 缓存命中时不查数据库。
- Control 禁用 Key 后删除缓存，Gateway 下一次请求拒绝。

验收命令：

```bash
go test ./internal/gateway/middleware -run KeyAuth -count=1
```

### 3.2 限流

目标：

- RPM 未超过限制时允许请求。
- RPM 超限返回 429。
- 并发超过 `max_concurrent` 返回 429。
- 请求结束后并发计数递减。
- panic、Provider timeout、客户端取消时并发计数也递减。
- Redis key 具备 TTL。

验收命令：

```bash
go test ./internal/gateway/ratelimit -count=1
```

### 3.3 预算计算

目标：

- Token 预算充足时预占成功。
- 金额预算充足时预占成功。
- 任一预算不足时预占失败并回滚已预占项。
- 请求后按实际 usage 修正 used/reserved。
- 重复 finalize 同一 request_id 不重复扣减。
- 金额使用 micros 整数，无浮点累计误差。

验收命令：

```bash
go test ./internal/gateway/budget -count=1
```

### 3.4 Usage 估算

目标：

- 上游 usage 存在时不估算。
- usage 缺失时估算并标记 estimated。
- 流式中断时按已输出内容估算输出 Token。
- 估算函数对空 messages、空输出、长文本有稳定结果。

验收命令：

```bash
go test ./internal/gateway/usage -run Estimator -count=1
```

### 3.5 Provider 客户端

目标：

- 非流式成功响应解析 choices 和 usage。
- 非流式上游 429 映射为 provider_rate_limited。
- 非流式上游 5xx 映射为 provider_error。
- 超时映射为 provider_timeout。
- 请求头使用 DeepSeek 上游密钥，但日志不输出密钥。

验收命令：

```bash
go test ./internal/provider/deepseek -count=1
```

### 3.6 SSE 解析

目标：

- 正常 `data: {...}` chunk 被解析并转发。
- `[DONE]` 正常结束。
- 最终 usage chunk 被捕获。
- malformed chunk 不导致 panic，记录 provider_stream_parse_error。
- context cancel 后停止读取上游。

验收命令：

```bash
go test ./internal/provider/deepseek -run Stream -count=1
```

### 3.7 熔断状态机

目标：

- closed 状态连续失败达到阈值后进入 open。
- open 状态拒绝新请求。
- open 超过等待时间后进入 half_open。
- half_open 成功达到阈值后进入 closed。
- half_open 失败回到 open。
- 认证、限流、预算错误不计入 Provider 失败。

验收命令：

```bash
go test ./internal/gateway/circuitbreaker -count=1
```

### 3.8 成本计算

目标：

- 输入、输出、缓存命中、缓存未命中 Token 分别按价格计算。
- 价格版本和币种写入 usage 成本快照。
- 价格变更后历史 usage 成本不重算。

验收命令：

```bash
go test ./internal/gateway/billing -count=1
```

## 4. 集成测试

### 4.1 测试基础设施

新增或扩展：

```text
internal/testutil/
  containers.go         # PostgreSQL 16 + Redis 7.2
  migrations.go         # 执行 migrations/*.up.sql
  seed.go               # seed user/key/provider/model/price/budget
  deepseek_mock.go      # httptest DeepSeek-compatible mock
```

规则：

- 集成测试统一使用 `//go:build integration`。
- 不依赖外部 DeepSeek 网络。
- 不依赖宿主机 migrate CLI。
- 每个测试包独立初始化数据库或清理数据。
- 测试结束关闭容器和 mock server。

### 4.2 迁移测试

目标：

- `000001` + Phase 2 新迁移在空 PostgreSQL 16 上执行成功。
- 新增表、索引、外键和 check 约束存在。
- down 迁移在测试库可执行。
- sqlc 查询与迁移一致。

验收命令：

```bash
go test -tags=integration ./internal/testutil -run Migration -count=1
```

### 4.3 Gateway 非流式链路

场景：

1. seed super_admin、普通用户、active Key。
2. seed DeepSeek Provider、模型、价格、Key 预算。
3. mock DeepSeek 返回成功响应和 usage。
4. 调用 `POST /v1/chat/completions`。

验收：

- HTTP 200。
- 响应透传 choices。
- `usage_events` 有一条 success 记录。
- input/output/total tokens 与上游 usage 一致。
- upstream_cost/internal_cost 正确。
- Redis 今日统计更新。
- 预算 used 增加，reserved 归零。
- `reconciliation_status=completed`。

验收命令：

```bash
go test -tags=integration ./internal/gateway -run NonStreamingSuccess -count=1
```

### 4.4 Gateway 流式链路

场景：

- mock DeepSeek 返回多个 SSE chunk 和最终 usage。
- 客户端读取完整流。

验收：

- HTTP 200，Content-Type 为 `text/event-stream`。
- 客户端逐 chunk 收到内容。
- 记录 `first_token_latency_ms`。
- `usage_events` success，`is_streaming=true`。
- usage 来自 upstream，`is_estimated=false`。

验收命令：

```bash
go test -tags=integration ./internal/gateway -run StreamingSuccess -count=1
```

### 4.5 流式中断和 usage 缺失

场景：

- mock DeepSeek 不返回最终 usage。
- 客户端读取部分 chunk 后断开。

验收：

- Gateway 取消上游 context。
- `usage_events.request_status=interrupted`。
- `usage_source=estimated`、`is_estimated=true`。
- `stream_interrupted=true`。
- 预算最终被修正或保持 pending 并由 Reconciliation 修复。

验收命令：

```bash
go test -tags=integration ./internal/gateway -run StreamingInterrupted -count=1
```

### 4.6 限流集成测试

场景：

- Key `rpm_limit=2`，连续 3 次请求。
- Key `max_concurrent=1`，并发 2 次请求。

验收：

- 第 3 次 RPM 请求返回 429。
- 第 2 个并发请求返回 429。
- Redis 限流 key 有 TTL。
- 被限流拒绝的请求不扣预算。

验收命令：

```bash
go test -tags=integration ./internal/gateway -run RateLimit -count=1
```

### 4.7 预算集成测试

场景：

- Token 预算 100。
- 并发发起 10 个每次预估 20 Token 的请求。

验收：

- 最多 5 个请求进入 Provider。
- 其余返回 402。
- 最终 used_tokens 不超过 100。
- 重复执行 Reconciliation 不改变 used_tokens。

验收命令：

```bash
go test -tags=integration ./internal/gateway ./internal/worker -run Budget -count=1
```

### 4.8 Reconciliation 集成测试

场景：

- 构造 usage 记录 `reconciliation_status=pending`。
- 构造预算 request 预占未完成或 Redis 预占丢失。
- 启动 Reconciliation Worker 单轮执行。

验收：

- Worker 修复预算 used/reserved。
- usage 标记 completed 或 skipped。
- Worker 水位线或心跳更新。
- 重复执行不重复扣减。

验收命令：

```bash
go test -tags=integration ./internal/worker -run Reconciliation -count=1
```

### 4.9 Aggregator 集成测试

场景：

- 插入多条 usage，覆盖不同 key、model、status、estimated。
- 启动 Aggregator 单轮执行。
- 再执行一次同一轮。

验收：

- `daily_aggregates` 数值正确。
- 重复执行不重复累计。
- 水位线更新。
- 新插入 usage 后下一轮只处理新增记录。

验收命令：

```bash
go test -tags=integration ./internal/worker -run Aggregator -count=1
```

### 4.10 Provider 熔断集成测试

场景：

- mock DeepSeek 连续返回 500。
- 达到阈值后再次请求。
- 等待半开窗口后 mock 返回 200。

验收：

- 熔断前请求进入 Provider。
- 熔断后新请求返回 503，不进入 Provider。
- 半开成功后恢复 closed。
- `providers.circuit_state` 或 Provider health event 有状态变化。

验收命令：

```bash
go test -tags=integration ./internal/gateway -run CircuitBreaker -count=1
```

## 5. E2E Smoke

### 5.1 Compose 启动

命令：

```bash
docker compose build
docker compose up -d
docker compose ps
```

验收：

- postgres healthy。
- redis healthy。
- migrate completed。
- gateway running。
- control running。
- worker running。

### 5.2 健康检查

命令：

```bash
curl -f http://localhost:10080/health
curl -f http://localhost:10080/ready
curl -f http://localhost:10086/health
curl -f http://localhost:10086/ready
```

验收：

- 正常环境返回 200。
- 停止 Redis 或 PostgreSQL 后 `/ready` 返回 503。

### 5.3 Gateway Smoke

前置：

- 使用 seed admin 登录。
- 创建或 seed Provider、Model、Price、Budget、Key。
- 将 Gateway DeepSeek base_url 指向本地 mock DeepSeek 或测试上游。

命令流程：

1. 用 active Key 调用非流式 `/v1/chat/completions`，预期 200。
2. 用 active Key 调用流式 `/v1/chat/completions`，预期逐 chunk 返回。
3. 禁用 Key 后再次调用，预期 401。
4. 降低预算后调用，预期 402。
5. 触发 mock DeepSeek 500 达到阈值，预期后续请求 503。

验收：

- usage、预算和实时统计均可在数据库或 Redis 中确认。
- 日志不包含完整虚拟 Key、DeepSeek Key、prompt、response。

### 5.4 Worker Smoke

命令流程：

1. 插入或产生多条 usage。
2. 等待 Aggregator 执行。
3. 查询 `daily_aggregates`。
4. 人为构造 pending usage。
5. 等待 Reconciliation 执行。

验收：

- 聚合结果正确。
- pending usage 被修复。
- `worker_watermarks` 有心跳更新时间。

## 6. 性能与并发测试

### 6.1 Benchmark

最低 benchmark：

```bash
go test ./internal/gateway/... -bench=. -benchmem
```

覆盖：

- KeyAuth Redis 命中。
- RateLimit Redis pipeline/Lua。
- Budget reserve Lua。
- SSE parser。
- Cost calculator。

### 6.2 并发一致性

命令：

```bash
go test -tags=integration ./internal/gateway -run ConcurrentBudget -count=1 -race
```

验收：

- 并发预算不超支。
- 并发计数最终归零。
- 无 data race。

## 7. 安全验收

| 测试项 | 验收 |
|---|---|
| DeepSeek Key | API 响应、日志、审计 detail 不出现真实 Key |
| 虚拟 Key | 数据库只保存 hash/prefix，不保存明文 |
| Prompt | 默认不写入 `usage_events.prompt_content`，日志不打印 Prompt |
| 禁用 Key | 禁用后缓存失效，短时间内 Gateway 拒绝 |
| 预算绕过 | 预算拒绝不进入 Provider，不扣 usage |
| Provider 错误 | 上游错误体不原样暴露敏感字段 |
| Redis 不可用 | `/ready` 503，请求返回可控错误 |
| 重放 request_id | 不重复扣预算，不重复聚合 |

## 8. CI 验收命令

Phase 2 CI 至少执行：

```bash
go test -race ./...
go test -tags=integration ./...
npm ci --prefix web
npm run build --prefix web
docker compose config --quiet
docker compose build
```

如果 CI 无法运行 Docker-in-Docker，`go test -tags=integration ./...` 和 `docker compose build` 可放到 nightly 或 release pipeline；合并 Phase 2 前必须在本地或发布流水线执行完整命令。
