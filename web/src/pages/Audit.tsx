import { useCallback, useEffect, useState } from "react";

import { listAudit, listUsers, type AuditLog, type User } from "../api/client";

const inputClass = "rounded-md border border-slate-300 px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-slate-400";
const controlClass = `${inputClass} h-10 w-full`;
const secondaryButtonClass = "rounded-md border border-slate-300 px-3 py-2 text-sm font-medium hover:bg-slate-50";
const pageSize = 20;

const actionOptions = [
  "budget.create",
  "budget.update",
  "export.cancel",
  "export.create",
  "export.download",
  "key.create",
  "key.disable",
  "key.models.update",
  "key.permissions.update",
  "key.revoke",
  "key.rotate",
  "model.create",
  "model.delete",
  "model.update",
  "price.create",
  "provider.create",
  "provider.update",
  "user.create",
  "user.delete",
  "user.roles.replace",
  "user.update",
];

const targetTypeOptions = ["budget_policy", "export_task", "model", "model_price", "provider", "user", "virtual_key"];

const actionLabels: Record<string, string> = {
  "budget.create": "创建预算",
  "budget.update": "更新预算",
  "export.cancel": "取消导出",
  "export.create": "创建导出",
  "export.download": "下载导出",
  "key.create": "创建 Key",
  "key.disable": "禁用 Key",
  "key.models.update": "更新 Key 模型",
  "key.permissions.update": "更新 Key 权限",
  "key.revoke": "吊销 Key",
  "key.rotate": "轮换 Key",
  "model.create": "创建模型",
  "model.delete": "删除模型",
  "model.update": "更新模型",
  "price.create": "创建价格",
  "provider.create": "创建供应商",
  "provider.update": "更新供应商",
  "user.create": "创建用户",
  "user.delete": "删除用户",
  "user.roles.replace": "替换用户角色",
  "user.update": "更新用户",
};

const targetTypeLabels: Record<string, string> = {
  budget_policy: "预算策略",
  export_task: "导出任务",
  model: "模型",
  model_price: "模型价格",
  provider: "供应商",
  user: "用户",
  virtual_key: "Key",
};

export default function Audit() {
  const [logs, setLogs] = useState<AuditLog[]>([]);
  const [users, setUsers] = useState<User[]>([]);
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
      setError(err instanceof Error ? err.message : "加载审计日志失败");
    }
  }, [action, actorId, endAt, page, startAt, targetType]);

  useEffect(() => {
    const timeout = window.setTimeout(() => {
      void loadAudit();
    }, 0);
    return () => window.clearTimeout(timeout);
  }, [loadAudit]);

  useEffect(() => {
    const timeout = window.setTimeout(async () => {
      try {
        setUsers(await listUsers({ limit: 200 }));
      } catch (err) {
        setError(err instanceof Error ? err.message : "加载操作者失败");
      }
    }, 0);
    return () => window.clearTimeout(timeout);
  }, []);

  return (
    <div className="space-y-5">
      <header className="flex items-center justify-between gap-3">
        <h1 className="text-2xl font-bold">审计日志</h1>
        <button type="button" className={secondaryButtonClass} onClick={() => void loadAudit()}>
          刷新
        </button>
      </header>

      {error && <div className="rounded-md border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">{error}</div>}

      <section className="rounded-lg border border-slate-200 bg-white p-4">
        <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-5">
          <FormField label="操作者">
            <select className={controlClass} value={actorId} onChange={(event) => { setActorId(event.target.value); setPage(0); }}>
              <option value="">全部操作者</option>
              {users.map((user) => (
                <option key={user.id} value={user.id}>{userLabel(user)}</option>
              ))}
            </select>
          </FormField>
          <FormField label="动作">
            <select className={controlClass} value={action} onChange={(event) => { setAction(event.target.value); setPage(0); }}>
              <option value="">全部动作</option>
              {actionOptions.map((option) => (
                <option key={option} value={option}>{actionLabels[option] || option}</option>
              ))}
            </select>
          </FormField>
          <FormField label="目标类型">
            <select className={controlClass} value={targetType} onChange={(event) => { setTargetType(event.target.value); setPage(0); }}>
              <option value="">全部目标类型</option>
              {targetTypeOptions.map((option) => (
                <option key={option} value={option}>{targetTypeLabels[option] || option}</option>
              ))}
            </select>
          </FormField>
          <FormField label="开始时间">
            <input className={controlClass} type="datetime-local" value={startAt} onChange={(event) => { setStartAt(event.target.value); setPage(0); }} />
          </FormField>
          <FormField label="结束时间">
            <input className={controlClass} type="datetime-local" value={endAt} onChange={(event) => { setEndAt(event.target.value); setPage(0); }} />
          </FormField>
        </div>
      </section>

      <section className="overflow-hidden rounded-lg border border-slate-200 bg-white">
        <div className="overflow-x-auto">
          <table className="w-full min-w-[1100px] text-left text-sm">
            <thead className="border-b bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
              <tr>
                <th className="px-4 py-3">创建时间</th>
                <th className="px-4 py-3">操作者</th>
                <th className="px-4 py-3">动作</th>
                <th className="px-4 py-3">目标</th>
                <th className="px-4 py-3">目标 ID</th>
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
            第 {page + 1} 页
          </span>
          <div className="flex gap-2">
            <button type="button" className={secondaryButtonClass} disabled={page === 0} onClick={() => setPage((value) => Math.max(0, value - 1))}>
              上一页
            </button>
            <button type="button" className={secondaryButtonClass} disabled={logs.length < pageSize} onClick={() => setPage((value) => value + 1)}>
              下一页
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

function FormField({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <label className="grid min-w-0 grid-rows-[18px_40px] gap-1 text-sm">
      <span className="truncate text-xs font-medium text-slate-600">{label}</span>
      {children}
    </label>
  );
}

function userLabel(user: User) {
  return `${user.display_name || user.username} (${user.username})`;
}

function formatDate(value: string) {
  return new Date(value).toLocaleString();
}
