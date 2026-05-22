import { useEffect, useMemo, useState } from "react";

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

  const loadAudit = async () => {
    setError("");
    try {
      setLogs(await listAudit());
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load audit logs");
    }
  };

  useEffect(() => {
    void loadAudit();
  }, []);

  const filteredLogs = useMemo(() => {
    const startTime = startAt ? new Date(startAt).getTime() : null;
    const endTime = endAt ? new Date(endAt).getTime() : null;
    return logs.filter((log) => {
      const created = new Date(log.created_at).getTime();
      return (
        includes(log.actor_id, actorId) &&
        includes(log.action, action) &&
        includes(log.target_type, targetType) &&
        (startTime === null || created >= startTime) &&
        (endTime === null || created <= endTime)
      );
    });
  }, [action, actorId, endAt, logs, startAt, targetType]);

  const pageCount = Math.max(1, Math.ceil(filteredLogs.length / pageSize));
  const currentPage = Math.min(page, pageCount - 1);
  const pageLogs = filteredLogs.slice(currentPage * pageSize, currentPage * pageSize + pageSize);

  useEffect(() => {
    setPage(0);
  }, [action, actorId, endAt, startAt, targetType]);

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
          <input className={inputClass} placeholder="Actor ID" value={actorId} onChange={(event) => setActorId(event.target.value)} />
          <input className={inputClass} placeholder="Action" value={action} onChange={(event) => setAction(event.target.value)} />
          <input className={inputClass} placeholder="Target type" value={targetType} onChange={(event) => setTargetType(event.target.value)} />
          <input className={inputClass} type="datetime-local" value={startAt} onChange={(event) => setStartAt(event.target.value)} />
          <input className={inputClass} type="datetime-local" value={endAt} onChange={(event) => setEndAt(event.target.value)} />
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
              {pageLogs.map((log) => (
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
            {filteredLogs.length} logs, page {currentPage + 1} of {pageCount}
          </span>
          <div className="flex gap-2">
            <button type="button" className={secondaryButtonClass} disabled={currentPage === 0} onClick={() => setPage((value) => Math.max(0, value - 1))}>
              Previous
            </button>
            <button type="button" className={secondaryButtonClass} disabled={currentPage >= pageCount - 1} onClick={() => setPage((value) => Math.min(pageCount - 1, value + 1))}>
              Next
            </button>
          </div>
        </div>
      </section>
    </div>
  );
}

function includes(value: string | null | undefined, filter: string) {
  return !filter.trim() || String(value || "").toLowerCase().includes(filter.trim().toLowerCase());
}

function formatDate(value: string) {
  return new Date(value).toLocaleString();
}
