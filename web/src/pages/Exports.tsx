import { useCallback, useEffect, useState } from "react";

import {
  cancelExport,
  createExport,
  downloadExport,
  listExports,
  listKeys,
  listModels,
  listProviders,
  listUsers,
  type CreateExportRequest,
  type ExportTask,
  type Model,
  type Provider,
  type User,
  type VirtualKey,
} from "../api/client";
import ConfirmDialog from "../components/ConfirmDialog";

type Preset = "today" | "7d" | "15d" | "month" | "year" | "custom";
type ExportType = CreateExportRequest["type"];

const presetOptions: Preset[] = ["today", "7d", "15d", "month", "year", "custom"];
const exportTypes: ExportType[] = ["usage_summary", "usage_events", "budget_report"];
const statusOptions = ["", "success", "error", "interrupted", "timeout", "rejected"];
const usageSourceOptions = ["", "upstream", "estimated", "manual"];
const presetLabels: Record<Preset, string> = {
  today: "今天",
  "7d": "近 7 天",
  "15d": "近 15 天",
  month: "本月",
  year: "本年",
  custom: "自定义",
};
const exportTypeLabels: Record<ExportType, string> = {
  usage_summary: "用量汇总",
  usage_events: "用量事件",
  budget_report: "预算报表",
};
const requestStatusLabels: Record<string, string> = {
  success: "成功",
  error: "错误",
  interrupted: "中断",
  timeout: "超时",
  rejected: "已拒绝",
};
const usageSourceLabels: Record<string, string> = {
  upstream: "上游返回",
  estimated: "估算",
  manual: "手工修正",
};
const taskStatusLabels: Record<string, string> = {
  pending: "等待",
  running: "运行中",
  success: "成功",
  failed: "失败",
  cancelled: "已取消",
};
const inputClass = "rounded-md border border-slate-300 px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-slate-400";
const controlClass = `${inputClass} h-10 w-full disabled:cursor-not-allowed disabled:bg-slate-100 disabled:text-slate-400`;
const buttonClass = "h-10 w-full rounded-md bg-slate-900 px-3 py-2 text-sm font-medium text-white hover:bg-slate-800 disabled:cursor-not-allowed disabled:bg-slate-400";
const secondaryButtonClass = "rounded-md border border-slate-300 px-3 py-2 text-sm font-medium hover:bg-slate-50";

