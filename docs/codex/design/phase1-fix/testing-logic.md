# Phase 1 Fix 测试逻辑

## 1. 测试目标

第一阶段修复的测试重点是证明项目基础和管理后台基础可运行、可迁移、可鉴权、可审计。测试不覆盖 DeepSeek 代理、预算、usage 聚合等后续阶段能力。

## 2. 测试分层

```text
E2E smoke
  docker compose build/up + curl health/ready + admin login smoke

Integration
  testcontainers PostgreSQL + Redis
  migrations + repo + handler + audit + RBAC

Unit
  config/auth/domain/service helpers
```

## 3. 单元测试

### 3.1 配置测试

目标：

- 默认值正确。
- YAML 文件覆盖正确。
- 环境变量覆盖正确。

必须覆盖：

```text
LLM_GATEWAY_GATEWAY_PORT=12345
LLM_GATEWAY_CONTROL_JWT_SECRET=secret-from-env
LLM_GATEWAY_DATABASE_HOST=db-from-env
LLM_GATEWAY_REDIS_ADDR=redis-from-env:6379
```

验收命令：

```bash
go test ./internal/pkg/config -count=1
```

### 3.2 JWT/RBAC 测试

目标：

- JWT 生成和校验正常。
- 过期 token 被拒绝。
- 普通用户访问管理接口返回 403。
- admin/super_admin 访问管理接口成功。

验收命令：

```bash
go test ./internal/control/auth -count=1
```

### 3.3 Key 安全测试

目标：

- `GenerateKey()` 生成 `sk-` 前缀 Key。
- `HashKey()` 对同一明文稳定，对不同明文不同。
- `PrefixKey()` 只保留可展示前后缀。
- 创建 Key 的响应包含一次明文，数据库参数只包含 hash/prefix。

验收命令：

```bash
go test ./internal/domain ./internal/control/service -count=1
```

如果暂不创建 service 包，Key handler 的单元测试必须覆盖同等行为。

### 3.4 登录限流测试

目标：

- 失败次数未达到阈值时返回 401。
- 第 5 次失败后写入 Redis 计数。
- 超过阈值后返回 429。
- 成功登录后清除失败计数。

验收命令：

```bash
go test ./internal/control/handler -run LoginRateLimit -count=1
```

## 4. 集成测试

### 4.1 测试基础设施

新增测试 helper：

```text
internal/testutil/
  containers.go    # 启动 PostgreSQL 16 + Redis 7.2
  migrations.go    # 读取 migrations/*.up.sql 并执行
  seed.go          # 创建测试用户/角色/Key
```

规则：

- 集成测试统一使用 `//go:build integration`。
- 不依赖宿主机 `migrate` CLI。
- 每个测试包创建独立数据库或在测试后清理数据。
- 测试失败时必须关闭容器。

### 4.2 迁移集成测试

目标：

- 空 PostgreSQL 16 数据库执行 `000001_initial_schema.up.sql` 成功。
- 核心表存在：`users`、`roles`、`user_roles`、`virtual_keys`、`key_permissions`、`audit_logs`、`usage_events`。
- `usage_events` 至少存在当月日分区。
- seed 角色存在。

验收命令：

```bash
go test -tags=integration ./internal/testutil ./internal/repo -run Migration -count=1
```

### 4.3 Repo 集成测试

目标：

- 创建用户、查询用户、更新用户、软删除用户。
- 创建角色、查询用户角色、分配/替换用户角色。
- 创建 Key、列表查询 Key、禁用/吊销 Key。
- 插入审计日志、按时间查询审计日志。

验收命令：

```bash
go test -tags=integration ./internal/repo -count=1
```

### 4.4 Handler 集成测试

目标：

- 管理员登录成功，返回 JWT。
- 错误密码返回 401。
- 连续错误后返回 429。
- 普通用户 token 调用 `POST /api/admin/users` 返回 403。
- admin token 创建用户成功。
- 创建用户后 `audit_logs` 有记录。
- 创建 Key 响应包含一次明文 Key，随后列表只返回 prefix/masked key。
- 禁用 Key 后状态变更并写审计。

验收命令：

```bash
go test -tags=integration ./internal/control/handler -count=1
```

## 5. E2E Smoke 测试

第一阶段只做 smoke，不做完整浏览器自动化。

### 5.1 Compose 启动

命令：

```bash
docker compose build
docker compose up -d
docker compose ps
```

验收：

- `postgres` healthy。
- `redis` healthy。
- `gateway` running。
- `control` running。
- `worker` running，且不会 5 秒后退出。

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
- 停止 DB 或 Redis 后，对应 `/ready` 返回 503。

### 5.3 Admin smoke

命令流程：

1. 使用 seed super admin 登录。
2. 调用创建用户接口。
3. 给用户分配 `user` 角色。
4. 用普通用户登录。
5. 普通用户调用管理接口，应返回 403。
6. super admin 创建 Key。
7. 查询审计日志，应看到用户创建、角色分配、Key 创建记录。

验收：

- HTTP 状态符合预期。
- Key 明文只出现在创建响应。
- 审计日志条数和操作类型符合预期。

## 6. 前端构建测试

命令：

```bash
npm ci --prefix web
npm run build --prefix web
```

验收：

- TypeScript 编译通过。
- Vite build 通过。
- `web/dist/index.html` 生成。
- Dockerfile 将 `web/dist` 复制到 runtime 镜像。

## 7. 安全验收测试

| 测试项 | 验收 |
|---|---|
| JWT 角色来源 | token roles 来自数据库 `user_roles`，非硬编码 |
| 普通用户越权 | 普通用户访问用户/Key 管理返回 403 |
| 密码存储 | `users.password_hash` 为 bcrypt hash |
| 登录限流 | 连续失败超过阈值返回 429 |
| Key 存储 | `virtual_keys` 不含明文 Key |
| Key 日志 | 测试日志不输出完整 Key |
| 审计 | 管理写操作写入 `audit_logs` |
| 配置密钥 | `JWT_SECRET` 可由环境变量覆盖 |

## 8. CI 验收命令

第一阶段 CI 至少执行：

```bash
go test -race ./...
go test -tags=integration ./...
npm ci --prefix web
npm run build --prefix web
docker compose config --quiet
docker compose build
```

如果 CI 环境无法运行 Docker-in-Docker，`go test -tags=integration ./...` 和 `docker compose build` 可放到 nightly 或 release pipeline，但本地 release 前必须执行。

