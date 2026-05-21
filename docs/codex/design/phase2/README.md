# Phase 2 设计文档索引

本目录用于定义 LLM-Gateway 第二阶段建设方案。依据：

- `docs/ALL/LLM-Gateway.md`
- `docs/codex/design/phase1-fix/README.md`
- `docs/codex/design/phase1-fix/fix-scheme.md`
- `docs/codex/design/phase1-fix/implementation-plan.md`
- `docs/codex/design/phase1-fix/tech-selection.md`
- `docs/codex/design/phase1-fix/testing-logic.md`
- 当前代码中的 Gateway、Control、Worker、迁移、sqlc、testcontainers 基线

## 文档清单

| 文档 | 说明 |
|---|---|
| `design-scheme.md` | Phase 2 设计方案：目标、边界、架构、数据流、状态一致性和验收标准 |
| `tech-selection.md` | Phase 2 技术选型：Gateway 链路、Provider、Redis、预算、Worker、监控的取舍 |
| `testing-strategy.md` | Phase 2 测试策略：单元、集成、E2E smoke、并发、安全和一致性测试 |
| `implementation-plan.md` | Phase 2 可执行计划：按任务拆分、文件范围、验证命令和提交点 |

## 总体结论

Phase 2 的目标是把 Phase 1 Fix 已经具备的管理面、虚拟 Key、审计、迁移和 Worker 骨架推进为可调用、可记账、可限额、可对账的 DeepSeek Gateway 主链路。

本阶段优先完成：

- Gateway OpenAI-compatible `/v1/chat/completions` 非流式和流式代理。
- 虚拟 Key 鉴权、Key 权限检查、Key 级 RPM/TPM/并发限制。
- DeepSeek Provider 客户端、模型解析、usage 捕获和错误映射。
- 预算策略、请求前预占、请求后修正和硬停止拒绝。
- `usage_events` 明细写入、今日实时统计缓存和增量日聚合。
- Reconciliation Worker 修复预算异常状态。
- DeepSeek Provider 熔断和可观测指标。

本阶段不推进完整报表导出、复杂管理后台页面、审批流、备份恢复和内网 SGLang。这些内容分别属于 Phase 3、Phase 4 和 Phase 5。
