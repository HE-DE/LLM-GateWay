# LLM Gateway

LLM Gateway 是一个面向 DeepSeek 的大模型网关和管理后台，用于统一管理虚拟 API Key、模型访问权限、价格、预算、用量统计，以及 OpenAI / Anthropic 兼容请求转发。

它通常部署在客户端和上游大模型供应商之间。客户端只使用网关签发的虚拟 Key；网关在转发时使用已加密保存的上游 Provider Key。

## 主要组件

- `gateway`：运行时网关服务，默认端口 `10080`。
- `control`：管理 API 和 Web 控制台，默认端口 `10086`。
- `worker`：后台聚合、对账、分区和导出任务。
- `postgres`：保存配置、审计、用量流水和聚合数据。
- `redis`：缓存、限流、预算预占、熔断状态和实时统计。
- `mock-provider`：本地 DeepSeek 兼容 mock 上游，默认端口 `10090`，用于隔离转发测试和压测。

## 主要功能

- 虚拟 Key 管理：创建、轮换、禁用、吊销。
- Key 权限控制：RPM、TPM、最大并发、最大输出 tokens、是否允许流式响应。
- Provider 管理：供应商类型、Base URL、加密保存的上游 API Key、启停状态、熔断状态。
- 模型映射：客户端请求平台模型名，网关转发前替换为上游模型名。
- 价格管理：输入、输出、缓存命中、缓存未命中价格，以及币种和生效时间。
- 预算策略：按 Key、用户或模型限制 tokens 或金额。
- 请求转发：
  - OpenAI 兼容：`POST /v1/chat/completions`
  - Anthropic 兼容：`POST /anthropic/v1/messages`
  - Anthropic tokens 统计：`POST /anthropic/v1/messages/count_tokens`
  - `/v1/messages` 和 `/v1/messages/count_tokens` 兼容别名
- 用量统计：请求状态、tokens、成本、延迟、流式状态、估算用量兜底。
- 管理后台：今日概览、趋势图、分组统计、请求事件、导出、设置、审计。
- 本地隔离 Provider：用于不访问真实 DeepSeek 的链路测试和压测。

## 快速启动

环境要求：

- Docker 和 Docker Compose
- Go 1.25+，用于本地开发
- Node.js 22+，用于前端开发

启动完整本地环境：

```bash
docker compose up -d --build
```

访问地址：

- Gateway：`http://localhost:10080`
- Control UI：`http://localhost:10086`
- Mock Provider：`http://localhost:10090`

`docker-compose.yml` 中的本地默认管理员账号：

```text
username: admin
password: dev-admin-password
```

健康检查：

```bash
curl -sS http://localhost:10080/ready
curl -sS http://localhost:10086/ready
curl -sS http://localhost:10090/ready
```

停止服务：

```bash
docker compose down
```

## 配置方式

应用启动时会读取 `config.yaml`。如果文件不存在，则使用默认值和环境变量。环境变量前缀为 `LLM_GATEWAY_`，Docker Compose 当前主要通过环境变量配置。

复制示例配置：

```bash
cp config.yaml.example config.yaml
```

常用配置：

| 配置项 | 环境变量 | 说明 |
| --- | --- | --- |
| `gateway.port` | `LLM_GATEWAY_GATEWAY_PORT` | Gateway HTTP 端口 |
| `control.port` | `LLM_GATEWAY_CONTROL_PORT` | Control HTTP 端口 |
| `control.jwt_secret` | `LLM_GATEWAY_CONTROL_JWT_SECRET` | 管理后台会话 JWT 密钥 |
| `database.*` | `LLM_GATEWAY_DATABASE_*` | PostgreSQL 连接配置 |
| `redis.*` | `LLM_GATEWAY_REDIS_*` | Redis 连接配置 |
| `secret.encryption_key` | `LLM_GATEWAY_SECRET_ENCRYPTION_KEY` | Provider 密钥加密材料 |
| `bootstrap.*` | `LLM_GATEWAY_BOOTSTRAP_*` | 初始管理员账号 |

生产部署时必须替换开发默认密钥，至少包括：

- `LLM_GATEWAY_CONTROL_JWT_SECRET`
- `LLM_GATEWAY_SECRET_ENCRYPTION_KEY`
- 数据库密码
- 初始管理员密码

注意：Provider API Key 会加密保存。Provider 创建后，应保持 `LLM_GATEWAY_SECRET_ENCRYPTION_KEY` 稳定，否则历史 Provider Key 可能无法解密。

## 管理后台配置流程

登录 Control UI 后，按以下顺序配置：

1. 创建 Provider。
   - 类型：`deepseek`
   - 真实 DeepSeek Base URL：`https://api.deepseek.com`
   - 本地隔离测试 Base URL：`http://mock-provider:10090`
   - API Key：上游供应商 Key，保存前会加密。
2. 创建模型。
   - 平台模型名：客户端请求时使用的名称，例如 `deepseek-chat` 或 `isolated-chat`。
   - 上游模型名：转发给 Provider 时使用的名称，例如 `deepseek-chat`。
3. 创建价格。
   - UI 中按每 100 万 tokens 填写。
   - 前端提交时会转换为后端存储的每 1000 tokens 价格字段。
4. 创建虚拟 Key。
5. 给 Key 绑定允许访问的模型。
   - 显式模型白名单为空时，表示允许访问所有已启用模型。
6. 根据需要配置 Key 权限和预算策略。

如果模型没有当前生效的价格，Gateway 会拒绝该模型请求，并返回 `price_not_configured`。

## OpenAI 兼容调用

列出模型：

```bash
curl -sS http://localhost:10080/v1/models \
  -H "Authorization: Bearer <virtual-key>"
```

