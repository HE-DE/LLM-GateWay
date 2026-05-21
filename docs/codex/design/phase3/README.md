# Phase 3 设计文档索引

本目录用于定义 LLM-Gateway 第三阶段建设方案。依据：

- `docs/ALL/LLM-Gateway.md`
- `docs/codex/design/phase1-fix/README.md`
- `docs/codex/design/phase2/README.md`
- `docs/codex/design/phase2/design-scheme.md`
- `docs/codex/design/phase2/tech-selection.md`
- `docs/codex/design/phase2/testing-strategy.md`
- `docs/codex/design/phase2/implementation-plan.md`
- 当前 `main` 分支中已合并的 Phase 2 Gateway、Control、Worker、sqlc、React/Vite 基线

## 文档清单

| 文档 | 说明 |
|---|---|
| `design-scheme.md` | Phase 3 设计方案：目标、边界、后台能力、报表导出、系统设置、前端安全和验收标准 |
| `tech-selection.md` | Phase 3 技术选型：Control API、Export Worker、CSV 文件、Admin API 限流、前端和测试工具的取舍 |
| `testing-strategy.md` | Phase 3 测试策略：后端单元、集成、导出一致性、前端构建和安全检查 |
| `implementation-plan.md` | Phase 3 可执行计划：按任务拆分、文件范围、验证命令和提交点 |

## 总体结论

Phase 3 的目标是把 Phase 2 已经跑通的 DeepSeek Gateway 主链路补成可管理、可查询、可导出的管理平台。第三阶段不重写 Gateway 请求路径，而是在 Control Plane、Worker 和 Web Console 上补齐首期管理闭环。

本阶段优先完成：

- 用户、虚拟 Key、Provider、模型、价格和预算的完整后台管理体验。
- 用量统计查询，覆盖今日、7 天、15 天、本月、本年和自定义时间范围。
- 按用户、Key、模型、Provider 等维度查询和聚合 usage。
- 报表导出任务、Export Worker 心跳和超时恢复。
- Admin API 独立限流，避免后台查询和批量操作影响 Gateway。
- 系统设置版本控制和配置变更审计。
- Web Console 前端安全基线，包括敏感值脱敏、二次确认、认证态处理和资源加载约束。

本阶段不推进备份恢复、审计日志长期清理、导出文件定期清理、完整告警系统、容量评估和内网 SGLang。这些内容属于 Phase 4 和 Phase 5。
