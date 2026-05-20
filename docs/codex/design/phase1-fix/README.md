# Phase 1 Fix 设计文档索引

本目录用于补充 LLM-Gateway 第一阶段修复设计。依据：

- `docs/codex/audit/phase0-phase1-audit.md`
- `docs/claude/design/phase1/design-details.md`
- `docs/claude/design/phase1/tech-selection.md`
- `docs/claude/design/phase1/testing-strategy.md`
- `docs/superpowers/plans/2026-05-19-llm-gateway-phase1.md`

## 文档清单

| 文档 | 说明 |
|---|---|
| `fix-scheme.md` | 第一阶段补充方案：目标、边界、验收标准、修复顺序 |
| `tech-selection.md` | 技术选型修订：统一 Go/Docker/前端/测试工具版本与取舍 |
| `testing-logic.md` | 测试逻辑：单元、集成、E2E、安全验收的最小闭环 |
| `implementation-plan.md` | 可执行实施计划：按任务拆分、文件范围、验证命令、提交点 |

## 总体结论

第一阶段补充工作的目标不是扩展 Gateway DeepSeek 链路，而是让已经声明为 Phase 0 + Phase 1 的项目基础与管理后台基础真正可运行、可迁移、可构建、可测试、可审计。

修复完成后必须满足：

- Docker 镜像可构建，`docker compose up` 可启动 PostgreSQL、Redis、Gateway、Control、Worker。
- 初始迁移可在 PostgreSQL 16 上执行成功。
- 配置支持默认值、文件覆盖、标准环境变量覆盖。
- Worker 作为长期进程运行。
- Admin 登录使用数据库角色，普通用户不能访问管理 API。
- 用户/角色/Key 的 Phase 1 最小管理 API 可用。
- 管理写操作进入 `audit_logs`。
- 单元测试、集成测试、前端构建、Docker 构建均有明确验证命令。

