import { useCallback, useEffect, useState } from "react";

import {
  cancelExport,
  createExport,
  downloadExport,
  listExports,
  type CreateExportRequest,
  type ExportTask,
} from "../api/client";
import ConfirmDialog from "../components/ConfirmDialog";

type Preset = "today" | "7d" | "15d" | "month" | "year" | "custom";
type ExportType = CreateExportRequest["type"];

const presetOptions: Preset[] = ["today", "7d", "15d", "month", "year", "custom"];
const exportTypes: ExportType[] = ["usage_summary", "usage_events", "budget_report"];
const statusOptions = ["", "success", "error", "interrupted", "timeout", "rejected"];
const usageSourceOptions = ["", "upstream", "estimated", "manual"];
const inputClass = "rounded-md border border-slate-300 px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-slate-400";
const buttonClass = "rounded-md bg-slate-900 px-3 py-2 text-sm font-medium text-white hover:bg-slate-800";
const secondaryButtonClass = "rounded-md border border-slate-300 px-3 py-2 text-sm font-medium hover:bg-slate-50";

export default function Exports() {
  const [tasks, setTasks] = useState<ExportTask[]>([]);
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
      setError(err instanceof Error ? err.message : "Failed to load exports");
    }
  }, []);

  useEffect(() => {
    const timeout = window.setTimeout(() => {
      void loadExports();
    }, 0);
    return () => window.clearTimeout(timeout);
  }, [loadExports]);

  const createTask = async (event: React.FormEvent) => {
    event.preventDefault();
    setError("");
    if (preset === "custom" && (!startAt || !endAt)) {
      setError("Custom range requires both start and end.");
      return;
    }
    if (preset === "custom" && !validCustomRange(startAt, endAt)) {
      setError("Custom range requires start before end.");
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
      setError(err instanceof Error ? err.message : "Failed to create export");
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
      setError(err instanceof Error ? err.message : "Failed to cancel export");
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
      setError(err instanceof Error ? err.message : "Failed to download export");
    }
  };

  return (
    <div className="space-y-5">
      <header className="flex items-center justify-between gap-3">
        <h1 className="text-2xl font-bold">Exports</h1>
        <button type="button" className={secondaryButtonClass} onClick={() => void loadExports()}>
          Refresh
        </button>
      </header>

      {error && <div className="rounded-md border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">{error}</div>}

      <section className="rounded-lg border border-slate-200 bg-white p-4">
        <form className="grid gap-3 md:grid-cols-2 xl:grid-cols-6" onSubmit={createTask}>
          <select className={inputClass} value={type} onChange={(event) => setType(event.target.value as ExportType)}>
            {exportTypes.map((option) => (
              <option key={option} value={option}>
                {option}
              </option>
            ))}
          </select>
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
          <div className="flex gap-2 xl:col-span-2">
            <button type="submit" className={buttonClass} disabled={loading}>
              {loading ? "Creating..." : "Create export"}
            </button>
          </div>
        </form>
      </section>

      <section className="overflow-hidden rounded-lg border border-slate-200 bg-white">
        <div className="overflow-x-auto">
          <table className="w-full min-w-[1100px] text-left text-sm">
            <thead className="border-b bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
              <tr>
                <th className="px-4 py-3">Created</th>
                <th className="px-4 py-3">Type</th>
                <th className="px-4 py-3">Range</th>
                <th className="px-4 py-3">Status</th>
                <th className="px-4 py-3">Rows</th>
                <th className="px-4 py-3">Size</th>
                <th className="px-4 py-3">Error</th>
                <th className="px-4 py-3 text-right">Actions</th>
              </tr>
            </thead>
            <tbody>
              {tasks.map((task) => {
                const params = task.params || {};
                const canCancel = task.status === "pending" || task.status === "running";
                return (
                  <tr key={task.id} className="border-b last:border-0">
                    <td className="px-4 py-3 whitespace-nowrap">{formatDate(task.created_at)}</td>
                    <td className="px-4 py-3">{String(params.type || "")}</td>
                    <td className="px-4 py-3">{rangeLabel(params)}</td>
                    <td className="px-4 py-3">
                      <span className={statusClass(task.status)}>{task.status}</span>
                    </td>
                    <td className="px-4 py-3">{formatNumber(task.record_count)}</td>
                    <td className="px-4 py-3">{formatBytes(task.file_size_bytes)}</td>
                    <td className="px-4 py-3 max-w-64 truncate text-red-700">{task.error_message || ""}</td>
                    <td className="px-4 py-3">
                      <div className="flex justify-end gap-2">
                        {task.status === "success" && (
                          <button type="button" className={secondaryButtonClass} onClick={() => void downloadTask(task)}>
                            Download
                          </button>
                        )}
                        {canCancel && (
                          <button type="button" className="rounded-md border border-red-300 px-3 py-2 text-sm font-medium text-red-700 hover:bg-red-50" onClick={() => setCancelTarget(task)}>
                            Cancel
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
        title="Cancel export"
        message="Cancel this export task? Running work may stop before a file is produced."
        confirmLabel="Cancel export"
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

function rangeLabel(params: Record<string, unknown>) {
  if (params.preset !== "custom") {
    return String(params.preset || "");
  }
  return `${shortDate(params.start_at)} to ${shortDate(params.end_at)}`;
}

function shortDate(value: unknown) {
  return typeof value === "string" ? new Date(value).toLocaleString() : "";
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
