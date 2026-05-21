# Phase 3 测试策略

## 1. 测试目标

Phase 3 测试证明五件事：

1. 管理员能通过 Control API 管理用户、Key、Provider、模型、价格、预算和系统设置。
2. 用量统计查询和导出使用一致口径，不重复、不越权、不泄露敏感信息。
3. Export Worker 能领取任务、刷新心跳、生成 CSV、处理失败和修复超时任务。
4. Admin API 独立限流生效，不影响 Gateway Key 限流和请求路径。
5. Web Console 能构建通过，核心页面能调用 API，敏感信息只脱敏展示。

## 2. 测试分层

```text
E2E smoke
  docker compose build/up
  login admin
  create export task
  worker completes task
  download CSV through Control API

Integration
  testcontainers PostgreSQL + Redis
  migrations + sqlc + Control handlers + Worker
  seeded usage_events/daily_aggregates/export_tasks

Unit
  usage query service
  export CSV writer
  export task state machine
  admin rate limiter
  settings optimistic lock
  frontend helpers
```

## 3. 单元测试

### 3.1 Admin API 限流

目标：

- 同一管理员在分钟窗口内未超过限制时允许请求。
- 超过限制时返回 429 `admin_rate_limited`。
- 登录、审计查询、导出创建使用不同限流 key。
- 限流 key 具备 TTL。
- Redis 不可用时高风险管理 API 返回 503。

验收命令：

```bash
go test ./internal/control/middleware -run AdminRateLimit -count=1
```

### 3.2 用量查询服务

目标：

- `preset=today|7d|15d|month|year|custom` 转换为正确时间范围。
- summary 聚合 request、success、error、tokens、cost、estimated。
- daily 查询按日期排序，空日期返回 0 或由前端补齐。
- breakdown 只允许 `user|key|provider|model`。
- events 明细不返回 Prompt、响应正文或完整 Key。

验收命令：

```bash
go test ./internal/control/usagequery -count=1
```

### 3.3 导出 CSV writer

目标：

- CSV header 顺序固定。
- 每行字段与报表字段一致。
- Key 字段使用 masked key。
- Provider 密钥、完整虚拟 Key、Prompt、响应正文不写入文件。
- 大结果集逐行写入，不一次性持有全部行。

验收命令：

```bash
go test ./internal/worker/exporter -run CSV -count=1
```

### 3.4 Export 任务状态机

目标：

- pending 任务可被领取为 running。
- running 任务刷新 heartbeat。
- success 写入 file_path、file_size_bytes、record_count。
- failed 写入脱敏 error_message。
- cancelled 任务不被领取。
- running 超过超时时间被标记 failed，错误为 `export_timeout`。

验收命令：

```bash
go test ./internal/worker/exporter -run TaskState -count=1
```

### 3.5 系统设置版本控制

目标：

- 读取设置返回 config_key、config_value、version。
- expected_version 匹配时更新成功，version + 1。
- expected_version 不匹配时返回 409。
- reason 为空时返回 400。
- 成功更新写入 `config_changes` 和 `audit_logs`。

验收命令：

```bash
go test ./internal/control/handler -run Settings -count=1
```

### 3.6 Key 管理安全

目标：

- Key 列表只返回 masked key。
- 创建和轮换只在响应中返回一次完整虚拟 Key。
- 禁用、吊销、权限更新和模型白名单更新清理 key auth cache。
- 更新权限后 Gateway 下一次鉴权读取新配置。

验收命令：

```bash
go test ./internal/control/handler -run Key -count=1
```

## 4. 集成测试

### 4.1 迁移测试

目标：

- `000001`、Phase 2 迁移和 Phase 3 迁移在空 PostgreSQL 16 上执行成功。
- `system_settings` 和导出相关索引存在。
- down 迁移可执行。
- sqlc 查询与迁移一致。

验收命令：

```bash
go test -tags=integration ./internal/testutil -run Migration -count=1
```

### 4.2 Control API 管理闭环

场景：

1. 启动 testcontainers PostgreSQL + Redis。
2. 运行所有 migrations。
3. seed super_admin。
4. 登录获取 JWT。
5. 创建用户、Key、Provider、模型、价格、预算。
6. 更新 Key 权限和模型白名单。

验收：

- API 状态码符合预期。
- 写操作写入 audit。
- Key 列表不包含完整虚拟 Key。
- Provider 响应不包含 `api_key_encrypted`。

验收命令：

```bash
go test -tags=integration ./internal/control/handler -run Phase3Management -count=1
```

