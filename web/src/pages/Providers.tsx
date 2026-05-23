import { useCallback, useEffect, useState } from "react";

import ConfirmDialog from "../components/ConfirmDialog";
import { createProvider, listProviders, updateProvider, type Provider, type ProviderRequest } from "../api/client";

const emptyForm: ProviderRequest = {
  name: "",
  provider_type: "",
  base_url: "",
  api_key_replacement: "",
  is_enabled: true,
  circuit_state: "closed",
};

const inputClass = "rounded-md border border-slate-300 px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-slate-400";
const buttonClass = "rounded-md bg-slate-900 px-3 py-2 text-sm font-medium text-white hover:bg-slate-800";
const secondaryButtonClass = "rounded-md border border-slate-300 px-3 py-2 text-sm font-medium hover:bg-slate-50";

export default function Providers() {
  const [providers, setProviders] = useState<Provider[]>([]);
  const [error, setError] = useState("");
  const [editingId, setEditingId] = useState("");
  const [isFormOpen, setIsFormOpen] = useState(false);
  const [form, setForm] = useState<ProviderRequest>(emptyForm);
  const [statusTarget, setStatusTarget] = useState<Provider | null>(null);

  const loadProviders = useCallback(async () => {
    setError("");
    try {
      setProviders(await listProviders());
    } catch (err) {
      setError(err instanceof Error ? err.message : "加载供应商失败");
    }
  }, []);

  useEffect(() => {
    const timeout = window.setTimeout(() => {
      void loadProviders();
    }, 0);
    return () => window.clearTimeout(timeout);
  }, [loadProviders]);

  const startCreate = () => {
    setEditingId("");
    setForm(emptyForm);
    setIsFormOpen(true);
  };

  const startEdit = (provider: Provider) => {
    setEditingId(provider.id);
    setIsFormOpen(true);
    setForm({
      name: provider.name,
      provider_type: provider.provider_type,
      base_url: provider.base_url,
      api_key_replacement: "",
      is_enabled: provider.is_enabled,
      circuit_state: provider.circuit_state,
    });
  };

  const saveProvider = async (event: React.FormEvent) => {
    event.preventDefault();
    setError("");
    try {
      if (editingId) {
        await updateProvider(editingId, form);
      } else {
        await createProvider(form);
      }
      setEditingId("");
      setForm(emptyForm);
      setIsFormOpen(false);
      await loadProviders();
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存供应商失败");
    }
  };

  const confirmStatusToggle = async () => {
    if (!statusTarget) {
      return;
    }
    setError("");
    try {
      const latestProviders = await listProviders();
      const latest = latestProviders.find((provider) => provider.id === statusTarget.id);
      if (!latest) {
        throw new Error("供应商不存在");
      }
      await updateProvider(latest.id, {
        name: latest.name,
        provider_type: latest.provider_type,
        base_url: latest.base_url,
        api_key_replacement: "",
        is_enabled: !statusTarget.is_enabled,
        circuit_state: latest.circuit_state,
      });
      setStatusTarget(null);
      await loadProviders();
    } catch (err) {
      setError(err instanceof Error ? err.message : "更新供应商状态失败");
      setStatusTarget(null);
    }
  };

  return (
    <div className="space-y-5">
      <header className="flex items-center justify-between gap-3">
        <h1 className="text-2xl font-bold">供应商</h1>
        <button type="button" className={secondaryButtonClass} onClick={startCreate}>新建供应商</button>
      </header>

      {error && <div className="rounded-md border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">{error}</div>}

      {isFormOpen && <section className="rounded-lg border border-slate-200 bg-white p-4">
        <form className="grid gap-3 md:grid-cols-2 xl:grid-cols-4" onSubmit={saveProvider}>
          <input className={inputClass} placeholder="名称" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} required />
          <input className={inputClass} placeholder="供应商类型" value={form.provider_type} onChange={(e) => setForm({ ...form, provider_type: e.target.value })} required />
          <input className={inputClass} placeholder="Base URL" value={form.base_url} onChange={(e) => setForm({ ...form, base_url: e.target.value })} required />
          <input
            className={inputClass}
            placeholder={editingId ? "仅替换 API Key" : "API Key"}
            type="password"
            value={form.api_key_replacement || ""}
            onChange={(e) => setForm({ ...form, api_key_replacement: e.target.value })}
            required={!editingId}
          />
          <select className={inputClass} value={form.circuit_state} onChange={(e) => setForm({ ...form, circuit_state: e.target.value })}>
            <option value="closed">正常</option>
            <option value="open">熔断</option>
            <option value="half_open">半开</option>
          </select>
          <div className="flex gap-2 xl:col-span-2">
            <button className={buttonClass} type="submit">{editingId ? "更新供应商" : "创建供应商"}</button>
            <button type="button" className={secondaryButtonClass} onClick={() => { setEditingId(""); setForm(emptyForm); setIsFormOpen(false); }}>取消</button>
          </div>
        </form>
      </section>}

      <section className="overflow-hidden rounded-lg border border-slate-200 bg-white">
        <div className="overflow-x-auto">
          <table className="w-full min-w-[900px] text-left text-sm">
            <thead className="border-b bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
              <tr>
                <th className="px-4 py-3">名称</th>
                <th className="px-4 py-3">类型</th>
                <th className="px-4 py-3">Base URL</th>
                <th className="px-4 py-3">密钥</th>
                <th className="px-4 py-3">状态</th>
                <th className="px-4 py-3 text-right">操作</th>
              </tr>
            </thead>
            <tbody>
              {providers.map((provider) => (
                <tr key={provider.id} className="border-b last:border-0">
                  <td className="px-4 py-3 font-medium">{provider.name}</td>
                  <td className="px-4 py-3">{provider.provider_type}</td>
                  <td className="px-4 py-3">{provider.base_url}</td>
                  <td className="px-4 py-3">{provider.has_api_key ? "已配置" : "缺失"}</td>
                  <td className="px-4 py-3">
                    <span className={provider.is_enabled ? "text-emerald-700" : "text-slate-500"}>{provider.is_enabled ? "启用" : "禁用"}</span>
                    <span className="ml-2 text-slate-500">{circuitStateLabel(provider.circuit_state)}</span>
                  </td>
                  <td className="px-4 py-3">
                    <div className="flex justify-end gap-2">
                      <button type="button" className={secondaryButtonClass} onClick={() => startEdit(provider)}>编辑</button>
                      <button type="button" className="rounded-md border border-red-300 px-3 py-2 text-sm font-medium text-red-700 hover:bg-red-50" onClick={() => setStatusTarget(provider)}>
                        {provider.is_enabled ? "禁用" : "启用"}
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <ConfirmDialog
        open={statusTarget !== null}
        title={statusTarget?.is_enabled ? "禁用供应商" : "启用供应商"}
        message={`确认${statusTarget?.is_enabled ? "禁用" : "启用"} ${statusTarget?.name || "该供应商"}？`}
        confirmLabel={statusTarget?.is_enabled ? "禁用" : "启用"}
        variant={statusTarget?.is_enabled ? "danger" : "default"}
        onConfirm={() => void confirmStatusToggle()}
        onCancel={() => setStatusTarget(null)}
      />
    </div>
  );
}

function circuitStateLabel(value: string) {
  const labels: Record<string, string> = { closed: "正常", open: "熔断", half_open: "半开" };
  return labels[value] || value;
}
