# Phase 0+1 实施计划

> 基于 [LLM-Gateway 全局设计方案](../../ALL/LLM-Gateway.md) 第 20 章
> 覆盖范围：Phase 0（项目基础与安全基线）+ Phase 1（DeepSeek Gateway MVP）

## 1. 总体计划

| 迭代 | 名称 | 预计工期 | 交付物 |
|---|---|---|---|
| Iteration 0 | 项目骨架与基础设施 | 3–5 天 | 可构建、可运行、可开发的完整骨架 |
| Iteration 1 | 配置域 + Admin 认证底座 | 3–4 天 | 用户/角色/登录/审计可用 |
| Iteration 2 | Gateway 核心链路 | 5–7 天 | 用户可通过虚拟 Key 调用 DeepSeek |
| Iteration 3 | 预算 + 限流 + 对账 | 4–5 天 | 预算强约束闭环 |
| Iteration 4 | 统计 + Worker + 管理面板 | 4–6 天 | 可查看用量、可管理配置 |

总计预计：**19–27 工作日**

## 2. Iteration 0：项目骨架与基础设施（3–5 天）

### 目标

`docker compose up` 后所有组件启动，三个 Go 二进制能编译，数据库能连接。

### 任务清单

| # | 任务 | 产出 | 验证方式 |
|---|---|---|---|
| 0.1 | `go mod init` + 目录骨架 | 三个 `cmd/*/main.go` 能编译 | `go build ./...` |
| 0.2 | Docker Compose 配置 | `docker-compose.yml`包含 postgres、redis、gateway、control、worker | `docker compose up` 全部启动 |
| 0.3 | PostgreSQL 初始 schema | `migrations/` 目录 + 首版迁移文件 | `make db-migrate` 成功 |
| 0.4 | sqlc 配置 + 生成 | `sqlc.yaml` + `queries/` 目录 | `sqlc generate` 无错误 |
| 0.5 | Viper 配置加载 | `config.yaml.example` + 环境变量覆盖 | Gateway 启动时打印加载的配置 |
| 0.6 | slog 初始化 | 结构化日志输出（JSON/text 可切换） | 启动日志有 timestamp/level/msg |
| 0.7 | Makefile | `make build`, `make test`, `make lint`, `make dev`, `make db-migrate` | 所有 target 可执行 |
| 0.8 | `.golangci.yml` + CI 基础 | lint 规则配置 | `golangci-lint run` 通过 |
| 0.9 | 健康检查端点 | `/health` 返回 200 | `curl localhost:10080/health` |
| 0.10 | 就绪检查端点 | `/ready` 检查 DB + Redis 连通性 | DB 断开时返回 503 |

### Iteration 0 完成标准

- [ ] `docker compose up` 一键启动全部服务
- [ ] 三个二进制各自编译成功
- [ ] PostgreSQL 初始 schema 迁移成功
- [ ] `/health` 和 `/ready` 端点可达

## 3. Iteration 1：配置域 + Admin 认证底座（3–4 天）

### 目标

管理后台可登录，用户/角色/Key 基础 CRUD 可用，操作有审计。

### 任务清单

| # | 任务 | 产出 | 验证方式 |
|---|---|---|---|
| 1.1 | 用户/部门/项目 CRUD API | `/api/admin/users` RESTful | `curl` 创建/查询/更新/删除 |
| 1.2 | 角色定义 + 用户-角色关联 | 预置 super_admin / admin / user 角色 | 数据库有初始角色 |
| 1.3 | 登录 + JWT 签发 | `/api/admin/login` 返回 token | 错误密码返回 401 |
| 1.4 | RBAC 中间件 | 按角色限制 API 访问 | 普通用户不能访问用户管理 |
| 1.5 | 审计日志基础设施 | 所有管理写操作写入 `audit_logs` | 创建用户后 audit_logs 有记录 |
| 1.6 | React 项目初始化 | Vite + TypeScript + shadcn/ui 配置 | `npm run dev` 正常 |
| 1.7 | 登录页（前端） | 可输入用户名密码登录，获取 token | 浏览器登录成功跳转 |
| 1.8 | 密码哈希 + 登录速率限制 | bcrypt 存储 + Redis 计数限制 | 连续错误 5 次后限流 |

### Iteration 1 完成标准

- [ ] 管理员可登录管理后台
- [ ] 可创建用户并分配角色
- [ ] 所有管理写操作进入 audit_logs
- [ ] 普通用户无法访问管理 API

## 4. Iteration 2：Gateway 核心链路（5–7 天）

### 目标

用户用虚拟 Key 通过 Gateway 调用 DeepSeek，usage 被记录。

### 任务清单

| # | 任务 | 产出 | 验证方式 |
|---|---|---|---|
| 2.1 | 虚拟 Key 生成 + 存储 | 创建 Key，仅展示一次明文，存储 SHA-256 哈希 | 管理后台可创建、禁用、吊销 Key |
| 2.2 | Key 校验中间件 | 从 Authorization header 提取 Key，查 Redis 缓存/DB | 错误 Key 返回 401 |
| 2.3 | DeepSeek Provider 客户端 | 非流式 `/v1/chat/completions` 转发 | `curl -H "Authorization: Bearer <key>" /v1/chat/completions` -> 获取响应 |
| 2.4 | usage 明细写入 | 请求完成后写入 `usage_events` | usage_events 表有记录 |
| 2.5 | 模型列表 API | `GET /v1/models` 返回可用模型 | 返回 models 配置中的模型 |
| 2.6 | 流式代理 + SSE 转发 | SSE 事件逐一转发给客户端 | `stream: true` 请求逐步收到 chunk |
| 2.7 | usage 缺失估算 + 客户端断开处理 | 中断时标记 estimated + 取消上游 | 模拟断开后 usage_events 有 estimated=true 记录 |
| 2.8 | Key 权限校验 | 模型白名单、流式权限、最大并发 | 无权限 Key 调用受限模型返回 403 |
| 2.9 | 基础限流（Key RPM/TPM） | Redis 计数器，超限返回 429 | 短时间大量请求触发限流 |
| 2.10 | usage 数据分区管理骨架 | `usage_events` 按日期分区，初始迁移创建当前月分区 | SQL 查询可命中分区 |