非流式聊天：

```bash
curl -sS http://localhost:10080/v1/chat/completions \
  -H "Authorization: Bearer <virtual-key>" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "deepseek-chat",
    "messages": [{"role": "user", "content": "hello"}],
    "max_tokens": 128
  }'
```

流式聊天：

```bash
curl -N http://localhost:10080/v1/chat/completions \
  -H "Authorization: Bearer <virtual-key>" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "deepseek-chat",
    "messages": [{"role": "user", "content": "hello"}],
    "stream": true,
    "max_tokens": 128
  }'
```

## Claude Code / Anthropic 兼容调用

Claude Code 可以通过网关暴露的 Anthropic 兼容端点使用 DeepSeek。

```bash
export ANTHROPIC_BASE_URL=http://localhost:10080/anthropic
export ANTHROPIC_AUTH_TOKEN=<virtual-key>
```

支持的端点：

- `POST /anthropic/v1/messages`
- `POST /anthropic/v1/messages/count_tokens`
- `POST /v1/messages`
- `POST /v1/messages/count_tokens`

示例请求：

```bash
curl -sS http://localhost:10080/anthropic/v1/messages \
  -H "x-api-key: <virtual-key>" \
  -H "anthropic-version: 2023-06-01" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "deepseek-chat",
    "max_tokens": 128,
    "messages": [{"role": "user", "content": "hello"}]
  }'
```

Gateway 会从 `x-api-key` 读取虚拟 Key，解析平台模型名，将其替换为配置的上游模型名，然后带上加密保存的上游 Provider Key 转发请求。

## 本地隔离测试 Provider

`mock-provider` 是一个本地 DeepSeek 兼容 mock 上游，用于验证完整网关链路，同时避免访问真实 DeepSeek。

它实现了：

- `POST /v1/chat/completions`
- `POST /anthropic/v1/messages`
- `POST /anthropic/v1/messages/count_tokens`
- `GET /health`
- `GET /ready`

在 Control 中创建隔离 Provider：

```text
name: isolated-test-provider
provider_type: deepseek
base_url: http://mock-provider:10090
api_key: 任意非空测试值
enabled: true
```

再创建隔离模型和 Key：

```text
platform model: isolated-chat
upstream model: deepseek-chat
price: input 0 / output 0
virtual key: 只授权 isolated-chat
```

冒烟测试：

```bash
curl -sS http://localhost:10080/v1/chat/completions \
  -H "Authorization: Bearer <virtual-key>" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "isolated-chat",
    "messages": [{"role": "user", "content": "ping"}],
    "max_tokens": 16
  }'
```

预期响应包含：

```json
{
  "id": "chatcmpl-isolated",
  "model": "deepseek-chat"
}
```

`mock-provider` 默认关闭逐请求日志，避免压测时刷屏。需要打开时可以配置：

```yaml
LLM_GATEWAY_MOCK_PROVIDER_LOG_REQUESTS: "true"
```

## 压力测试

建议只对隔离 Provider 做压测。除非已经明确接受成本和限流影响，否则不要压测真实 DeepSeek。

示例：

```bash
printf '%s' '{"model":"isolated-chat","messages":[{"role":"user","content":"ping"}],"max_tokens":16}' > /tmp/isolated-chat-body.json

ab -n 300 -c 30 \
  -p /tmp/isolated-chat-body.json \
  -T application/json \
  -H "Authorization: Bearer <virtual-key>" \
  http://127.0.0.1:10080/v1/chat/completions
```

查看隔离 Provider 的用量记录：

```bash
docker compose exec -T postgres psql -U llm_gateway -d llm_gateway -c "
SELECT providers.name AS provider,
       models.platform_name AS model,
       count(*) AS events,
       sum(usage_events.total_tokens) AS tokens,
       max(usage_events.created_at) AS latest
FROM usage_events
JOIN providers ON providers.id = usage_events.provider_id
JOIN models ON models.id = usage_events.model_id
WHERE providers.name = 'isolated-test-provider'
GROUP BY providers.name, models.platform_name;"
```

查看容器资源快照：

```bash
docker stats --no-stream
```

## 开发命令

运行 Go 测试：

```bash
go test ./...
```

运行集成测试：

```bash
go test -tags=integration -count=1 ./...
```

构建前端：

```bash
npm run build --prefix web
```

重建并启动 Docker 服务：

```bash
docker compose up -d --build
```

常用 Make 命令：

```bash
make build
make test
make test-integration
make docker-up
make docker-down
```

## API 概览

Gateway：

- `GET /health`
- `GET /ready`
- `GET /v1/models`
- `POST /v1/chat/completions`
- `POST /v1/messages`
- `POST /v1/messages/count_tokens`
- `POST /anthropic/v1/messages`
- `POST /anthropic/v1/messages/count_tokens`

Control：

- `POST /api/admin/login`
- `/api/admin/users`
- `/api/admin/keys`
- `/api/admin/providers`
- `/api/admin/models`
- `/api/admin/prices`
- `/api/admin/budgets`
- `/api/admin/usage/*`
- `/api/admin/settings`
- `/api/admin/exports`
- `/api/admin/audit`

## 运行注意事项

- Provider API Key 会加密保存，生产环境必须妥善管理 `LLM_GATEWAY_SECRET_ENCRYPTION_KEY`。
- Key 的显式模型白名单为空时，表示允许访问所有已启用模型。
- Gateway 会为成功请求和 Provider 错误请求写入用量流水。
- 鉴权、限流、预算、熔断等网关侧拒绝会尽量写入轻量请求日志，便于审计。
- 流式请求如果上游没有返回最终 usage，Gateway 会根据输入和输出文本估算 tokens。
