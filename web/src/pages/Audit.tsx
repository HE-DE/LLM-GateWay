import { useCallback, useEffect, useState } from "react";

import { listAudit, type AuditLog } from "../api/client";

const inputClass = "rounded-md border border-slate-300 px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-slate-400";
const secondaryButtonClass = "rounded-md border border-slate-300 px-3 py-2 text-sm font-medium hover:bg-slate-50";
const pageSize = 20;

export default function Audit() {
  const [logs, setLogs] = useState<AuditLog[]>([]);
  const [actorId, setActorId] = useState("");
  const [action, setAction] = useState("");
  const [targetType, setTargetType] = useState("");
  const [startAt, setStartAt] = useState("");
  const [endAt, setEndAt] = useState("");
  const [page, setPage] = useState(0);
  const [error, setError] = useState("");

  const loadAudit = useCallback(async () => {
    setError("");
    try {
      setLogs(
        await listAudit({
          actor_id: actorId.trim() || undefined,
          action: action.trim() || undefined,
          target_type: targetType.trim() || undefined,
          start_at: toApiDateTime(startAt),
          end_at: toApiDateTime(endAt),
          limit: pageSize,
          offset: page * pageSize,
        }),
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load audit logs");
    }
  }, [action, actorId, endAt, page, startAt, targetType]);

  useEffect(() => {
    const timeout = window.setTimeout(() => {
      void loadAudit();
    }, 0);
    return () => window.clearTimeout(timeout);
  }, [loadAudit]);

  return (
    <div className="space-y-5">
      <header className="flex items-center justify-between gap-3">
        <h1 className="text-2xl font-bold">Audit</h1>
        <button type="button" className={secondaryButtonClass} onClick={() => void loadAudit()}>
          Refresh
        </button>
      </header>

      {error && <div className="rounded-md border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">{error}</div>}

      <section className="rounded-lg border border-slate-200 bg-white p-4">
        <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-5">
          <input className={inputClass} placeholder="Actor ID" value={actorId} onChange={(event) => { setActorId(event.target.value); setPage(0); }} />
          <input className={inputClass} placeholder="Action" value={action} onChange={(event) => { setAction(event.target.value); setPage(0); }} />
          <input className={inputClass} placeholder="Target type" value={targetType} onChange={(event) => { setTargetType(event.target.value); setPage(0); }} />
          <input className={inputClass} type="datetime-local" value={startAt} onChange={(event) => { setStartAt(event.target.value); setPage(0); }} />
          <input className={inputClass} type="datetime-local" value={endAt} onChange={(event) => { setEndAt(event.target.value); setPage(0); }} />
        </div>
      </section>

      <section className="overflow-hidden rounded-lg border border-slate-200 bg-white">
        <div className="overflow-x-auto">
          <table className="w-full min-w-[1100px] text-left text-sm">
            <thead className="border-b bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
              <tr>
                <th className="px-4 py-3">Created</th>
                <th className="px-4 py-3">Actor</th>
                <th className="px-4 py-3">Action</th>
                <th className="px-4 py-3">Target</th>
                <th className="px-4 py-3">Target ID</th>
                <th className="px-4 py-3">IP</th>
              </tr>
            </thead>
            <tbody>
              {logs.map((log) => (
                <tr key={log.id} className="border-b last:border-0">
                  <td className="px-4 py-3 whitespace-nowrap">{formatDate(log.created_at)}</td>
                  <td className="px-4 py-3 font-mono text-xs">{log.actor_id || ""}</td>
                  <td className="px-4 py-3 font-medium">{log.action}</td>
                  <td className="px-4 py-3">{log.target_type}</td>
                  <td className="px-4 py-3 font-mono text-xs">{log.target_id || ""}</td>
                  <td className="px-4 py-3">{log.ip_address || ""}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <div className="flex items-center justify-between border-t border-slate-200 px-4 py-3 text-sm">
          <span className="text-slate-600">
            Page {page + 1}
          </span>
          <div className="flex gap-2">
            <button type="button" className={secondaryButtonClass} disabled={page === 0} onClick={() => setPage((value) => Math.max(0, value - 1))}>
              Previous
            </button>
            <button type="button" className={secondaryButtonClass} disabled={logs.length < pageSize} onClick={() => setPage((value) => value + 1)}>
              Next
            </button>
          </div>
        </div>
      </section>
    </div>
  );
}

function toApiDateTime(value: string) {
  return value ? new Date(value).toISOString() : undefined;
}

function formatDate(value: string) {
  return new Date(value).toLocaleString();
}
