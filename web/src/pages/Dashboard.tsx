import { useEffect, useMemo, useState } from "react";
import { Link } from "react-router-dom";

import {
  getTodayUsage,
  getUsageSummary,
  listExports,
  listProviders,
  type ExportTask,
  type Provider,
  type TodayUsage,
  type UsageTotals,
} from "../api/client";
import { getSession, isAdminSession } from "../auth";

const emptySummary: UsageTotals = {
  request_count: 0,
  success_count: 0,
  error_count: 0,
  input_tokens: 0,
  output_tokens: 0,
  total_tokens: 0,
  upstream_cost: "0",
  internal_cost: "0",
  estimated_count: 0,
};

export default function Dashboard() {
  const session = getSession();
  const isAdmin = isAdminSession(session);
  const [todayUsage, setTodayUsage] = useState<TodayUsage | null>(null);
  const [todaySummary, setTodaySummary] = useState<UsageTotals>(emptySummary);
  const [weekSummary, setWeekSummary] = useState<UsageTotals>(emptySummary);
  const [providers, setProviders] = useState<Provider[]>([]);
  const [exports, setExports] = useState<ExportTask[]>([]);

  useEffect(() => {
    getTodayUsage()
      .then(setTodayUsage)
      .catch(() => {
        setTodayUsage({
          request_count: "0",
          success_count: "0",
          error_count: "0",
          input_tokens: "0",
          output_tokens: "0",
          total_tokens: "0",
          upstream_cost_micros: "0",
          estimated_count: "0",
          internal_cost_micros: "0",
        });
      });

    getUsageSummary({ preset: "today" }).then(setTodaySummary).catch(() => setTodaySummary(emptySummary));
    getUsageSummary({ preset: "7d" }).then(setWeekSummary).catch(() => setWeekSummary(emptySummary));
    if (isAdmin) {
      listProviders().then(setProviders).catch(() => setProviders([]));
      listExports({ limit: 20 }).then(setExports).catch(() => setExports([]));
    }
  }, [isAdmin]);

  const circuitCounts = useMemo(() => countBy(providers, (provider) => provider.circuit_state || "unknown"), [providers]);
  const exportCounts = useMemo(() => countBy(exports, (task) => task.status || "unknown"), [exports]);

  return (
    <div className="space-y-6">
      <section className="rounded-[28px] bg-white p-5 shadow-sm lg:p-6">
        <div className="flex flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
          <div>
            <div className="text-sm font-medium text-emerald-600">{isAdmin ? "管理员工作台" : "用户工作台"}</div>
            <h1 className="mt-1 text-2xl font-bold text-slate-950">仪表盘</h1>
            <p className="mt-2 text-sm text-slate-500">
              {isAdmin ? "查看网关整体运行、供应商状态、导出任务和用量趋势。" : "查看你的 API 调用、Token 消耗和近期用量记录。"}
            </p>
          </div>
          <Link className="inline-flex w-fit items-center rounded-2xl bg-emerald-500 px-4 py-3 text-sm font-semibold text-white transition hover:bg-emerald-600" to="/usage">
            查看 API 日志
          </Link>
        </div>
      </section>

      <section className="grid gap-4 md:grid-cols-4">
        <Stat label="今日请求" value={formatNumber(todayUsage?.request_count ?? todaySummary.request_count)} tone="green" />
        <Stat label="今日 Token" value={formatNumber(todayUsage?.total_tokens ?? todaySummary.total_tokens)} />
        <Stat label="今日错误" value={formatNumber(todayUsage?.error_count ?? todaySummary.error_count)} />
        <Stat label="今日成本" value={formatCost(todayUsage?.internal_cost_micros, todaySummary.internal_cost)} />
      </section>

      <section className="grid gap-4 md:grid-cols-4">
        <Stat label="7 天请求" value={formatNumber(weekSummary.request_count)} />
        <Stat label="7 天 Token" value={formatNumber(weekSummary.total_tokens)} />
        <Stat label="7 天错误" value={formatNumber(weekSummary.error_count)} />
        <Stat label="7 天内部成本" value={formatMoney(weekSummary.internal_cost)} />
      </section>

      {isAdmin ? (
        <div className="grid gap-4 lg:grid-cols-2">
          <section className="rounded-[28px] bg-white p-5 shadow-sm">
            <div className="mb-4 flex items-center justify-between gap-3">
              <h2 className="text-base font-semibold">供应商熔断状态</h2>
              <Link className="text-sm font-medium text-emerald-700 hover:text-emerald-800" to="/providers">管理</Link>
            </div>
            <div className="grid gap-3 sm:grid-cols-3">
              {Object.entries(circuitCounts).map(([state, count]) => (
                <Stat key={state} label={stateLabel(state)} value={formatNumber(count)} compact />
              ))}
              {providers.length === 0 && <div className="text-sm text-slate-500">暂无供应商数据。</div>}
            </div>
          </section>

          <section className="rounded-[28px] bg-white p-5 shadow-sm">
            <div className="mb-4 flex items-center justify-between gap-3">
              <h2 className="text-base font-semibold">导出任务状态</h2>
              <Link className="text-sm font-medium text-emerald-700 hover:text-emerald-800" to="/exports">打开</Link>
            </div>
            <div className="grid gap-3 sm:grid-cols-4">
              {Object.entries(exportCounts).map(([status, count]) => (
                <Stat key={status} label={taskStatusLabel(status)} value={formatNumber(count)} compact />
              ))}
              {exports.length === 0 && <div className="text-sm text-slate-500">暂无导出任务。</div>}
            </div>
          </section>
        </div>
      ) : null}

      <div className="grid gap-4 md:grid-cols-2">
        <Link className="rounded-[28px] bg-white p-5 shadow-sm transition hover:-translate-y-0.5 hover:shadow-md" to="/usage">
          <h2 className="mb-2 text-base font-semibold">用量分析</h2>
          <p className="text-sm text-slate-600">查看汇总、每日趋势、维度拆分和最近 API 日志。</p>
        </Link>
        {isAdmin ? (
          <Link className="rounded-[28px] bg-white p-5 shadow-sm transition hover:-translate-y-0.5 hover:shadow-md" to="/settings">
            <h2 className="mb-2 text-base font-semibold">系统设置</h2>
            <p className="text-sm text-slate-600">检查运行时配置，并通过版本号保护更新。</p>
          </Link>
        ) : (
          <div className="rounded-[28px] bg-white p-5 shadow-sm">
            <h2 className="mb-2 text-base font-semibold">账号范围</h2>
            <p className="text-sm text-slate-600">普通用户视图只展示当前账号自己的用量数据。</p>
          </div>
        )}
      </div>
    </div>
  );
}

