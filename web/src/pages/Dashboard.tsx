import { useEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { LineChart, type LineSeriesOption } from "echarts/charts";
import { GridComponent, LegendComponent, TooltipComponent, type GridComponentOption, type LegendComponentOption, type TooltipComponentOption } from "echarts/components";
import { CanvasRenderer } from "echarts/renderers";
import * as echarts from "echarts/core";
import type { ComposeOption, ECharts } from "echarts/core";

import {
  getTodayUsage,
  getUsageSummary,
  getUsageTrend,
  listExports,
  listProviders,
  type ExportTask,
  type Provider,
  type TodayUsage,
  type UsageTrend,
  type UsageTrendPoint,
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

type TrendRange = "24h" | "7d" | "month";
type TrendGroupBy = "model" | "user" | "key";

const emptyTrend: UsageTrend = {
  range: "7d",
  bucket: "day",
  group_by: "model",
  start_at: "",
  end_at: "",
  points: [],
};

const rangeLabels: Record<TrendRange, string> = {
  "24h": "近 24 小时",
  "7d": "近 7 天",
  month: "本月",
};

const groupLabels: Record<TrendGroupBy, string> = {
  model: "按模型",
  user: "按用户",
  key: "按 Key",
};

const trendColors = ["#2563eb", "#10b981", "#f59e0b", "#7c3aed", "#06b6d4"];

type TrendChartOption = ComposeOption<LineSeriesOption | GridComponentOption | TooltipComponentOption | LegendComponentOption>;

echarts.use([LineChart, GridComponent, TooltipComponent, LegendComponent, CanvasRenderer]);

export default function Dashboard() {
  const session = getSession();
  const isAdmin = isAdminSession(session);
  const [todayUsage, setTodayUsage] = useState<TodayUsage | null>(null);
  const [todaySummary, setTodaySummary] = useState<UsageTotals>(emptySummary);
  const [weekSummary, setWeekSummary] = useState<UsageTotals>(emptySummary);
  const [providers, setProviders] = useState<Provider[]>([]);
  const [exports, setExports] = useState<ExportTask[]>([]);
  const [trendRange, setTrendRange] = useState<TrendRange>("7d");
  const [trendGroupBy, setTrendGroupBy] = useState<TrendGroupBy>("model");
  const [trend, setTrend] = useState<UsageTrend>(emptyTrend);
  const [trendLoading, setTrendLoading] = useState(false);
  const [trendError, setTrendError] = useState("");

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

  useEffect(() => {
    let cancelled = false;
    async function loadTrend() {
      setTrendLoading(true);
      setTrendError("");
      try {
        const data = await getUsageTrend({ range: trendRange, group_by: trendGroupBy });
        if (!cancelled) {
          setTrend(data);
        }
      } catch (err) {
        if (!cancelled) {
          setTrend(emptyTrend);
          setTrendError(err instanceof Error ? err.message : "加载用量趋势失败");
        }
      } finally {
        if (!cancelled) {
          setTrendLoading(false);
        }
      }
    }
    void loadTrend();
    return () => {
      cancelled = true;
    };
  }, [trendGroupBy, trendRange]);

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

      <section className="overflow-hidden rounded-[28px] bg-white shadow-sm">
        <div className="flex flex-col gap-4 border-b border-slate-100 p-5 lg:flex-row lg:items-center lg:justify-between">
          <div>
            <div className="text-sm font-medium text-emerald-600">用量统计图</div>
            <h2 className="mt-1 text-lg font-semibold text-slate-950">Token 消耗趋势</h2>
            <p className="mt-1 text-sm text-slate-500">
              {rangeLabels[trendRange]} · {groupLabels[trendGroupBy]} · 总 Token 多折线趋势
            </p>
          </div>
          <div className="flex flex-col gap-3 sm:flex-row">
            <select className="rounded-2xl border border-slate-200 bg-slate-50 px-3 py-2 text-sm outline-none focus:border-emerald-400 focus:bg-white focus:ring-2 focus:ring-emerald-100" value={trendGroupBy} onChange={(event) => setTrendGroupBy(event.target.value as TrendGroupBy)}>
              <option value="model">按模型</option>
              {isAdmin && <option value="user">按用户</option>}
              <option value="key">按 Key</option>
            </select>
            <select className="rounded-2xl border border-slate-200 bg-slate-50 px-3 py-2 text-sm outline-none focus:border-emerald-400 focus:bg-white focus:ring-2 focus:ring-emerald-100" value={trendRange} onChange={(event) => setTrendRange(event.target.value as TrendRange)}>
              <option value="24h">近 24 小时</option>
              <option value="7d">近 7 天</option>
              <option value="month">本月</option>
            </select>
          </div>
        </div>
        {trendError ? (
          <div className="p-5 text-sm text-red-600">{trendError}</div>
        ) : (
          <TokenTrendChart trend={trend} loading={trendLoading} />
        )}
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

function TokenTrendChart({ trend, loading }: { trend: UsageTrend; loading: boolean }) {
  const chartRef = useRef<HTMLDivElement | null>(null);
  const instanceRef = useRef<ECharts | null>(null);
  const chart = useMemo(() => buildChartData(trend.points), [trend.points]);
  const groups = useMemo(() => chart.groups.slice(0, 5), [chart.groups]);
  const option = useMemo<TrendChartOption>(() => ({
    color: trendColors,
    grid: { top: 54, right: 22, bottom: 38, left: 64 },
    legend: {
      top: 10,
      left: 8,
      itemWidth: 10,
      itemHeight: 10,
      textStyle: { color: "#475569", fontSize: 12 },
      type: "scroll",
    },
    tooltip: { trigger: "axis" },
    xAxis: {
      type: "category",
      boundaryGap: false,
      data: chart.buckets.map((bucket) => formatBucket(bucket, trend.bucket, trend.range)),
      axisLine: { lineStyle: { color: "#cbd5e1" } },
      axisTick: { show: false },
      axisLabel: { color: "#64748b" },
    },
    yAxis: {
      type: "value",
      axisLabel: {
        color: "#64748b",
        formatter: (value: number | string) => formatCompact(Number(value)),
      },
      splitLine: { lineStyle: { color: "#e2e8f0" } },
    },
    series: groups.map((group) => ({
      name: group.name,
      type: "line",
      smooth: true,
      symbol: "circle",
      symbolSize: 6,
      showSymbol: chart.buckets.length <= 60,
      lineStyle: { width: 3 },
      emphasis: { focus: "series" },
      data: chart.buckets.map((bucket) => group.points.get(bucket)?.total_tokens || 0),
    })),
  }), [chart.buckets, groups, trend.bucket, trend.range]);

  useEffect(() => {
    if (!chartRef.current) {
      return;
    }
    const instance = echarts.init(chartRef.current, undefined, { renderer: "canvas" });
    instanceRef.current = instance;
    const observer = new ResizeObserver(() => instance.resize());
    observer.observe(chartRef.current);
    return () => {
      observer.disconnect();
      instance.dispose();
      instanceRef.current = null;
    };
  }, []);

  useEffect(() => {
    const instance = instanceRef.current;
    if (!instance) {
      return;
    }
    if (loading) {
      instance.showLoading("default", { text: "正在加载趋势..." });
    } else {
      instance.hideLoading();
    }
    instance.setOption(option, true);
  }, [loading, option]);

  return (
    <div className="p-5">
      <div className="mb-4 flex flex-wrap items-center gap-4 text-xs text-slate-500">
        <span>{loading ? "正在加载趋势..." : `共 ${formatNumber(trend.points.length)} 个趋势点`}</span>
        <span>总 Token {formatCompact(chart.total)}</span>
      </div>
      <div className="overflow-x-auto">
        <div ref={chartRef} className="h-[320px] min-w-[760px] rounded-[22px] bg-slate-50" role="img" aria-label="Token 消耗趋势图" />
      </div>
      {groups.length === 0 ? (
        <div className="mt-4 text-sm text-slate-500">暂无可展示的 Token 趋势数据。</div>
      ) : null}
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

function buildChartData(points: UsageTrendPoint[]) {
  const buckets = Array.from(new Set(points.map((point) => point.bucket))).sort();
  const byGroup = new Map<string, { id: string; name: string; total: number; points: Map<string, UsageTrendPoint> }>();
  for (const point of points) {
    const existing = byGroup.get(point.group_id) || { id: point.group_id, name: point.group_name || point.group_id, total: 0, points: new Map<string, UsageTrendPoint>() };
    existing.total += point.total_tokens;
    existing.points.set(point.bucket, point);
    byGroup.set(point.group_id, existing);
  }
  const groups = Array.from(byGroup.values()).sort((a, b) => b.total - a.total);
  const max = points.reduce((value, point) => Math.max(value, point.total_tokens), 0);
  const total = points.reduce((value, point) => value + point.total_tokens, 0);
  return { buckets, groups, max, total };
}

function formatCompact(value: number) {
  if (value >= 1_000_000) {
    return `${(value / 1_000_000).toLocaleString(undefined, { maximumFractionDigits: 2 })}M`;
  }
  if (value >= 1_000) {
    return `${(value / 1_000).toLocaleString(undefined, { maximumFractionDigits: 1 })}K`;
  }
  return Math.round(value).toLocaleString();
}

function formatBucket(value: string, bucket: string, range?: string) {
  const date = new Date(value);
  if (!Number.isFinite(date.getTime())) {
    return value;
  }
  if (range === "24h" || bucket === "minute" || bucket === "hour") {
    return date.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
  }
  return date.toLocaleDateString(undefined, { month: "2-digit", day: "2-digit" });
}

function stateLabel(value: string) {
  const labels: Record<string, string> = { closed: "正常", open: "熔断", half_open: "半开" };
  return labels[value] || value;
}

function taskStatusLabel(value: string) {
  const labels: Record<string, string> = { pending: "等待", running: "运行中", completed: "已完成", failed: "失败", cancelled: "已取消" };
  return labels[value] || value;
}
