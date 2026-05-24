import { useEffect, useMemo, useState } from "react";

import {
  getUsageBreakdown,
  getUsageDaily,
  getUsageEvents,
  getUsageSummary,
  listKeys,
  listModels,
  listProviders,
  listUsers,
  type Model,
  type Provider,
  type UsageBreakdown,
  type UsageDaily,
  type UsageEvent,
  type UsageFilters,
  type UsageTotals,
  type User,
  type VirtualKey,
} from "../api/client";
import { getSession, isAdminSession } from "../auth";

type Preset = "today" | "7d" | "15d" | "month" | "year" | "custom";
type FilterOption = { value: string; label: string };

const presetOptions: Preset[] = ["today", "7d", "15d", "month", "year", "custom"];
const groupOptions = ["model", "provider", "user", "key", "status"];
const statusOptions = ["", "success", "error", "interrupted", "timeout", "rejected"];
const usageSourceOptions = ["", "upstream", "estimated", "manual"];
const inputClass = "rounded-2xl border border-slate-200 bg-slate-50 px-3 py-2 text-sm outline-none transition focus:border-emerald-400 focus:bg-white focus:ring-2 focus:ring-emerald-100";
const controlClass = `${inputClass} h-10 w-full disabled:cursor-not-allowed disabled:bg-slate-100 disabled:text-slate-400`;
const buttonClass = "rounded-2xl bg-emerald-500 px-4 py-2 text-sm font-semibold text-white transition hover:bg-emerald-600";
const presetLabels: Record<Preset, string> = {
  today: "今天",
  "7d": "近 7 天",
  "15d": "近 15 天",
  month: "本月",
  year: "本年",
  custom: "自定义",
};
const groupLabels: Record<string, string> = {
  model: "按模型",
  provider: "按供应商",
  user: "按用户",
  key: "按 Key",
  status: "按状态",
};
const statusLabels: Record<string, string> = {
  success: "成功",
  error: "错误",
  interrupted: "中断",
  timeout: "超时",
  rejected: "已拒绝",
};
const sourceLabels: Record<string, string> = {
  upstream: "上游返回",
  estimated: "估算",
  manual: "手工修正",
};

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
  const isAdmin = isAdminSession(getSession());
  const [users, setUsers] = useState<User[]>([]);
  const [keys, setKeys] = useState<VirtualKey[]>([]);
  const [providers, setProviders] = useState<Provider[]>([]);
  const [models, setModels] = useState<Model[]>([]);
  const [visibleKeys, setVisibleKeys] = useState<FilterOption[]>([]);
  const [visibleProviders, setVisibleProviders] = useState<FilterOption[]>([]);
  const [visibleModels, setVisibleModels] = useState<FilterOption[]>([]);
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
      user_id: isAdmin ? userId.trim() || undefined : undefined,
      key_id: keyId.trim() || undefined,
      provider_id: providerId.trim() || undefined,
      model_id: modelId.trim() || undefined,
      status: status || undefined,
      usage_source: usageSource || undefined,
    };
  }, [endAt, isAdmin, keyId, modelId, preset, providerId, startAt, status, usageSource, userId]);

  const optionFilters = useMemo<UsageFilters | null>(() => {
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
      status: status || undefined,
      usage_source: usageSource || undefined,
    };
  }, [endAt, preset, startAt, status, usageSource]);

  const userOptions = useMemo<FilterOption[]>(() => users.map((user) => ({ value: user.id, label: userLabel(user) })), [users]);
  const keyOptions = useMemo<FilterOption[]>(() => {
    if (!isAdmin) {
      return visibleKeys;
    }
    return keys.map((key) => ({ value: key.id, label: keyLabel(key) }));
  }, [isAdmin, keys, visibleKeys]);
  const providerOptions = useMemo<FilterOption[]>(() => {
    if (!isAdmin) {
      return visibleProviders;
    }
    return providers.map((provider) => ({ value: provider.id, label: providerLabel(provider) }));
  }, [isAdmin, providers, visibleProviders]);
  const modelOptions = useMemo<FilterOption[]>(() => {
    if (!isAdmin) {
      return visibleModels;
    }
    return models.map((model) => ({ value: model.id, label: modelLabel(model) }));
  }, [isAdmin, models, visibleModels]);

  useEffect(() => {
    let cancelled = false;
    const timeout = window.setTimeout(() => {
      if (!filters) {
        setError("自定义时间范围需要开始时间早于结束时间。");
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
            setError(err instanceof Error ? err.message : "加载用量失败");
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

  useEffect(() => {
    if (!isAdmin) {
      return;
    }
    const timeout = window.setTimeout(async () => {
      try {
        const [loadedUsers, loadedKeys, loadedProviders, loadedModels] = await Promise.all([
          listUsers({ limit: 200 }),
          listKeys(),
          listProviders(),
          listModels("all"),
        ]);
        setUsers(loadedUsers);
        setKeys(loadedKeys);
        setProviders(loadedProviders);
        setModels(loadedModels);
      } catch (err) {
        setError(err instanceof Error ? err.message : "加载筛选项失败");
      }
    }, 0);
    return () => window.clearTimeout(timeout);
  }, [isAdmin]);

  useEffect(() => {
    if (isAdmin || !optionFilters) {
      return;
    }
    let cancelled = false;
    const timeout = window.setTimeout(async () => {
      try {
        const [keyRows, providerRows, modelRows] = await Promise.all([
          getUsageBreakdown({ ...optionFilters, group_by: "key", limit: 200 }),
          getUsageBreakdown({ ...optionFilters, group_by: "provider", limit: 200 }),
          getUsageBreakdown({ ...optionFilters, group_by: "model", limit: 200 }),
        ]);
        if (!cancelled) {
          setVisibleKeys(breakdownOptions(keyRows));
          setVisibleProviders(breakdownOptions(providerRows));
          setVisibleModels(breakdownOptions(modelRows));
        }
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : "加载筛选项失败");
        }
      }
    }, 0);
    return () => {
      cancelled = true;
      window.clearTimeout(timeout);
    };
  }, [isAdmin, optionFilters]);

  return (
    <div className="space-y-5">
      <header className="rounded-[28px] bg-white p-5 shadow-sm">
        <div className="flex flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
          <div>
            <div className="text-sm font-medium text-emerald-600">{isAdmin ? "全局用量" : "我的用量"}</div>
            <h1 className="mt-1 text-2xl font-bold">API 日志</h1>
            <p className="mt-2 text-sm text-slate-500">
              {isAdmin ? "按用户、Key、供应商、模型和状态筛选网关调用记录。" : "查看当前账号的调用汇总和最近 API 日志。"}
            </p>
          </div>
          <button type="button" className={buttonClass} onClick={() => setRefreshKey((value) => value + 1)}>
            刷新
          </button>
        </div>
      </header>

      {error && <div className="rounded-md border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">{error}</div>}

      <section className="rounded-[28px] bg-white p-5 shadow-sm">
        <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-6">
          <FormField label="时间范围">
            <select className={controlClass} value={preset} onChange={(event) => setPreset(event.target.value as Preset)}>
              {presetOptions.map((option) => (
                <option key={option} value={option}>
                  {presetLabels[option]}
                </option>
              ))}
            </select>
          </FormField>
          <FormField label="开始时间" hint={preset !== "custom" ? "选择自定义后可填写" : ""}>
            <input className={controlClass} type="datetime-local" value={startAt} onChange={(event) => setStartAt(event.target.value)} disabled={preset !== "custom"} />
          </FormField>
          <FormField label="结束时间" hint={preset !== "custom" ? "选择自定义后可填写" : ""}>
            <input className={controlClass} type="datetime-local" value={endAt} onChange={(event) => setEndAt(event.target.value)} disabled={preset !== "custom"} />
          </FormField>
          {isAdmin && (
            <FormField label="用户">
              <select className={controlClass} value={userId} onChange={(event) => setUserId(event.target.value)}>
                <option value="">全部用户</option>
                {userOptions.map((option) => (
                  <option key={option.value} value={option.value}>{option.label}</option>
                ))}
              </select>
            </FormField>
          )}
          <FormField label="Key">
            <select className={controlClass} value={keyId} onChange={(event) => setKeyId(event.target.value)}>
              <option value="">全部 Key</option>
              {keyOptions.map((option) => (
                <option key={option.value} value={option.value}>{option.label}</option>
              ))}
            </select>
          </FormField>
          <FormField label="供应商">
            <select className={controlClass} value={providerId} onChange={(event) => setProviderId(event.target.value)}>
              <option value="">全部供应商</option>
              {providerOptions.map((option) => (
                <option key={option.value} value={option.value}>{option.label}</option>
              ))}
            </select>
          </FormField>
          <FormField label="模型">
            <select className={controlClass} value={modelId} onChange={(event) => setModelId(event.target.value)}>
              <option value="">全部模型</option>
              {modelOptions.map((option) => (
                <option key={option.value} value={option.value}>{option.label}</option>
              ))}
            </select>
          </FormField>
          <FormField label="请求状态">
            <select className={controlClass} value={status} onChange={(event) => setStatus(event.target.value)}>
              {statusOptions.map((option) => (
                <option key={option || "all"} value={option}>
                  {option ? statusLabels[option] || option : "全部状态"}
                </option>
              ))}
            </select>
          </FormField>
          <FormField label="用量来源">
            <select className={controlClass} value={usageSource} onChange={(event) => setUsageSource(event.target.value)}>
              {usageSourceOptions.map((option) => (
                <option key={option || "all"} value={option}>
                  {option ? sourceLabels[option] || option : "全部来源"}
                </option>
              ))}
            </select>
          </FormField>
          <FormField label="拆分维度">
            <select className={controlClass} value={groupBy} onChange={(event) => setGroupBy(event.target.value)}>
              {groupOptions.map((option) => (
                <option key={option} value={option}>
                  {groupLabels[option] || option}
                </option>
              ))}
            </select>
          </FormField>
          <FormField label="说明">
            <div className="flex h-10 items-center rounded-2xl bg-slate-50 px-3 text-sm text-slate-500">{loading ? "正在加载用量数据..." : "展示最新 50 条拆分和事件记录。"}</div>
          </FormField>
        </div>
      </section>

      <section className="grid gap-4 md:grid-cols-4">
        <Stat label="请求数" value={formatNumber(summary.request_count)} />
        <Stat label="成功 / 错误" value={`${formatNumber(summary.success_count)} / ${formatNumber(summary.error_count)}`} />
        <Stat label="Token 总量" value={formatNumber(summary.total_tokens)} />
        <Stat label="内部成本" value={formatMoney(summary.internal_cost)} />
      </section>

      <Table title="每日趋势">
        <table className="w-full min-w-[900px] text-left text-sm">
          <thead className="border-b bg-slate-50 text-xs text-slate-500">
            <tr>
              <th className="px-4 py-3">日期</th>
              <th className="px-4 py-3">请求</th>
              <th className="px-4 py-3">成功</th>
              <th className="px-4 py-3">错误</th>
              <th className="px-4 py-3">输入</th>
              <th className="px-4 py-3">输出</th>
              <th className="px-4 py-3">总量</th>
              <th className="px-4 py-3">成本</th>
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

      <Table title="维度拆分">
        <table className="w-full min-w-[900px] text-left text-sm">
          <thead className="border-b bg-slate-50 text-xs text-slate-500">
            <tr>
              <th className="px-4 py-3">分组</th>
              <th className="px-4 py-3">ID</th>
              <th className="px-4 py-3">请求</th>
              <th className="px-4 py-3">成功</th>
              <th className="px-4 py-3">错误</th>
              <th className="px-4 py-3">Token</th>
              <th className="px-4 py-3">估算</th>
              <th className="px-4 py-3">成本</th>
            </tr>
          </thead>
          <tbody>
            {breakdown.map((row) => (
              <tr key={`${row.group_id}-${row.group_name}`} className="border-b last:border-0">
                <td className="px-4 py-3 font-medium">{row.group_name || "未知"}</td>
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

      <Table title="最近事件">
        <table className="w-full min-w-[1100px] text-left text-sm">
          <thead className="border-b bg-slate-50 text-xs text-slate-500">
            <tr>
              <th className="px-4 py-3">时间</th>
              <th className="px-4 py-3">请求</th>
              <th className="px-4 py-3">状态</th>
              <th className="px-4 py-3">来源</th>
              <th className="px-4 py-3">模型</th>
              <th className="px-4 py-3">供应商</th>
              <th className="px-4 py-3">Token</th>
              <th className="px-4 py-3">延迟</th>
              <th className="px-4 py-3">成本</th>
            </tr>
          </thead>
          <tbody>
            {events.map((event) => (
              <tr key={event.id} className="border-b last:border-0">
                <td className="px-4 py-3 whitespace-nowrap">{formatDate(event.created_at)}</td>
                <td className="px-4 py-3 font-mono text-xs">{event.request_id}</td>
                <td className="px-4 py-3">{statusLabels[event.request_status] || event.request_status}</td>
                <td className="px-4 py-3">{sourceLabels[event.usage_source] || event.usage_source}</td>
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
    <div className="rounded-[28px] bg-white p-5 shadow-sm">
      <div className="text-xs font-medium text-slate-500">{label}</div>
      <div className="mt-2 text-2xl font-bold text-slate-950">{value}</div>
    </div>
  );
}

function Table({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className="overflow-hidden rounded-[28px] bg-white shadow-sm">
      <div className="border-b border-slate-100 px-5 py-4 text-sm font-semibold">{title}</div>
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

function FormField({ label, hint, children }: { label: string; hint?: string; children: React.ReactNode }) {
  return (
    <label className="grid min-w-0 grid-rows-[18px_40px_18px] gap-1 text-sm">
      <span className="truncate text-xs font-medium text-slate-600">{label}</span>
      {children}
      <span className="truncate text-xs text-slate-500">{hint || ""}</span>
    </label>
  );
}

function userLabel(user: User) {
  return `${user.display_name || user.username} (${user.username})`;
}

function keyLabel(key: VirtualKey) {
  return `${key.name} (${key.masked_key})`;
}

function providerLabel(provider: Provider) {
  return `${provider.name} (${provider.provider_type})`;
}

function modelLabel(model: Model) {
  return model.platform_name;
}

function breakdownOptions(rows: UsageBreakdown[]): FilterOption[] {
  return rows
    .filter((row) => row.group_id)
    .map((row) => ({ value: row.group_id, label: row.group_name || row.group_id }));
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
