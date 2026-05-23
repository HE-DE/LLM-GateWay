import { useCallback, useEffect, useState } from "react";

import ConfirmDialog from "../components/ConfirmDialog";
import { createBudget, listBudgets, updateBudget, type Budget, type BudgetRequest } from "../api/client";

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
      setError(err instanceof Error ? err.message : "Failed to load budgets");
    }
  }, [filter.is_active, filter.target_id, filter.target_type]);

  useEffect(() => {
    const timeout = window.setTimeout(() => {
      void loadBudgets();
    }, 0);
    return () => window.clearTimeout(timeout);
  }, [loadBudgets]);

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
      setError(err instanceof Error ? err.message : "Failed to create budget");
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
      setError(err instanceof Error ? err.message : "Failed to update budget");
      setToggleTarget(null);
    }
  };

  return (
    <div className="space-y-5">
      <header>
        <h1 className="text-2xl font-bold">Budgets</h1>
      </header>

      {error && <div className="rounded-md border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">{error}</div>}

      <section className="rounded-lg border border-slate-200 bg-white p-4">
        <form className="grid gap-3 md:grid-cols-2 xl:grid-cols-4" onSubmit={saveBudget}>
          <input className={inputClass} placeholder="Name" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} required />
          <select className={inputClass} value={form.target_type} onChange={(e) => setForm({ ...form, target_type: e.target.value, target_id: e.target.value === "global" ? null : form.target_id })}>
            <option value="global">global</option>
            <option value="user">user</option>
            <option value="key">key</option>
            <option value="model">model</option>
          </select>
          <input className={inputClass} placeholder="Target ID" value={form.target_id || ""} onChange={(e) => setForm({ ...form, target_id: e.target.value })} disabled={form.target_type === "global"} />
          <select className={inputClass} value={form.budget_type} onChange={(e) => setForm({ ...form, budget_type: e.target.value })}>
            <option value="daily">daily</option>
            <option value="monthly">monthly</option>
            <option value="total">total</option>
          </select>
          <input className={inputClass} placeholder="Currency limit" value={form.limit_currency || ""} onChange={(e) => setForm({ ...form, limit_currency: e.target.value })} />
          <input className={inputClass} placeholder="Token limit" type="number" min="1" value={form.limit_tokens || ""} onChange={(e) => setForm({ ...form, limit_tokens: e.target.value ? Number(e.target.value) : null })} />
          <select className={inputClass} value={form.action_on_exceed} onChange={(e) => setForm({ ...form, action_on_exceed: e.target.value })}>
            <option value="block">block</option>
          </select>
          <select className={inputClass} value={String(form.is_active)} onChange={(e) => setForm({ ...form, is_active: e.target.value === "true" })}>
            <option value="true">active</option>
            <option value="false">disabled</option>
          </select>
          <button className={buttonClass} type="submit">Create budget</button>
        </form>
      </section>

      <section className="rounded-lg border border-slate-200 bg-white p-4">
        <div className="grid gap-3 md:grid-cols-3">
          <select className={inputClass} value={filter.target_type} onChange={(e) => setFilter({ ...filter, target_type: e.target.value })}>
            <option value="">all targets</option>
            <option value="global">global</option>
            <option value="user">user</option>
            <option value="key">key</option>
            <option value="model">model</option>
          </select>
          <input className={inputClass} placeholder="Target ID filter" value={filter.target_id} onChange={(e) => setFilter({ ...filter, target_id: e.target.value })} />
          <select className={inputClass} value={filter.is_active} onChange={(e) => setFilter({ ...filter, is_active: e.target.value })}>
            <option value="">all states</option>
            <option value="true">active</option>
            <option value="false">disabled</option>
          </select>
        </div>
      </section>

      <section className="overflow-hidden rounded-lg border border-slate-200 bg-white">
        <div className="overflow-x-auto">
          <table className="w-full min-w-[900px] text-left text-sm">
            <thead className="border-b bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
              <tr>
                <th className="px-4 py-3">Name</th>
                <th className="px-4 py-3">Target</th>
                <th className="px-4 py-3">Type</th>
                <th className="px-4 py-3">Limits</th>
                <th className="px-4 py-3">Action</th>
                <th className="px-4 py-3">State</th>
                <th className="px-4 py-3 text-right">Actions</th>
              </tr>
            </thead>
            <tbody>
              {budgets.map((budget) => (
                <tr key={budget.id} className="border-b last:border-0">
                  <td className="px-4 py-3 font-medium">{budget.name}</td>
                  <td className="px-4 py-3">{budget.target_type}{budget.target_id ? `: ${budget.target_id}` : ""}</td>
                  <td className="px-4 py-3">{budget.budget_type}</td>
                  <td className="px-4 py-3">
                    <span>{budget.limit_currency ?? "-"}</span>
                    <span className="ml-2 text-slate-500">{budget.limit_tokens ? `${budget.limit_tokens} tokens` : ""}</span>
                  </td>
                  <td className="px-4 py-3">{budget.action_on_exceed}</td>
                  <td className="px-4 py-3">{budget.is_active ? "active" : "disabled"}</td>
                  <td className="px-4 py-3 text-right">
                    <button type="button" className={secondaryButtonClass} onClick={() => setToggleTarget(budget)}>
                      {budget.is_active ? "Disable" : "Enable"}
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
        title={toggleTarget?.is_active ? "Disable budget" : "Enable budget"}
        message={`${toggleTarget?.is_active ? "Disable" : "Enable"} ${toggleTarget?.name || "this budget"}?`}
        confirmLabel={toggleTarget?.is_active ? "Disable" : "Enable"}
        variant="danger"
        onConfirm={() => void confirmToggle()}
        onCancel={() => setToggleTarget(null)}
      />
    </div>
  );
}
