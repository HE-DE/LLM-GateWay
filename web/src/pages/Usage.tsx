import { useEffect, useMemo, useState } from "react";

import {
  getUsageBreakdown,
  getUsageDaily,
  getUsageEvents,
  getUsageSummary,
  type UsageBreakdown,
  type UsageDaily,
  type UsageEvent,
  type UsageFilters,
  type UsageTotals,
} from "../api/client";

type Preset = "today" | "7d" | "15d" | "month" | "year" | "custom";

const presetOptions: Preset[] = ["today", "7d", "15d", "month", "year", "custom"];
const groupOptions = ["model", "provider", "user", "key", "status"];
const statusOptions = ["", "success", "error", "interrupted", "timeout", "rejected"];
const usageSourceOptions = ["", "upstream", "estimated", "manual"];
const inputClass = "rounded-md border border-slate-300 px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-slate-400";
const buttonClass = "rounded-md bg-slate-900 px-3 py-2 text-sm font-medium text-white hover:bg-slate-800";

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

export default function Usage() {
  const [preset, setPreset] = useState<Preset>("7d");
  const [startAt, setStartAt] = useState("");
  const [endAt, setEndAt] = useState("");
  const [userId, setUserId] = useState("");
  const [keyId, setKeyId] = useState("");
  const [providerId, setProviderId] = useState("");
  const [modelId, setModelId] = useState("");
  const [status, setStatus] = useState("");
  const [usageSource, setUsageSource] = useState("");
  const [groupBy, setGroupBy] = useState("model");
  const [summary, setSummary] = useState<UsageTotals>(emptySummary);
  const [daily, setDaily] = useState<UsageDaily[]>([]);
  const [breakdown, setBreakdown] = useState<UsageBreakdown[]>([]);
  const [events, setEvents] = useState<UsageEvent[]>([]);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [refreshKey, setRefreshKey] = useState(0);

  const filters = useMemo<UsageFilters | null>(() => {
    if (preset === "custom" && (!startAt || !endAt)) {
      return null;
    }
    if (preset === "custom" && !validCustomRange(startAt, endAt)) {
      return null;
    }
    return {
      preset,
      start_at: preset === "custom" ? toRfc3339(startAt) : undefined,
      end_at: preset === "custom" ? toRfc3339(endAt) : undefined,
      user_id: userId.trim() || undefined,
      key_id: keyId.trim() || undefined,
      provider_id: providerId.trim() || undefined,
      model_id: modelId.trim() || undefined,
      status: status || undefined,
      usage_source: usageSource || undefined,
    };
  }, [endAt, keyId, modelId, preset, providerId, startAt, status, usageSource, userId]);

  useEffect(() => {
    let cancelled = false;
    const timeout = window.setTimeout(() => {
      if (!filters) {
        setError("Custom range requires start before end.");
        return;
      }

      const activeFilters = filters;
      async function loadUsage() {
        setLoading(true);
        setError("");
        try {
          const [nextSummary, nextDaily, nextBreakdown, nextEvents] = await Promise.all([
            getUsageSummary(activeFilters),
            getUsageDaily(activeFilters),
            getUsageBreakdown({ ...activeFilters, group_by: groupBy, limit: 50 }),
            getUsageEvents({ ...activeFilters, limit: 50 }),
          ]);
          if (!cancelled) {
            setSummary(nextSummary);
            setDaily(nextDaily);
            setBreakdown(nextBreakdown);
            setEvents(nextEvents);
          }
        } catch (err) {
          if (!cancelled) {
            setError(err instanceof Error ? err.message : "Failed to load usage");
          }
        } finally {
          if (!cancelled) {
            setLoading(false);
          }
        }
      }

      void loadUsage();
    }, 0);
    return () => {
      cancelled = true;
      window.clearTimeout(timeout);
    };
  }, [filters, groupBy, refreshKey]);

  return (
    <div className="space-y-5">
      <header className="flex items-center justify-between gap-3">
        <h1 className="text-2xl font-bold">Usage</h1>
        <button type="button" className={buttonClass} onClick={() => setRefreshKey((value) => value + 1)}>
          Refresh
        </button>
      </header>

      {error && <div className="rounded-md border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">{error}</div>}

      <section className="rounded-lg border border-slate-200 bg-white p-4">
        <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-6">
          <select className={inputClass} value={preset} onChange={(event) => setPreset(event.target.value as Preset)}>
            {presetOptions.map((option) => (
              <option key={option} value={option}>
                {option}
              </option>
            ))}
          </select>
          <input className={inputClass} type="datetime-local" value={startAt} onChange={(event) => setStartAt(event.target.value)} disabled={preset !== "custom"} />
          <input className={inputClass} type="datetime-local" value={endAt} onChange={(event) => setEndAt(event.target.value)} disabled={preset !== "custom"} />
          <input className={inputClass} placeholder="User ID" value={userId} onChange={(event) => setUserId(event.target.value)} />
          <input className={inputClass} placeholder="Key ID" value={keyId} onChange={(event) => setKeyId(event.target.value)} />
          <input className={inputClass} placeholder="Provider ID" value={providerId} onChange={(event) => setProviderId(event.target.value)} />
          <input className={inputClass} placeholder="Model ID" value={modelId} onChange={(event) => setModelId(event.target.value)} />
          <select className={inputClass} value={status} onChange={(event) => setStatus(event.target.value)}>
            {statusOptions.map((option) => (
              <option key={option || "all"} value={option}>
                {option || "all statuses"}
              </option>
            ))}
          </select>
          <select className={inputClass} value={usageSource} onChange={(event) => setUsageSource(event.target.value)}>
            {usageSourceOptions.map((option) => (
              <option key={option || "all"} value={option}>
                {option || "all sources"}
              </option>
            ))}
          </select>
          <select className={inputClass} value={groupBy} onChange={(event) => setGroupBy(event.target.value)}>
            {groupOptions.map((option) => (
              <option key={option} value={option}>
                group by {option}
              </option>
            ))}
          </select>
          <div className="flex items-center text-sm text-slate-500 xl:col-span-2">{loading ? "Loading usage data..." : "Showing latest 50 breakdown rows and events."}</div>
        </div>
      </section>

      <section className="grid gap-3 md:grid-cols-4">
        <Stat label="Requests" value={formatNumber(summary.request_count)} />
        <Stat label="Success / Error" value={`${formatNumber(summary.success_count)} / ${formatNumber(summary.error_count)}`} />
        <Stat label="Tokens" value={formatNumber(summary.total_tokens)} />
        <Stat label="Internal cost" value={formatMoney(summary.internal_cost)} />
      </section>

      <Table title="Daily">
        <table className="w-full min-w-[900px] text-left text-sm">
          <thead className="border-b bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
            <tr>
              <th className="px-4 py-3">Date</th>
              <th className="px-4 py-3">Requests</th>
              <th className="px-4 py-3">Success</th>
              <th className="px-4 py-3">Errors</th>
              <th className="px-4 py-3">Input</th>
              <th className="px-4 py-3">Output</th>
              <th className="px-4 py-3">Total</th>
              <th className="px-4 py-3">Cost</th>
            </tr>
          </thead>
          <tbody>
            {daily.map((row) => (
              <tr key={row.date} className="border-b last:border-0">
                <td className="px-4 py-3 font-medium">{row.date}</td>
                <td className="px-4 py-3">{formatNumber(row.request_count)}</td>
                <td className="px-4 py-3">{formatNumber(row.success_count)}</td>
                <td className="px-4 py-3">{formatNumber(row.error_count)}</td>
                <td className="px-4 py-3">{formatNumber(row.input_tokens)}</td>
                <td className="px-4 py-3">{formatNumber(row.output_tokens)}</td>
                <td className="px-4 py-3">{formatNumber(row.total_tokens)}</td>
                <td className="px-4 py-3">{formatMoney(row.internal_cost)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </Table>

      <Table title="Breakdown">
        <table className="w-full min-w-[900px] text-left text-sm">
          <thead className="border-b bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
            <tr>
              <th className="px-4 py-3">Group</th>
              <th className="px-4 py-3">ID</th>
              <th className="px-4 py-3">Requests</th>
              <th className="px-4 py-3">Success</th>
              <th className="px-4 py-3">Errors</th>
              <th className="px-4 py-3">Tokens</th>
              <th className="px-4 py-3">Estimated</th>
              <th className="px-4 py-3">Cost</th>
            </tr>
          </thead>
          <tbody>
            {breakdown.map((row) => (
              <tr key={`${row.group_id}-${row.group_name}`} className="border-b last:border-0">
                <td className="px-4 py-3 font-medium">{row.group_name || "unknown"}</td>
                <td className="px-4 py-3 font-mono text-xs text-slate-600">{row.group_id}</td>
                <td className="px-4 py-3">{formatNumber(row.request_count)}</td>
                <td className="px-4 py-3">{formatNumber(row.success_count)}</td>
                <td className="px-4 py-3">{formatNumber(row.error_count)}</td>
                <td className="px-4 py-3">{formatNumber(row.total_tokens)}</td>
                <td className="px-4 py-3">{formatNumber(row.estimated_count)}</td>
                <td className="px-4 py-3">{formatMoney(row.internal_cost)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </Table>

      <Table title="Events">
        <table className="w-full min-w-[1100px] text-left text-sm">
          <thead className="border-b bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
            <tr>
              <th className="px-4 py-3">Created</th>
              <th className="px-4 py-3">Request</th>
              <th className="px-4 py-3">Status</th>
              <th className="px-4 py-3">Source</th>
              <th className="px-4 py-3">Model</th>
              <th className="px-4 py-3">Provider</th>
              <th className="px-4 py-3">Tokens</th>
              <th className="px-4 py-3">Latency</th>
              <th className="px-4 py-3">Cost</th>
            </tr>
          </thead>
          <tbody>
            {events.map((event) => (
              <tr key={event.id} className="border-b last:border-0">
                <td className="px-4 py-3 whitespace-nowrap">{formatDate(event.created_at)}</td>
                <td className="px-4 py-3 font-mono text-xs">{event.request_id}</td>
                <td className="px-4 py-3">{event.request_status}</td>
                <td className="px-4 py-3">{event.usage_source}</td>
                <td className="px-4 py-3 font-mono text-xs text-slate-600">{event.model_id}</td>
                <td className="px-4 py-3 font-mono text-xs text-slate-600">{event.provider_id}</td>
                <td className="px-4 py-3">{formatNumber(event.total_tokens)}</td>
                <td className="px-4 py-3">{formatNumber(event.latency_ms)} ms</td>
                <td className="px-4 py-3">{formatMoney(event.internal_cost)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </Table>
    </div>
  );
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-lg border border-slate-200 bg-white p-4">
      <div className="text-xs font-medium uppercase text-slate-500">{label}</div>
      <div className="mt-2 text-xl font-semibold">{value}</div>
    </div>
  );
}

function Table({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className="overflow-hidden rounded-lg border border-slate-200 bg-white">
      <div className="border-b border-slate-200 px-4 py-3 text-sm font-semibold">{title}</div>
      <div className="overflow-x-auto">{children}</div>
    </section>
  );
}

function toRfc3339(value: string) {
  return value ? new Date(value).toISOString() : undefined;
}

function validCustomRange(start: string, end: string) {
  return Boolean(start && end && new Date(start).getTime() < new Date(end).getTime());
}

function formatNumber(value: number | string | null | undefined) {
  const numeric = Number(value ?? 0);
  return Number.isFinite(numeric) ? numeric.toLocaleString() : String(value ?? "0");
}

function formatMoney(value: number | string | null | undefined) {
  const numeric = Number(value ?? 0);
  return Number.isFinite(numeric) ? numeric.toLocaleString(undefined, { maximumFractionDigits: 6 }) : String(value ?? "0");
}

function formatDate(value: string) {
  return new Date(value).toLocaleString();
}
