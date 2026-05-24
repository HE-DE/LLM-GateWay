import { useCallback, useEffect, useMemo, useState } from "react";

import ConfirmDialog from "../components/ConfirmDialog";
import {
  createModel,
  createPrice,
  deleteModel,
  listModels,
  listPrices,
  listProviders,
  updateModel,
  type Model,
  type ModelRequest,
  type Price,
  type PriceRequest,
  type Provider,
} from "../api/client";

const modelDefaults: ModelRequest = {
  provider_id: "",
  platform_name: "",
  upstream_name: "",
  is_enabled: true,
  max_context_tokens: 4096,
  max_output_tokens: 1024,
};

const priceDefaults: PriceRequest = {
  model_id: "",
  input_price_per_1k: "",
  output_price_per_1k: "",
  cache_hit_price_per_1k: "",
  cache_miss_price_per_1k: "",
  currency: "CNY",
  effective_from: "",
  version: 1,
  close_previous: true,
};

const inputClass = "rounded-md border border-slate-300 px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-slate-400";
const buttonClass = "h-10 w-full rounded-md bg-slate-900 px-3 py-2 text-sm font-medium text-white hover:bg-slate-800";
const secondaryButtonClass = "rounded-md border border-slate-300 px-3 py-2 text-sm font-medium hover:bg-slate-50";

