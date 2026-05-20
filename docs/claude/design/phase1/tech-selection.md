# Phase 0+1 技术选型

> 基于 [LLM-Gateway 全局设计方案](../../ALL/LLM-Gateway.md)
> 选型原则：单一公网入口、虚拟 Key 不落地、可信记账、预算强约束、安全前置、可运维

## 1. 技术栈总览

| 层 | 技术 | 版本 | 说明 |
|---|---|---|---|
| 后端语言 | Go | 1.22+ | goroutine 天然适合网关并发、流式转发场景 |
| HTTP 框架 | Gin | 1.10+ | 国内社区活跃，SSE/中间件生态成熟，性能排名靠前 |
| 关系数据库 | PostgreSQL | 16 | 原生表分区、窗口函数、JSONB、丰富聚合——设计文档要求按时间分区和复杂聚合查询 |
| 缓存 | Redis | 7.2+ | 限流计数器、预算预占、Key 校验缓存、实时统计缓存 |
| 前端框架 | React + TypeScript | 18 + 5.x | 生态最大，组件库丰富，管理后台表格/表单场景匹配 |
| 前端构建 | Vite | 6.x | 开发热更新快，构建产物体积小 |
| 前端 UI | shadcn/ui (Radix + Tailwind) | latest | 无打包依赖，TypeScript 原生，样式可控 |
| 数据访问 | sqlc + pgx | 1.27 + 5.x | 编译时生成类型安全 SQL，零反射开销，对分区查询有完全控制 |
| 数据库迁移 | golang-migrate | 4.x | SQL 迁移文件，与 sqlc 兼容，支持 PostgreSQL 特性 |
| 配置管理 | Viper | 2.x | Go 生态标配，支持环境变量/配置文件/默认值三层合并 |
| 结构化日志 | log/slog | 标准库 | Go 1.21+ 内置，零外部依赖，性能足够首期规模 |
| 容器化 | Docker + Docker Compose | latest | 多组件统一编排 |
| 反向代理 | Nginx 或 Caddy | latest | TLS 终止、请求体大小限制、连接超时 |
| 端口（Gateway） | 可配置，默认 `10080` | — | 仅此端口暴露外网 |
| 端口（Control） | 可配置，默认 `10086` | — | 仅内网或本机访问 |

## 2. 关键选型决策

### 2.1 Go 而非 Python/Rust/Node.js

- **Go**：goroutine per connection 模型天然适合网关（并发流式转发），单二进制部署简单，GC 延迟在 1ms 以内对网关路径无影响，国内 Go 后端人才充足
- **Python**：开发快但 async/await 流式转发场景下协程管理复杂，GIL 在混合负载下是瓶颈
- **Rust**：性能最优但迭代速度慢，Phase 0+1 不需要 Rust 的性能边际收益。保留未来关键热路径（如 Key 校验）用 Rust 重写的可能性
- **Node.js**：统一前后端语言的优势不如 Go 在网关场景下的并发优势重要

### 2.2 sqlc 而非 GORM/ent

- GORM 和 ent 是 ORM，对 PostgreSQL 分区表、复杂聚合查询控制力弱
- sqlc 生成类型安全的 Go 代码，编写纯 SQL，编译时验证——错误在 CI 阶段暴露，而非运行时
- pgx 驱动是 PostgreSQL 最高性能的 Go 驱动，原生支持 COPY、LISTEN/NOTIFY
- 网关对 SQL 正确性要求极高（usage 不可重复计费、预算不可算错），编译时类型安全比 ORM 便利性更重要

### 2.3 Redis 而非纯内存缓存

- 设计文档要求：限流、预算预占、实时统计缓存、Key 校验缓存均需支持过期策略和持久化
- Redis 原生提供 TTL、原子计数器、Lua 脚本（预算预占需要原子性）
- 多实例部署时内存缓存无法跨进程共享

### 2.4 单 Module 多二进制而非纯单体

```
cmd/gateway    → Gateway 二进制（外网暴露）
cmd/control    → Control Plane 二进制（不暴露外网）
cmd/worker     → Worker 二进制（不暴露外网，无 HTTP 端口）
internal/      → 共享领域模型、repo、provider 抽象
```

- 设计文档要求 Gateway 与 Control Plane 逻辑隔离、Worker 与请求链路隔离
- 不同二进制可独立水平扩展、独立资源限制、独立更新
- 依然是一个 go.mod，共享内部包，无版本管理负担

## 3. 依赖清单

### 3.1 Go 运行时依赖

| 模块 | 用途 |
|---|---|
| `github.com/gin-gonic/gin` | HTTP 路由与中间件 |
| `github.com/jackc/pgx/v5` | PostgreSQL 驱动 |
| `github.com/sqlc-dev/sqlc` | 代码生成器（工具） |
| `github.com/golang-migrate/migrate/v4` | 数据库迁移 |
| `github.com/redis/go-redis/v9` | Redis 客户端 |
| `github.com/spf13/viper` | 配置管理 |
| `github.com/golang-jwt/jwt/v5` | JWT 令牌（管理后台登录） |
| `golang.org/x/crypto` | 密码哈希、Key 哈希 |
| `github.com/stretchr/testify` | 测试断言 |
| `github.com/testcontainers/testcontainers-go` | 集成测试容器 |

### 3.2 基础设施依赖

| 组件 | 镜像 | 说明 |
|---|---|---|
| PostgreSQL 16 | `postgres:16-alpine` | `db/` 目录映射到宿主机持久化 |
| Redis 7 | `redis:7-alpine` | AOF 持久化 |

### 3.3 开发工具链

| 工具 | 用途 |
|---|---|
| `sqlc` | 从 SQL 生成 Go 类型安全代码 |
| `golang-migrate` | 数据库迁移执行 |
| `golangci-lint` | Go 代码静态分析 |
| `air` | Go 热重载（开发用） |

## 4. 后续迁移路径

当 Phase 5 引入内网 SGLang 或规模增长后：

1. **Go → Rust 热路径**：Key 校验（当前已在 1ms 以内，但 300 人规模下可考虑）可按需用 Rust + FFI 重写
2. **Redis → Redis Cluster**：水平扩展缓存层
3. **多 Gateway 副本**：无状态设计天然支持水平扩展
4. **独立 Control Plane**：管理后台与 Gateway 物理分离
5. **独立只读 replica**：报表查询走只读库

当前选型均可平滑演进，无需推倒重建。
