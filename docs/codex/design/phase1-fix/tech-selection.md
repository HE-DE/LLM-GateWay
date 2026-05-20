# Phase 1 Fix 技术选型修订

## 1. 修订原则

本文件只修订第一阶段修复需要落地的技术选型，不重新设计全局架构。修订目标是消除审核报告中的版本冲突、工具链缺口和测试不可执行问题。

## 2. 后端版本

### 2.1 Go 版本

推荐选型：**Go 1.25.x**

理由：

- 当前 `go.mod` 已声明 `go 1.25.0`。
- 本地验证环境使用 Go 1.26 可兼容运行。
- 最小修复是让 Docker builder 与 `go.mod` 对齐，而不是回退 `go.mod`。

落地要求：

- Dockerfile builder 镜像改为 `golang:1.25-alpine` 或明确可用的 `golang:1.25.x-alpine`。
- CI 和本地文档统一声明 Go 1.25+。
- 不使用 Go 1.26 专属语法，保持 1.25 可编译。

### 2.2 HTTP 框架

保留：**Gin 1.12.x**

理由：

- 当前代码已使用 Gin。
- 设计要求 Gin 1.10+，当前版本满足。
- 本阶段问题不是框架选型，而是路由覆盖不足。

## 3. 数据层

### 3.1 PostgreSQL

保留：**PostgreSQL 16**

调整点：

- `usage_events` 分区表上的主键/唯一约束必须符合 PostgreSQL 16 规则。
- 分区表唯一约束必须包含分区键 `created_at`；如果业务需要全局 request id 去重，第一阶段采用非全局唯一的 `(request_id, created_at)` 约束，后续 Gateway 阶段再设计幂等表或按业务键落到非分区表。

推荐 schema 调整：

- `usage_events` 主键改为 `(id, created_at)`，或移除父表主键，在分区内建局部索引。
- `request_id` 唯一约束改为 `(request_id, created_at)`，第一阶段只保证迁移可执行。
- `users.department_id` 增加 `REFERENCES departments(id)`，保持设计一致性。

### 3.2 sqlc + pgx

保留：**sqlc + pgx/v5**

落地要求：

- 每次修改迁移和查询后运行 `sqlc generate`。
- 生成代码应提交。
- 查询文件按领域拆分：`users.sql`、`roles.sql`、`keys.sql`、`audit.sql`。

### 3.3 数据库迁移工具

保留：**golang-migrate CLI**

补充要求：

- Makefile 中保留 `db-migrate`。
- 新增开发依赖说明，明确安装方式或提供 tools 容器命令。
- 集成测试不依赖宿主机 `migrate`，而是在测试中直接读取 `migrations/*.up.sql` 执行，避免 CI 工具缺失。

## 4. Redis

推荐选型：**redis:7.2-alpine**

理由：

- 原设计要求 Redis 7.2+。
- 当前 `redis:7-alpine` 不锁定 7.2+，可重复性较弱。

本阶段 Redis 用途：

- 登录失败计数限流。
- Gateway ready 检查。
- Worker 后续任务预留。

登录限流 Key：

```text
admin_login_fail:username:{username}
admin_login_fail:ip:{ip}
```

TTL：15 分钟。阈值：同一 username 或 IP 连续失败 5 次后 429。

## 5. 配置管理

保留：**Viper**

必须修复：

- 增加 `strings.NewReplacer(".", "_")`。
- 标准环境变量格式为 `LLM_GATEWAY_<SECTION>_<KEY>`，例如：
  - `LLM_GATEWAY_GATEWAY_PORT`
  - `LLM_GATEWAY_CONTROL_JWT_SECRET`
  - `LLM_GATEWAY_DATABASE_HOST`
  - `LLM_GATEWAY_REDIS_ADDR`

安全要求：

- `control.jwt_secret` 必须支持环境变量覆盖。
- 生产环境不得使用 `change-me-in-production`。

## 6. 日志

保留：**log/slog**

补充要求：

- `ReplaceAttr` 至少脱敏这些字段名：
  - `api_key`
  - `key`
  - `key_hash`
  - `authorization`
  - `password`
  - `password_hash`
  - `prompt`
  - `prompt_content`
  - `response`
- 登录失败日志不得记录明文密码。
- Key 创建响应可以返回一次明文 Key，但不得进入日志。

## 7. 前端技术选型

### 7.1 推荐路径

第一阶段修复推荐：**保留当前 React/Vite 主版本，更新设计记录为临时偏离，先保证构建和管理入口可用。**

理由：

- 当前依赖已是 React 19、Vite 8、TypeScript 6。
- 回退到 React 18/Vite 6 会产生额外锁文件和兼容性工作，不能直接解决审核中的后端阻断项。
- Phase 1 的核心验收是管理后台基础闭环，先保证 `npm ci && npm run build` 稳定。

约束：

- 若团队坚持原始技术选型，则单独创建前端降级任务，不与后端基础修复混在同一提交。
- 本阶段不强制完整 shadcn/ui 初始化，但必须避免继续使用纯占位 Dashboard 冒充管理后台完成。

### 7.2 最小前端目标

- Login 页面可登录。
- Dashboard 有用户管理和 Key 管理入口。
- 用户列表可查询后端 API。
- Key 列表可查询后端 API。
- 前端构建产物被 Dockerfile 复制进运行镜像，Control 可托管 `web/dist`。

## 8. 容器化

Dockerfile 修订要求：

- 使用 Go 1.25 builder。
- 增加 Node builder 阶段执行 `npm ci && npm run build`。
- 将 `web/dist` 复制到 runtime 镜像。
- Runtime 镜像保留三个二进制和静态资源。

Docker Compose 修订要求：

- 使用 `redis:7.2-alpine`。
- 删除 obsolete `version` 字段。
- 明确 `LLM_GATEWAY_DATABASE_HOST=postgres`、`LLM_GATEWAY_REDIS_ADDR=redis:6379` 等环境变量，减少对挂载 `config.yaml` 的依赖。
- Gateway、Control、Worker 都依赖 PostgreSQL；Control 还依赖 Redis，因为登录限流需要 Redis。

## 9. 测试工具

保留：

- Go `testing`
- `testify`
- `testcontainers-go`

补充：

- 集成测试使用 testcontainers 启动 PostgreSQL 和 Redis。
- 迁移执行逻辑在测试 helper 中实现，不依赖外部 CLI。
- 前端使用现有 `tsc -b && vite build` 作为第一阶段构建验收。
- 暂不引入 Playwright，除非后续要做完整 UI E2E。

