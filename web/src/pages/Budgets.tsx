import { useCallback, useEffect, useState } from "react";

import ConfirmDialog from "../components/ConfirmDialog";
import {
  createBudget,
  listBudgets,
  listKeys,
  listModels,
  listUsers,
  updateBudget,
  type Budget,
  type BudgetRequest,
  type Model,
  type User,
  type VirtualKey,
} from "../api/client";

const defaults: BudgetRequest = {
  name: "",
  target_type: "global",
  target_id: "",
  budget_type: "daily",
  limit_currency: "",
  limit_tokens: null,
  action_on_exceed: "block",
  is_active: true,
};

const inputClass = "rounded-md border border-slate-300 px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-slate-400";
const buttonClass = "rounded-md bg-slate-900 px-3 py-2 text-sm font-medium text-white hover:bg-slate-800";
const secondaryButtonClass = "rounded-md border border-slate-300 px-3 py-2 text-sm font-medium hover:bg-slate-50";

export default function Budgets() {
  const [budgets, setBudgets] = useState<Budget[]>([]);
  const [users, setUsers] = useState<User[]>([]);
  const [keys, setKeys] = useState<VirtualKey[]>([]);
  const [models, setModels] = useState<Model[]>([]);
  const [error, setError] = useState("");
  const [form, setForm] = useState<BudgetRequest>(defaults);
  const [filter, setFilter] = useState({ target_type: "", target_id: "", is_active: "" });
  const [toggleTarget, setToggleTarget] = useState<Budget | null>(null);

  const loadBudgets = useCallback(async () => {
    setError("");
    try {
      setBudgets(await listBudgets({
        target_type: filter.target_type,
        target_id: filter.target_id,
        is_active: filter.is_active === "" ? undefined : filter.is_active === "true",
      }));
    } catch (err) {
      setError(err instanceof Error ? err.message : "加载预算失败");
    }
  }, [filter.is_active, filter.target_id, filter.target_type]);

  useEffect(() => {
    const timeout = window.setTimeout(() => {
      void loadBudgets();
    }, 0);
    return () => window.clearTimeout(timeout);
  }, [loadBudgets]);

  useEffect(() => {
    const timeout = window.setTimeout(async () => {
      try {
        const [loadedUsers, loadedKeys, loadedModels] = await Promise.all([
          listUsers({ limit: 200 }),
          listKeys(),
          listModels("all"),
        ]);
        setUsers(loadedUsers);
        setKeys(loadedKeys);
        setModels(loadedModels);
      } catch (err) {
        setError(err instanceof Error ? err.message : "加载预算目标失败");
      }
    }, 0);
    return () => window.clearTimeout(timeout);
  }, []);

  const saveBudget = async (event: React.FormEvent) => {
    event.preventDefault();
    setError("");
    try {
      await createBudget({
        ...form,
        target_id: form.target_type === "global" ? null : form.target_id,
        limit_tokens: form.limit_tokens || null,
      });
      setForm(defaults);
      await loadBudgets();
    } catch (err) {
      setError(err instanceof Error ? err.message : "创建预算失败");
    }
  };

  const confirmToggle = async () => {
    if (!toggleTarget) {
      return;
    }
    setError("");
    try {
      await updateBudget(toggleTarget.id, !toggleTarget.is_active);
      setToggleTarget(null);
      await loadBudgets();
    } catch (err) {
      setError(err instanceof Error ? err.message : "更新预算失败");
      setToggleTarget(null);
    }
  };

  return (
    <div className="space-y-5">
      <header>
        <h1 className="text-2xl font-bold">预算策略</h1>
      </header>

      {error && <div className="rounded-md border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">{error}</div>}

      <section className="rounded-lg border border-slate-200 bg-white p-4">
        <form className="grid gap-3 md:grid-cols-2 xl:grid-cols-4" onSubmit={saveBudget}>
          <input className={inputClass} placeholder="名称" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} required />
          <select className={inputClass} value={form.target_type} onChange={(e) => setForm({ ...form, target_type: e.target.value, target_id: e.target.value === "global" ? null : "" })}>
            <option value="global">全局</option>
            <option value="user">用户</option>
            <option value="key">Key</option>
            <option value="model">模型</option>
          </select>
          <select className={inputClass} value={form.target_id || ""} onChange={(e) => setForm({ ...form, target_id: e.target.value })} disabled={form.target_type === "global"} required={form.target_type !== "global"}>
            {targetOptions(form.target_type, users, keys, models).map((option) => (
              <option key={option.value || "empty"} value={option.value}>{option.label}</option>
            ))}
          </select>
          <select className={inputClass} value={form.budget_type} onChange={(e) => setForm({ ...form, budget_type: e.target.value })}>
            <option value="daily">每日</option>
            <option value="monthly">每月</option>
            <option value="total">总量</option>
          </select>
          <div className="flex rounded-md border border-slate-300 focus-within:ring-2 focus-within:ring-slate-400">
            <input className="min-w-0 flex-1 rounded-l-md px-3 py-2 text-sm focus:outline-none" placeholder="金额上限" value={form.limit_currency || ""} onChange={(e) => setForm({ ...form, limit_currency: e.target.value })} />
            <span className="flex items-center rounded-r-md border-l border-slate-300 bg-slate-50 px-3 text-sm text-slate-500">CNY</span>
          </div>
          <input className={inputClass} placeholder="Token 上限" type="number" min="1" value={form.limit_tokens || ""} onChange={(e) => setForm({ ...form, limit_tokens: e.target.value ? Number(e.target.value) : null })} />
          <select className={inputClass} value={form.action_on_exceed} onChange={(e) => setForm({ ...form, action_on_exceed: e.target.value })}>
            <option value="block">阻断</option>
          </select>
          <select className={inputClass} value={String(form.is_active)} onChange={(e) => setForm({ ...form, is_active: e.target.value === "true" })}>
            <option value="true">启用</option>
            <option value="false">禁用</option>
          </select>
          <button className={buttonClass} type="submit">创建预算</button>
        </form>
      </section>

      <section className="rounded-lg border border-slate-200 bg-white p-4">
        <div className="grid gap-3 md:grid-cols-3">
          <select className={inputClass} value={filter.target_type} onChange={(e) => setFilter({ ...filter, target_type: e.target.value, target_id: "" })}>
            <option value="">全部目标</option>
            <option value="global">全局</option>
            <option value="user">用户</option>
            <option value="key">Key</option>
            <option value="model">模型</option>
          </select>
          <select className={inputClass} value={filter.target_id} onChange={(e) => setFilter({ ...filter, target_id: e.target.value })} disabled={filter.target_type === "" || filter.target_type === "global"}>
            {filterTargetOptions(filter.target_type, users, keys, models).map((option) => (
              <option key={option.value || "empty"} value={option.value}>{option.label}</option>
            ))}
          </select>
          <select className={inputClass} value={filter.is_active} onChange={(e) => setFilter({ ...filter, is_active: e.target.value })}>
            <option value="">全部状态</option>
            <option value="true">启用</option>
            <option value="false">禁用</option>
          </select>
        </div>
      </section>

      <section className="overflow-hidden rounded-lg border border-slate-200 bg-white">
        <div className="overflow-x-auto">
          <table className="w-full min-w-[900px] text-left text-sm">
            <thead className="border-b bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
              <tr>
                <th className="px-4 py-3">名称</th>
                <th className="px-4 py-3">目标</th>
                <th className="px-4 py-3">类型</th>
                <th className="px-4 py-3">限制</th>
                <th className="px-4 py-3">动作</th>
                <th className="px-4 py-3">状态</th>
                <th className="px-4 py-3 text-right">操作</th>
              </tr>
            </thead>
            <tbody>
              {budgets.map((budget) => (
                <tr key={budget.id} className="border-b last:border-0">
                  <td className="px-4 py-3 font-medium">{budget.name}</td>
                  <td className="px-4 py-3">{targetLabel(budget.target_type)}{budget.target_id ? `: ${budget.target_id}` : ""}</td>
                  <td className="px-4 py-3">{budgetTypeLabel(budget.budget_type)}</td>
                  <td className="px-4 py-3">
                    <span>{budget.limit_currency ?? "-"}</span>
                    <span className="ml-2 text-slate-500">{budget.limit_tokens ? `${budget.limit_tokens} tokens` : ""}</span>
                  </td>
                  <td className="px-4 py-3">{actionLabel(budget.action_on_exceed)}</td>
                  <td className="px-4 py-3">{budget.is_active ? "启用" : "禁用"}</td>
                  <td className="px-4 py-3 text-right">
                    <button type="button" className={secondaryButtonClass} onClick={() => setToggleTarget(budget)}>
                      {budget.is_active ? "禁用" : "启用"}
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <ConfirmDialog
        open={toggleTarget !== null}
        title={toggleTarget?.is_active ? "禁用预算" : "启用预算"}
        message={`确认${toggleTarget?.is_active ? "禁用" : "启用"} ${toggleTarget?.name || "该预算"}？`}
        confirmLabel={toggleTarget?.is_active ? "禁用" : "启用"}
        variant="danger"
        onConfirm={() => void confirmToggle()}
        onCancel={() => setToggleTarget(null)}
      />
    </div>
  );
}

function targetLabel(value: string) {
  const labels: Record<string, string> = { global: "全局", user: "用户", key: "Key", model: "模型" };
  return labels[value] || value;
}

function budgetTypeLabel(value: string) {
  const labels: Record<string, string> = { daily: "每日", monthly: "每月", total: "总量" };
  return labels[value] || value;
}

function actionLabel(value: string) {
  const labels: Record<string, string> = { block: "阻断", alert_only: "仅告警", reduce_rate: "降速" };
  return labels[value] || value;
}

function targetOptions(targetType: string, users: User[], keys: VirtualKey[], models: Model[]) {
  if (targetType === "global") {
    return [{ value: "", label: "全局无需选择目标" }];
  }
  if (targetType === "user") {
    return [
      { value: "", label: "选择用户" },
      ...users.map((user) => ({ value: user.id, label: `${user.display_name || user.username} (${user.username})` })),
    ];
  }
  if (targetType === "key") {
    return [
      { value: "", label: "选择 Key" },
      ...keys.map((key) => ({ value: key.id, label: `${key.name} (${key.masked_key})` })),
    ];
  }
  if (targetType === "model") {
    return [
      { value: "", label: "选择模型" },
      ...models.map((model) => ({ value: model.id, label: model.platform_name })),
    ];
  }
  return [{ value: "", label: "选择目标" }];
}

function filterTargetOptions(targetType: string, users: User[], keys: VirtualKey[], models: Model[]) {
  if (!targetType) {
    return [{ value: "", label: "先选择目标类型" }];
  }
  if (targetType === "global") {
    return [{ value: "", label: "全局无需选择目标" }];
  }
  return [
    { value: "", label: "全部目标 ID" },
    ...targetOptions(targetType, users, keys, models).filter((option) => option.value),
  ];
}