export default function Models() {
  const [providers, setProviders] = useState<Provider[]>([]);
  const [models, setModels] = useState<Model[]>([]);
  const [prices, setPrices] = useState<Price[]>([]);
  const [enabledFilter, setEnabledFilter] = useState<"true" | "false" | "all">("all");
  const [error, setError] = useState("");
  const [editingId, setEditingId] = useState("");
  const [modelForm, setModelForm] = useState<ModelRequest>(modelDefaults);
  const [priceForm, setPriceForm] = useState<PriceRequest>(priceDefaults);
  const [deleteTarget, setDeleteTarget] = useState<Model | null>(null);

  const providerById = useMemo(() => new Map(providers.map((provider) => [provider.id, provider.name])), [providers]);
  const modelById = useMemo(() => new Map(models.map((model) => [model.id, model.platform_name])), [models]);

  const loadData = useCallback(async () => {
    setError("");
    try {
      const [loadedProviders, loadedModels, loadedPrices] = await Promise.all([
        listProviders(),
        listModels(enabledFilter),
        listPrices(),
      ]);
      setProviders(loadedProviders);
      setModels(loadedModels);
      setPrices(loadedPrices);
    } catch (err) {
      setError(err instanceof Error ? err.message : "加载模型失败");
    }
  }, [enabledFilter]);

  useEffect(() => {
    const timeout = window.setTimeout(() => {
      void loadData();
    }, 0);
    return () => window.clearTimeout(timeout);
  }, [loadData]);

  const startCreate = () => {
    setEditingId("");
    setModelForm(modelDefaults);
  };

  const startEdit = (model: Model) => {
    setEditingId(model.id);
    setModelForm({
      provider_id: model.provider_id,
      platform_name: model.platform_name,
      upstream_name: model.upstream_name,
      is_enabled: model.is_enabled,
      max_context_tokens: model.max_context_tokens,
      max_output_tokens: model.max_output_tokens,
    });
  };

  const saveModel = async (event: React.FormEvent) => {
    event.preventDefault();
    setError("");
    try {
      if (editingId) {
        await updateModel(editingId, modelForm);
      } else {
        await createModel(modelForm);
      }
      setEditingId("");
      setModelForm(modelDefaults);
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存模型失败");
    }
  };

  const savePrice = async (event: React.FormEvent) => {
    event.preventDefault();
    setError("");
    try {
      await createPrice({
        ...priceForm,
        input_price_per_1k: perMillionToPer1k(priceForm.input_price_per_1k),
        output_price_per_1k: perMillionToPer1k(priceForm.output_price_per_1k),
        cache_hit_price_per_1k: perMillionToPer1k(priceForm.cache_hit_price_per_1k || ""),
        cache_miss_price_per_1k: perMillionToPer1k(priceForm.cache_miss_price_per_1k || ""),
        effective_from: priceForm.effective_from ? new Date(priceForm.effective_from).toISOString() : "",
      });
      setPriceForm(priceDefaults);
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : "创建价格失败");
    }
  };

  const confirmDelete = async () => {
    if (!deleteTarget) {
      return;
    }
    setError("");
    try {
      await deleteModel(deleteTarget.id);
      if (editingId === deleteTarget.id) {
        setEditingId("");
        setModelForm(modelDefaults);
      }
      setDeleteTarget(null);
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : "删除模型失败");
      setDeleteTarget(null);
    }
  };

  return (
    <div className="space-y-5">
      <header className="flex items-center justify-between gap-3">
        <h1 className="text-2xl font-bold">模型与价格</h1>
        <select className={inputClass} value={enabledFilter} onChange={(e) => setEnabledFilter(e.target.value as "true" | "false" | "all")}>
          <option value="all">全部模型</option>
          <option value="true">启用</option>
          <option value="false">禁用</option>
        </select>
      </header>

      {error && <div className="rounded-md border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">{error}</div>}

      <section className="rounded-lg border border-slate-200 bg-white p-4">
        <form className="grid gap-3 md:grid-cols-2 xl:grid-cols-4" onSubmit={saveModel}>
          <select className={inputClass} value={modelForm.provider_id} onChange={(e) => setModelForm({ ...modelForm, provider_id: e.target.value })} required>
            <option value="">选择供应商</option>
            {providers.map((provider) => (
              <option key={provider.id} value={provider.id}>{provider.name}</option>
            ))}
          </select>
          <input className={inputClass} placeholder="平台模型名" value={modelForm.platform_name} onChange={(e) => setModelForm({ ...modelForm, platform_name: e.target.value })} required />
          <input className={inputClass} placeholder="上游模型名" value={modelForm.upstream_name} onChange={(e) => setModelForm({ ...modelForm, upstream_name: e.target.value })} required />
          <select className={inputClass} value={String(modelForm.is_enabled)} onChange={(e) => setModelForm({ ...modelForm, is_enabled: e.target.value === "true" })}>
            <option value="true">启用</option>
            <option value="false">禁用</option>
          </select>
          <label className="space-y-1">
            <input className={`${inputClass} w-full`} type="number" min="1" value={modelForm.max_context_tokens} onChange={(e) => setModelForm({ ...modelForm, max_context_tokens: Number(e.target.value) })} aria-label="最大上下文 tokens" title="单次请求可包含的最大输入上下文 Token 数，超过后网关会拒绝或上游失败。" />
            <span className="block px-1 text-xs text-slate-500">最大上下文：请求输入与历史消息最多可占用的 Token 数。</span>
          </label>
          <label className="space-y-1">
            <input className={`${inputClass} w-full`} type="number" min="1" value={modelForm.max_output_tokens} onChange={(e) => setModelForm({ ...modelForm, max_output_tokens: Number(e.target.value) })} aria-label="最大输出 tokens" title="单次请求允许生成的最大输出 Token 数，会参与 TPM 和预算预估。" />
            <span className="block px-1 text-xs text-slate-500">最大输出：单次响应最多可生成的 Token 数。</span>
          </label>
          <div className="flex gap-2">
            <button type="submit" className={buttonClass}>{editingId ? "更新模型" : "创建模型"}</button>
            {editingId && <button type="button" className={`${secondaryButtonClass} h-10 w-full`} onClick={startCreate}>取消</button>}
          </div>
        </form>
      </section>

      <section className="overflow-hidden rounded-lg border border-slate-200 bg-white">
        <div className="overflow-x-auto">
          <table className="w-full min-w-[900px] text-left text-sm">
            <thead className="border-b bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
              <tr>
                <th className="px-4 py-3">平台模型</th>
                <th className="px-4 py-3">上游模型</th>
                <th className="px-4 py-3">供应商</th>
                <th className="px-4 py-3">状态</th>
                <th className="px-4 py-3">限制</th>
                <th className="px-4 py-3 text-right">操作</th>
              </tr>
            </thead>
            <tbody>
              {models.map((model) => (
                <tr key={model.id} className="border-b last:border-0">
                  <td className="px-4 py-3 font-medium">{model.platform_name}</td>
                  <td className="px-4 py-3">{model.upstream_name}</td>
                  <td className="px-4 py-3">{providerById.get(model.provider_id) || model.provider_id}</td>
                  <td className="px-4 py-3">{model.is_enabled ? "启用" : "禁用"}</td>
                  <td className="px-4 py-3">{model.max_context_tokens} 上下文 / {model.max_output_tokens} 输出</td>
                  <td className="px-4 py-3 text-right">
                    <div className="flex justify-end gap-2">
                      <button type="button" className={secondaryButtonClass} onClick={() => startEdit(model)}>编辑</button>
                      <button type="button" className="rounded-md border border-red-300 px-3 py-2 text-sm font-medium text-red-700 hover:bg-red-50" onClick={() => setDeleteTarget(model)}>删除</button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <section className="rounded-lg border border-slate-200 bg-white p-4">
        <h2 className="mb-3 text-base font-semibold">创建价格版本</h2>
        <form className="grid gap-3 md:grid-cols-2 xl:grid-cols-4" onSubmit={savePrice}>
          <select className={inputClass} value={priceForm.model_id} onChange={(e) => setPriceForm({ ...priceForm, model_id: e.target.value })} required>
            <option value="">选择模型</option>
            {models.map((model) => (
              <option key={model.id} value={model.id}>{model.platform_name}</option>
            ))}
          </select>
          <input className={inputClass} placeholder="输入 / 1M" value={priceForm.input_price_per_1k} onChange={(e) => setPriceForm({ ...priceForm, input_price_per_1k: e.target.value })} required title="按每百万 Token 输入价格填写，提交时会换算为系统内部每千 Token 价格。" />
          <input className={inputClass} placeholder="输出 / 1M" value={priceForm.output_price_per_1k} onChange={(e) => setPriceForm({ ...priceForm, output_price_per_1k: e.target.value })} required title="按每百万 Token 输出价格填写，提交时会换算为系统内部每千 Token 价格。" />
          <div className="flex h-10 items-center rounded-md border border-slate-300 bg-slate-50 px-3 text-sm text-slate-700" title="币种固定为人民币，不可修改。">人民币 CNY</div>
          <input className={inputClass} placeholder="缓存命中 / 1M" value={priceForm.cache_hit_price_per_1k || ""} onChange={(e) => setPriceForm({ ...priceForm, cache_hit_price_per_1k: e.target.value })} title="按每百万 Token 缓存命中价格填写。" />
          <input className={inputClass} placeholder="缓存未命中 / 1M" value={priceForm.cache_miss_price_per_1k || ""} onChange={(e) => setPriceForm({ ...priceForm, cache_miss_price_per_1k: e.target.value })} title="按每百万 Token 缓存未命中价格填写。" />
          <input className={inputClass} type="datetime-local" value={priceForm.effective_from || ""} onChange={(e) => setPriceForm({ ...priceForm, effective_from: e.target.value })} aria-label="生效时间" />
          <input className={inputClass} type="number" min="1" value={priceForm.version || 1} onChange={(e) => setPriceForm({ ...priceForm, version: Number(e.target.value) })} aria-label="版本" />
          <label className="flex items-center gap-2 text-sm text-slate-700">
            <input type="checkbox" checked={Boolean(priceForm.close_previous)} onChange={(e) => setPriceForm({ ...priceForm, close_previous: e.target.checked })} />
            关闭上一版本
          </label>
          <button type="submit" className={buttonClass}>创建价格</button>
        </form>
      </section>

      <section className="overflow-hidden rounded-lg border border-slate-200 bg-white">
        <div className="overflow-x-auto">
          <table className="w-full min-w-[900px] text-left text-sm">
            <thead className="border-b bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
              <tr>
                <th className="px-4 py-3">模型</th>
                <th className="px-4 py-3">输入 / 1M</th>
                <th className="px-4 py-3">输出 / 1M</th>
                <th className="px-4 py-3">币种</th>
                <th className="px-4 py-3">版本</th>
                <th className="px-4 py-3">生效时间</th>
              </tr>
            </thead>
            <tbody>
              {prices.map((price) => (
                <tr key={price.id} className="border-b last:border-0">
                  <td className="px-4 py-3 font-medium">{modelById.get(price.model_id) || price.model_id}</td>
                  <td className="px-4 py-3">{per1kToPerMillion(price.input_price_per_1k)}</td>
                  <td className="px-4 py-3">{per1kToPerMillion(price.output_price_per_1k)}</td>
                  <td className="px-4 py-3">{price.currency}</td>
                  <td className="px-4 py-3">{price.version}</td>
                  <td className="px-4 py-3">{new Date(price.effective_from).toLocaleString()} - {price.effective_until ? new Date(price.effective_until).toLocaleString() : "未结束"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>
      <ConfirmDialog
        open={deleteTarget !== null}
        title="删除模型"
        message={`确认删除 ${deleteTarget?.platform_name || "该模型"}？已有用量或日志引用时系统会拒绝删除。`}
        confirmLabel="删除"
        variant="danger"
        onConfirm={() => void confirmDelete()}
        onCancel={() => setDeleteTarget(null)}
      />
    </div>
  );
}

function perMillionToPer1k(value: string) {
  const trimmed = value.trim();
  if (!trimmed) {
    return "";
  }
  const parsed = Number(trimmed);
  if (!Number.isFinite(parsed)) {
    return trimmed;
  }
  return String(parsed / 1000);
}

function per1kToPerMillion(value: string | number | null | undefined) {
  if (value === null || value === undefined || value === "") {
    return "-";
  }
  const parsed = Number(value);
  if (!Number.isFinite(parsed)) {
    return String(value);
  }
  return String(parsed * 1000);
}