export default function Exports() {
  const [tasks, setTasks] = useState<ExportTask[]>([]);
  const [users, setUsers] = useState<User[]>([]);
  const [keys, setKeys] = useState<VirtualKey[]>([]);
  const [providers, setProviders] = useState<Provider[]>([]);
  const [models, setModels] = useState<Model[]>([]);
  const [type, setType] = useState<ExportType>("usage_summary");
  const [preset, setPreset] = useState<Preset>("7d");
  const [startAt, setStartAt] = useState("");
  const [endAt, setEndAt] = useState("");
  const [userId, setUserId] = useState("");
  const [keyId, setKeyId] = useState("");
  const [providerId, setProviderId] = useState("");
  const [modelId, setModelId] = useState("");
  const [status, setStatus] = useState("");
  const [usageSource, setUsageSource] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [cancelTarget, setCancelTarget] = useState<ExportTask | null>(null);

  const loadExports = useCallback(async () => {
    setError("");
    try {
      setTasks(await listExports({ limit: 50 }));
    } catch (err) {
      setError(err instanceof Error ? err.message : "加载导出任务失败");
    }
  }, []);

  useEffect(() => {
    const timeout = window.setTimeout(() => {
      void loadExports();
    }, 0);
    return () => window.clearTimeout(timeout);
  }, [loadExports]);

  useEffect(() => {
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
  }, []);

  const createTask = async (event: React.FormEvent) => {
    event.preventDefault();
    setError("");
    if (preset === "custom" && (!startAt || !endAt)) {
      setError("自定义范围需要开始和结束时间。");
      return;
    }
    if (preset === "custom" && !validCustomRange(startAt, endAt)) {
      setError("自定义范围需要开始时间早于结束时间。");
      return;
    }

    const body: CreateExportRequest = {
      type,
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

    setLoading(true);
    try {
      await createExport(body);
      await loadExports();
    } catch (err) {
      setError(err instanceof Error ? err.message : "创建导出任务失败");
    } finally {
      setLoading(false);
    }
  };

  const confirmCancel = async () => {
    if (!cancelTarget) {
      return;
    }
    setError("");
    try {
      await cancelExport(cancelTarget.id);
      setCancelTarget(null);
      await loadExports();
    } catch (err) {
      setError(err instanceof Error ? err.message : "取消导出任务失败");
      setCancelTarget(null);
    }
  };

  const downloadTask = async (task: ExportTask) => {
    setError("");
    try {
      const blob = await downloadExport(task.id);
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = `export-${task.id}.csv`;
      document.body.appendChild(link);
      link.click();
      link.remove();
      URL.revokeObjectURL(url);
    } catch (err) {
      setError(err instanceof Error ? err.message : "下载导出文件失败");
    }
  };

  return (
    <div className="space-y-5">
      <header className="flex items-center justify-between gap-3">
        <h1 className="text-2xl font-bold">导出任务</h1>
        <button type="button" className={secondaryButtonClass} onClick={() => void loadExports()}>
          刷新
        </button>
      </header>

      {error && <div className="rounded-md border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">{error}</div>}

      <section className="rounded-lg border border-slate-200 bg-white p-4">
        <form className="grid gap-3 md:grid-cols-2 xl:grid-cols-6" onSubmit={createTask}>
          <FormField label="导出类型">
            <select className={controlClass} value={type} onChange={(event) => setType(event.target.value as ExportType)}>
              {exportTypes.map((option) => (
                <option key={option} value={option}>
                  {exportTypeLabels[option]}
                </option>
              ))}
            </select>
          </FormField>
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
          <FormField label="用户">
            <select className={controlClass} value={userId} onChange={(event) => setUserId(event.target.value)}>
              <option value="">全部用户</option>
              {users.map((user) => (
                <option key={user.id} value={user.id}>{userLabel(user)}</option>
              ))}
            </select>
          </FormField>
          <FormField label="Key">
            <select className={controlClass} value={keyId} onChange={(event) => setKeyId(event.target.value)}>
              <option value="">全部 Key</option>
              {keys.map((key) => (
                <option key={key.id} value={key.id}>{keyLabel(key)}</option>
              ))}
            </select>
          </FormField>
          <FormField label="供应商">
            <select className={controlClass} value={providerId} onChange={(event) => setProviderId(event.target.value)}>
              <option value="">全部供应商</option>
              {providers.map((provider) => (
                <option key={provider.id} value={provider.id}>{providerLabel(provider)}</option>
              ))}
            </select>
          </FormField>
          <FormField label="模型">
            <select className={controlClass} value={modelId} onChange={(event) => setModelId(event.target.value)}>
              <option value="">全部模型</option>
              {models.map((model) => (
                <option key={model.id} value={model.id}>{modelLabel(model)}</option>
              ))}
            </select>
          </FormField>
          <FormField label="请求状态">
            <select className={controlClass} value={status} onChange={(event) => setStatus(event.target.value)}>
              {statusOptions.map((option) => (
                <option key={option || "all"} value={option}>
                  {option ? requestStatusLabels[option] || option : "全部状态"}
                </option>
              ))}
            </select>
          </FormField>
          <FormField label="用量来源">
            <select className={controlClass} value={usageSource} onChange={(event) => setUsageSource(event.target.value)}>
              {usageSourceOptions.map((option) => (
                <option key={option || "all"} value={option}>
                  {option ? usageSourceLabels[option] || option : "全部来源"}
                </option>
              ))}
            </select>
          </FormField>
          <FormField label="操作">
            <button type="submit" className={buttonClass} disabled={loading}>
              {loading ? "创建中..." : "创建导出"}
            </button>
          </FormField>
        </form>
      </section>

      <section className="overflow-hidden rounded-lg border border-slate-200 bg-white">
        <div className="overflow-x-auto">
          <table className="w-full min-w-[1100px] text-left text-sm">
            <thead className="border-b bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
              <tr>
                <th className="px-4 py-3">创建时间</th>
                <th className="px-4 py-3">类型</th>
                <th className="px-4 py-3">范围</th>
                <th className="px-4 py-3">状态</th>
                <th className="px-4 py-3">行数</th>
                <th className="px-4 py-3">大小</th>
                <th className="px-4 py-3">错误</th>
                <th className="px-4 py-3 text-right">操作</th>
              </tr>
            </thead>
            <tbody>
              {tasks.map((task) => {
                const params = task.params || {};
                const canCancel = task.status === "pending" || task.status === "running";
                return (
                  <tr key={task.id} className="border-b last:border-0">
                    <td className="px-4 py-3 whitespace-nowrap">{formatDate(task.created_at)}</td>
                    <td className="px-4 py-3">{exportTypeLabel(params.type)}</td>
                    <td className="px-4 py-3">{rangeLabel(params)}</td>
                    <td className="px-4 py-3">
                      <span className={statusClass(task.status)}>{taskStatusLabels[task.status] || task.status}</span>
                    </td>
                    <td className="px-4 py-3">{formatNumber(task.record_count)}</td>
                    <td className="px-4 py-3">{formatBytes(task.file_size_bytes)}</td>
                    <td className="px-4 py-3 max-w-64 truncate text-red-700">{task.error_message || ""}</td>
                    <td className="px-4 py-3">
                      <div className="flex justify-end gap-2">
                        {task.status === "success" && (
                          <button type="button" className={secondaryButtonClass} onClick={() => void downloadTask(task)}>
                            下载
                          </button>
                        )}
                        {canCancel && (
                          <button type="button" className="rounded-md border border-red-300 px-3 py-2 text-sm font-medium text-red-700 hover:bg-red-50" onClick={() => setCancelTarget(task)}>
                            取消
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </section>

      <ConfirmDialog
        open={cancelTarget !== null}
        title="取消导出"
        message="确认取消该导出任务？运行中的任务可能不会生成文件。"
        confirmLabel="取消导出"
        variant="danger"
        onConfirm={() => void confirmCancel()}
        onCancel={() => setCancelTarget(null)}
      />
    </div>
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

function rangeLabel(params: Record<string, unknown>) {
  if (params.preset !== "custom") {
    const preset = String(params.preset || "") as Preset;
    return presetLabels[preset] || preset;
  }
  return `${shortDate(params.start_at)} 至 ${shortDate(params.end_at)}`;
}

function shortDate(value: unknown) {
  return typeof value === "string" ? new Date(value).toLocaleString() : "";
}

function exportTypeLabel(value: unknown) {
  const type = String(value || "") as ExportType;
  return exportTypeLabels[type] || type;
}

function statusClass(status: string) {
  if (status === "success") {
    return "font-medium text-emerald-700";
  }
  if (status === "failed") {
    return "font-medium text-red-700";
  }
  if (status === "cancelled") {
    return "font-medium text-slate-500";
  }
  return "font-medium text-amber-700";
}

function formatNumber(value: number | null | undefined) {
  return Number(value || 0).toLocaleString();
}

function formatBytes(value: number | null | undefined) {
  if (!value) {
    return "0 B";
  }
  if (value < 1024) {
    return `${value} B`;
  }
  if (value < 1024 * 1024) {
    return `${(value / 1024).toFixed(1)} KB`;
  }
  return `${(value / 1024 / 1024).toFixed(1)} MB`;
}

function formatDate(value: string) {
  return new Date(value).toLocaleString();
}