### Iteration 2 完成标准

- [ ] 用户可用虚拟 Key 调用 DeepSeek（非流式 + 流式）
- [ ] 每次调用生成 usage 明细记录
- [ ] 限流生效
- [ ] Key 禁用后立即不可用

## 5. Iteration 3：预算 + 限流增强 + 对账（4–5 天）

### 目标

预算强约束闭环：预占 → 修正 → 对账，支持日/月/年/总预算。

### 任务清单

| # | 任务 | 产出 | 验证方式 |
|---|---|---|---|
| 3.1 | 预算策略 CRUD | 创建/修改日、月、年、总额预算 | API 可管理预算策略 |
| 3.2 | 请求前预算预占 | Redis Lua 脚本原子扣减 | 并发请求不超预算 |
| 3.3 | 请求后预算修正 | 用实际 usage 修正预占值 | response 后 Redis 预算=预占前-实际消耗 |
| 3.4 | 超预算拒绝 | 预算耗尽返回 HTTP 402 + budget_exceeded | 上调预算后恢复可用 |
| 3.5 | Reconciliation Worker | 扫描超时未修正的请求，根据 usage_events 修复 | 模拟 Gateway crash 后对账恢复 |
| 3.6 | Provider 熔断基础 | 连续失败计数 + 熔断状态 | 故意配错上游地址后进入熔断 |
| 3.7 | 限流维度扩展 | Global/User/Model 级限流 | 全局超限影响所有 Key |
| 3.8 | Redis 状态过期策略 | 所有 Redis Key 都有 TTL | 过期 Key 自动清理 |

### Iteration 3 完成标准

- [ ] 预算预占+修正闭环正常，并发下不超支
- [ ] 超预算后新请求被拒绝
- [ ] Reconciliation Worker 能修复异常中断的预算状态
- [ ] Provider 熔断状态可观测

## 6. Iteration 4：统计 + 面板 + 告警（4–6 天）

### 目标

管理后台功能完整：仪表盘、用量查看、配置管理，Worker 正常运行。

### 任务清单

| # | 任务 | 产出 | 验证方式 |
|---|---|---|---|
| 4.1 | Aggregator Worker | 增量聚合 usage_events → daily_aggregates | 聚合数据与明细一致 |
| 4.2 | Partition Manager | 自动创建未来分区 | 跨月边界时自动创建下月分区 |
| 4.3 | 仪表盘页面（前端） | 今日/7天 Token 消耗、费用、Top 用户/Key | 页面数据与数据库吻合 |
| 4.4 | 用户管理页面 | 用户列表、创建、编辑 | 前端操作成功 |
| 4.5 | Key 管理页面 | Key 列表（脱敏）、创建、禁用、吊销 | 创建后显示一次完整 Key |
| 4.6 | 模型管理页面 | 模型列表、启用/禁用、关联价格 | 禁用模型后调用该模型被拒 |
| 4.7 | 价格配置页面 | 输入/输出/缓存单价设置、生效时间 | 价格变更后新请求使用新价格 |
| 4.8 | 预算配置页面 | 预算策略创建/编辑、绑定用户/Key/项目 | 预算超限告警可见 |
| 4.9 | 用量统计页面 | 按时间/用户/Key/模型维度查询聚合数据 | 数据与 usage_events 求和一致 |
| 4.10 | 系统设置页面 | 全局开关、配置版本号显示 | 变更记录写入 config_changes |
| 4.11 | Worker 心跳 | worker 定期更新心跳时间戳 | 心跳超时可检测 |
| 4.12 | 基础告警 | 预算 80%/90%/100%、熔断、Worker 心跳丢失 | 告警日志可见 |

### Iteration 4 完成标准

- [ ] 管理后台所有页面功能可用
- [ ] Aggregator 聚合数据准确
- [ ] Partition Manager 自动创建分区
- [ ] Worker 心跳正常
- [ ] 基础告警触发正常

## 7. 依赖关系

```
Iteration 0 (基础设施)
    ↓
Iteration 1 (Admin 底座) ──────────────────────┐
    ↓                                           │
Iteration 2 (Gateway 核心)                      │
    ↓                                           │
Iteration 3 (预算+限流) ──→ Iteration 4 (统计+面板)
                                    ↑
                            Iteration 1 ────────┘
```

- Iteration 1 和 Iteration 2 可部分并行（不同 package）
- Iteration 3 强依赖 Iteration 2（需要真实 usage 数据）
- Iteration 4 依赖 Iteration 1（管理后台 API）+ Iteration 2+3（真实数据）

## 8. 风险与缓解

| 风险 | 影响 | 缓解 |
|---|---|---|
| Go 和 Gin 使用经验不足 | 开发速度慢 | Iteration 0 留足时间学习；采用保守的 Go 惯用模式 |
| sqlc 学习曲线 | SQL 查询编写不熟 | 非核心查询先用 pgx 裸写，后续迁移到 sqlc |
| DeepSeek API 变动 | 对接失败 | Provider 接口隔离变更，只需改 deepseek client |
| 流式代理 bug 难调试 | 耗时多 | 先完成非流式，流式用 TDD 方式逐步验证 |
| Redis 原子操作复杂度 | 预算预占不准确 | Lua 脚本保证原子性，集成测试覆盖并发场景 |