function Stat({ label, value, compact = false, tone = "slate" }: { label: string; value: string; compact?: boolean; tone?: "slate" | "green" }) {
  return (
    <div className={compact ? "rounded-2xl bg-slate-50 p-3" : "rounded-[28px] bg-white p-5 shadow-sm"}>
      <div className="text-xs font-medium text-slate-500">{label}</div>
      <div className={[compact ? "mt-1 text-lg" : "mt-2 text-2xl", "font-bold", tone === "green" ? "text-emerald-600" : "text-slate-950"].join(" ")}>{value}</div>
    </div>
  );
}

function countBy<T>(items: T[], getKey: (item: T) => string) {
  return items.reduce<Record<string, number>>((acc, item) => {
    const key = getKey(item);
    acc[key] = (acc[key] || 0) + 1;
    return acc;
  }, {});
}

function formatNumber(value: number | string | null | undefined) {
  const numeric = Number(value ?? 0);
  return Number.isFinite(numeric) ? numeric.toLocaleString() : String(value ?? "0");
}

function formatMoney(value: number | string | null | undefined) {
  const numeric = Number(value ?? 0);
  return Number.isFinite(numeric) ? numeric.toLocaleString(undefined, { maximumFractionDigits: 6 }) : String(value ?? "0");
}

function formatCost(micros: number | string | null | undefined, fallback: number | string | null | undefined) {
  if (micros !== undefined && micros !== null) {
    const numeric = Number(micros);
    if (Number.isFinite(numeric)) {
      return (numeric / 1_000_000).toLocaleString(undefined, { maximumFractionDigits: 6 });
    }
  }
  return formatMoney(fallback);
}

function stateLabel(value: string) {
  const labels: Record<string, string> = { closed: "正常", open: "熔断", half_open: "半开" };
  return labels[value] || value;
}

function taskStatusLabel(value: string) {
  const labels: Record<string, string> = { pending: "等待", running: "运行中", completed: "已完成", failed: "失败", cancelled: "已取消" };
  return labels[value] || value;
}
