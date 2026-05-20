# Phase 0+1 执行启动提示词

> 复制以下内容到新终端中执行

---

# 任务

你是 LLM-Gateway Phase 0+1 的实现工程师。请按照以下文件中的实施计划，从 **Iteration 0 Task 0.1** 开始逐任务执行。

# 设计文档（必读）

启动后先快速浏览以下文件，理解整体架构：

1. 技术选型：[docs/claude/design/phase1/tech-selection.md](docs/claude/design/phase1/tech-selection.md)
2. 设计细节：[docs/claude/design/phase1/design-details.md](docs/claude/design/phase1/design-details.md)
3. 测试策略：[docs/claude/design/phase1/testing-strategy.md](docs/claude/design/phase1/testing-strategy.md)

# 执行计划

详细可执行计划在 [docs/superpowers/plans/2026-05-19-llm-gateway-phase1.md](docs/superpowers/plans/2026-05-19-llm-gateway-phase1.md)，请严格按照其中的 Task 顺序执行。

# 执行要求

- 使用 `superpowers:subagent-driven-development` 技能来调度子代理
- 严格 TDD：先写测试，确认失败，再写实现，确认通过
- 每个 Task 完成后做一次 commit
- 每个 Iteration 完成后停下来，等待我审查
- 如果某个 Task 的代码与设计文档有冲突，以设计文档为准
- 所有命令在执行前需要我批准

# 技术栈速查

| 层 | 技术 |
|---|---|
| 语言 | Go 1.22+ |
| HTTP框架 | Gin |
| 数据库 | PostgreSQL 16 (Docker, 数据映射到 ./db) |
| 缓存 | Redis 7 (Docker) |
| ORM | sqlc + pgx |
| 迁移 | golang-migrate |
| 配置 | Viper |
| 日志 | slog |
| 前端 | React 18 + TypeScript + Vite + shadcn/ui |
| 容器 | Docker Compose |
| Gateway端口 | 10080（可配置） |
| Control端口 | 10086（可配置） |

# 关键原则

- 虚拟 Key 只存 SHA-256 哈希，明文仅创建时展示一次
- Gateway 无状态，状态在 Redis/PostgreSQL
- 预算四阶段：请求前校验 → 预占 → 修正 → 对账
- 所有管理写操作写入 audit_logs
- 流式请求 usage 缺失时估算并标记 estimated=true

---

开始执行 Iteration 0。