### 4.3 用量统计查询

场景：

- seed 多个用户、Key、Provider、模型。
- seed `usage_events` 和 `daily_aggregates`。
- 调用 summary、daily、breakdown、events API。

验收：

- 总请求数、成功数、失败数、Token 和成本正确。
- 按 user/key/model/provider 维度聚合正确。
- limit/offset 生效。
- 时间范围过滤正确。
- 响应不包含 Prompt 和完整 Key。

验收命令：

```bash
go test -tags=integration ./internal/control/handler -run UsageQueries -count=1
```

### 4.4 Export Worker 成功导出

场景：

1. seed usage 数据。
2. 创建 `export_tasks(pending)`，params 指向 usage summary 或 events。
3. 运行 Export Worker `RunOnce`。
4. 通过 Control API 下载文件。

验收：

- 任务状态变为 `success`。
- `heartbeat_at`、`file_size_bytes`、`record_count` 更新。
- CSV 文件存在且 header 正确。
- CSV 记录数与任务元数据一致。
- 文件不包含完整 Key、真实 Provider Key、Prompt、响应正文。
- 下载行为写入 audit。

验收命令：

```bash
go test -tags=integration ./internal/worker -run ExportSuccess -count=1
```

### 4.5 Export Worker 失败和超时

场景：

- 文件目录不可写或查询参数非法。
- running 任务 heartbeat 早于超时阈值。

验收：

- 失败任务状态为 `failed`。
- `error_message` 是短摘要，不包含 SQL 和绝对路径。
- 超时 running 任务被标记 failed 或按计划恢复 pending。
- cancelled 任务不会生成文件。

验收命令：

```bash
go test -tags=integration ./internal/worker -run ExportFailure -count=1
```

### 4.6 Admin API 限流集成

场景：

- 对登录、审计查询、导出创建分别快速发起超过阈值的请求。

验收：

- 对应接口返回 429。
- 错误码为 `admin_rate_limited`。
- Gateway `/v1/chat/completions` 的 Key 限流状态不受影响。

验收命令：

```bash
go test -tags=integration ./internal/control/handler -run AdminRateLimit -count=1
```

## 5. 前端测试

Phase 3 不强制引入浏览器 E2E runner，但必须覆盖：

- TypeScript 类型检查。
- Vite production build。
- API client 401 跳转和错误解析。
- 页面不引用不存在的 API 字段。
- 页面不展示 Provider 密钥、完整虚拟 Key、Prompt、响应正文。

验收命令：

```bash
npm ci --prefix web
npm run build --prefix web
```

如果后续引入 Vitest，则新增：

```bash
npm test --prefix web
```

## 6. E2E Smoke

### 6.1 Compose 验证

命令：

```bash
docker compose config --quiet
docker compose build
docker compose up -d
docker compose ps
curl -f http://localhost:10080/health
curl -f http://localhost:10080/ready
curl -f http://localhost:10086/health
curl -f http://localhost:10086/ready
docker compose down
```

预期：

- Gateway、Control、Worker 运行。
- Control ready 返回 database 和 redis OK。
- Worker 不阻塞 compose 启动。
- compose 不在 repo 根目录生成 `db/` 或 `redis-data/`。

### 6.2 导出 smoke

如果 implementation plan 中补充了 seed 或脚本，则执行：

```bash
go test -tags=integration ./internal/worker -run ExportSuccess -count=1
```

预期：

- Worker 生成可下载 CSV。
- 文件内容通过敏感信息扫描。

## 7. 敏感信息扫描

每次最终验证运行：

```bash
rg "deepseek|sk-" logs/ web/dist internal exports -g '!**/*_test.go'
```

预期：

- 不出现真实 DeepSeek Key。
- 不出现完整虚拟 Key。
- 不出现 Prompt 或响应正文。
- 测试 fixture 只允许出现在 `*_test.go` 或 testutil mock 中。

如果 `logs/` 或 `exports/` 目录不存在，记录目录缺失并扫描实际存在的路径。

## 8. 最终验证

Phase 3 完成前必须运行：

```bash
go test -race ./...
go test -tags=integration ./...
npm ci --prefix web
npm run build --prefix web
docker compose config --quiet
docker compose build
docker compose up -d
docker compose ps
curl -f http://localhost:10080/health
curl -f http://localhost:10080/ready
curl -f http://localhost:10086/health
curl -f http://localhost:10086/ready
docker compose down
```

全部通过后，才能声明 Phase 3 可交付。
