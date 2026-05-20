# Phase 1 Fix 补充方案

## 1. 背景

审核报告判定 Phase 0 和 Phase 1 均未通过。主要问题不是业务功能不足，而是基础闭环断裂：

- Docker builder 与 `go.mod` Go 版本不一致，镜像无法构建。
- PostgreSQL 分区表约束设计错误，初始迁移无法执行。
- 配置环境变量覆盖不生效。
- Worker 5 秒后退出。
- Admin 登录硬编码 `admin`，RBAC 未使用数据库角色。
- 管理 API 只实现用户创建/列表，缺少角色分配、Key 管理、审计闭环。
- 集成测试启用后无法编译。

本补充方案定义第一阶段修复的边界和验收标准。

## 2. 修复目标

第一阶段修复只覆盖项目基础和管理后台基础，目标是让 Phase 0 + Phase 1 达到可验收状态。

### 2.1 Phase 0 修复目标

- 三个后端二进制可编译：Gateway、Control、Worker。
- Docker 镜像可构建。
- Docker Compose 可启动 PostgreSQL 16、Redis 7.2+、Gateway、Control、Worker。
- 初始 schema 迁移可在 PostgreSQL 16 上执行成功。
- sqlc 生成代码与迁移 schema 一致。
- 配置支持默认值、配置文件、环境变量三层覆盖。
- Gateway 与 Control 都提供 `/health` 和 `/ready`。
- Worker 是长期运行进程，并提供可观测心跳日志或水位线更新骨架。

### 2.2 Phase 1 修复目标

- 管理员可以登录，JWT 中的角色来自数据库。
- 系统初始化时存在 `super_admin`、`admin`、`user` 三个角色。
- 普通用户无法访问用户管理、角色管理、Key 管理等管理接口。
- 用户管理 API 支持最小 CRUD：创建、列表、详情、更新、软删除。
- 用户可以被分配角色。
- Key 管理 API 支持最小闭环：创建、列表、禁用、吊销；明文 Key 只在创建响应中出现一次，数据库只存 hash 和 prefix。
- 管理写操作写入 `audit_logs`，至少覆盖用户创建/更新/删除、角色分配、Key 创建/禁用/吊销。
- 登录失败有 Redis 计数限流，连续失败达到阈值后返回 429。
- 前端至少提供登录页和用户/Key 基础管理入口；如无法在本阶段完整实现页面，后端 API 必须先达到可验收状态。

## 3. 非目标

以下内容不纳入第一阶段修复，避免范围膨胀：

- Gateway `/v1/chat/completions` DeepSeek 转发链路。
- 流式 SSE 代理。
- 预算预占、预算修正、对账闭环。
- usage 明细采集和日聚合。
- 模型/价格/预算完整管理页面。
- Provider 熔断状态机。
- 生产 HTTPS 反向代理配置。

这些能力属于后续 Iteration 2+，不应阻塞 Phase 0 + Phase 1 修复验收。

## 4. 修复原则

- 先修基础设施阻断，再补业务 API。
- 迁移文件优先保持单次初始化可执行；如果已有环境尚未投入使用，可以修正 `000001_initial_schema`，不引入兼容旧坏迁移的复杂补丁。
- 所有管理写操作必须有审计记录；审计失败不应吞掉主要错误，但也不应让数据库进入半完成状态。
- JWT roles 必须来自数据库，不能在登录时硬编码。
- Key 明文不得落库，不得写日志。
- 测试先覆盖阻断点，再扩展覆盖率。

## 5. 修复顺序

### Step 1：基础构建和迁移

修复 Go 版本、Dockerfile、Compose 配置、迁移约束、sqlc 生成。

验收：

```bash
go build ./cmd/...
sqlc generate
docker build -t llm-gateway:phase1-fix .
docker compose config --quiet
```

并用 PostgreSQL 16 临时库执行完整迁移。

### Step 2：配置和服务生命周期

修复 Viper 环境变量覆盖；让 Gateway/Control/Worker 使用统一 server/health/ready 逻辑；Worker 不再 5 秒退出。

验收：

```bash
LLM_GATEWAY_GATEWAY_PORT=12345 go test ./internal/pkg/config -run Env -count=1
go test ./internal/pkg/server ./cmd/...
```

### Step 3：数据库角色和认证闭环

增加角色 seed、用户角色查询、登录限流、JWT 角色来源、RBAC 测试。

验收：

```bash
go test ./internal/control/auth ./internal/control/handler ./internal/repo
go test -tags=integration ./internal/repo ./internal/control/handler
```

### Step 4：用户/角色/Key 最小管理 API

补齐用户 CRUD、角色分配、Key 创建/列表/禁用/吊销。

验收：

```bash
go test ./internal/control/handler ./internal/repo
go test -tags=integration ./internal/control/handler
```

### Step 5：审计和前端最小可用

管理写操作接入审计；前端构建纳入 Docker 或明确构建流程；登录页和最小管理入口可运行。

验收：

```bash
npm ci --prefix web
npm run build --prefix web
docker build -t llm-gateway:phase1-fix .
```

### Step 6：整体验收

运行完整检查：

```bash
go test -race ./...
go test -tags=integration ./...
docker compose build
docker compose up -d
docker compose ps
curl -f http://localhost:10080/health
curl -f http://localhost:10080/ready
curl -f http://localhost:10086/health
curl -f http://localhost:10086/ready
docker compose down
```

## 6. 验收标准

第一阶段修复完成必须同时满足：

- `go test -race ./...` 通过。
- `go test -tags=integration ./...` 通过。
- `npm run build --prefix web` 通过。
- `docker compose build` 通过。
- 初始迁移在空 PostgreSQL 16 数据库上通过。
- 普通用户 token 调用管理 API 返回 403。
- 管理员创建用户、分配角色、创建/禁用 Key 后，`audit_logs` 有对应记录。
- 数据库 `virtual_keys` 表无明文 Key。
- 连续登录失败达到阈值后返回 429。

