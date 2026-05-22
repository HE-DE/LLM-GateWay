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
    listProviders().then(setProviders).catch(() => setProviders([]));
    listExports({ limit: 20 }).then(setExports).catch(() => setExports([]));
  }, []);

  const circuitCounts = useMemo(() => countBy(providers, (provider) => provider.circuit_state || "unknown"), [providers]);
  const exportCounts = useMemo(() => countBy(exports, (task) => task.status || "unknown"), [exports]);

  return (
    <div className="space-y-6">
      <h1 className="text-2xl font-semibold">Dashboard</h1>

      <section className="grid gap-3 md:grid-cols-4">
        <Stat label="Today requests" value={formatNumber(todayUsage?.request_count ?? todaySummary.request_count)} />
        <Stat label="Today tokens" value={formatNumber(todayUsage?.total_tokens ?? todaySummary.total_tokens)} />
        <Stat label="Today errors" value={formatNumber(todayUsage?.error_count ?? todaySummary.error_count)} />
        <Stat label="Today cost micros" value={formatNumber(todayUsage?.internal_cost_micros ?? "0")} />
      </section>

      <section className="grid gap-3 md:grid-cols-4">
        <Stat label="7d requests" value={formatNumber(weekSummary.request_count)} />
        <Stat label="7d tokens" value={formatNumber(weekSummary.total_tokens)} />
        <Stat label="7d errors" value={formatNumber(weekSummary.error_count)} />
        <Stat label="7d internal cost" value={formatMoney(weekSummary.internal_cost)} />
      </section>

      <div className="grid gap-4 lg:grid-cols-2">
        <section className="rounded-lg border border-slate-200 bg-white p-5">
          <div className="mb-4 flex items-center justify-between gap-3">
            <h2 className="text-base font-semibold">Provider Circuits</h2>
            <Link className="text-sm font-medium text-slate-700 hover:text-slate-950" to="/providers">Manage</Link>
          </div>
          <div className="grid gap-3 sm:grid-cols-3">
            {Object.entries(circuitCounts).map(([state, count]) => (
              <Stat key={state} label={state} value={formatNumber(count)} compact />
            ))}
            {providers.length === 0 && <div className="text-sm text-slate-500">No providers loaded.</div>}
          </div>
        </section>

        <section className="rounded-lg border border-slate-200 bg-white p-5">
          <div className="mb-4 flex items-center justify-between gap-3">
            <h2 className="text-base font-semibold">Export Status</h2>
            <Link className="text-sm font-medium text-slate-700 hover:text-slate-950" to="/exports">Open</Link>
          </div>
          <div className="grid gap-3 sm:grid-cols-4">
            {Object.entries(exportCounts).map(([status, count]) => (
              <Stat key={status} label={status} value={formatNumber(count)} compact />
            ))}
            {exports.length === 0 && <div className="text-sm text-slate-500">No export tasks loaded.</div>}
          </div>
        </section>
      </div>

      <div className="grid gap-4 md:grid-cols-2">
        <Link className="rounded-lg border border-slate-200 bg-white p-5 hover:border-slate-400" to="/usage">
          <h2 className="mb-2 text-base font-semibold">Usage Reporting</h2>
          <p className="text-sm text-slate-600">Review summaries, daily usage, breakdowns, and recent events.</p>
        </Link>
        <Link className="rounded-lg border border-slate-200 bg-white p-5 hover:border-slate-400" to="/settings">
          <h2 className="mb-2 text-base font-semibold">Runtime Settings</h2>
          <p className="text-sm text-slate-600">Inspect system settings and update values with version checks.</p>
        </Link>
      </div>
    </div>
  );
}

function Stat({ label, value, compact = false }: { label: string; value: string; compact?: boolean }) {
  return (
    <div className={compact ? "rounded-lg border border-slate-200 bg-slate-50 p-3" : "rounded-lg border border-slate-200 bg-white p-4"}>
      <div className="text-xs font-medium uppercase text-slate-500">{label}</div>
      <div className={compact ? "mt-1 text-lg font-semibold" : "mt-2 text-xl font-semibold"}>{value}</div>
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
