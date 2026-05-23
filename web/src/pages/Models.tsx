import { useCallback, useEffect, useMemo, useState } from "react";

import {
  createModel,
  createPrice,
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
const buttonClass = "rounded-md bg-slate-900 px-3 py-2 text-sm font-medium text-white hover:bg-slate-800";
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
      setError(err instanceof Error ? err.message : "Failed to load models");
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
      setError(err instanceof Error ? err.message : "Failed to save model");
    }
  };

  const savePrice = async (event: React.FormEvent) => {
    event.preventDefault();
    setError("");
    try {
      await createPrice({
        ...priceForm,
        effective_from: priceForm.effective_from ? new Date(priceForm.effective_from).toISOString() : "",
      });
      setPriceForm(priceDefaults);
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to create price");
    }
  };

  return (
    <div className="space-y-5">
      <header className="flex items-center justify-between gap-3">
        <h1 className="text-2xl font-bold">Models</h1>
        <select className={inputClass} value={enabledFilter} onChange={(e) => setEnabledFilter(e.target.value as "true" | "false" | "all")}>
          <option value="all">all models</option>
          <option value="true">enabled</option>
          <option value="false">disabled</option>
        </select>
      </header>

      {error && <div className="rounded-md border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">{error}</div>}

      <section className="rounded-lg border border-slate-200 bg-white p-4">
        <form className="grid gap-3 md:grid-cols-2 xl:grid-cols-4" onSubmit={saveModel}>
          <select className={inputClass} value={modelForm.provider_id} onChange={(e) => setModelForm({ ...modelForm, provider_id: e.target.value })} required>
            <option value="">Select provider</option>
            {providers.map((provider) => (
              <option key={provider.id} value={provider.id}>{provider.name}</option>
            ))}
          </select>
          <input className={inputClass} placeholder="Platform name" value={modelForm.platform_name} onChange={(e) => setModelForm({ ...modelForm, platform_name: e.target.value })} required disabled={Boolean(editingId)} />
          <input className={inputClass} placeholder="Upstream name" value={modelForm.upstream_name} onChange={(e) => setModelForm({ ...modelForm, upstream_name: e.target.value })} required />
          <select className={inputClass} value={String(modelForm.is_enabled)} onChange={(e) => setModelForm({ ...modelForm, is_enabled: e.target.value === "true" })}>
            <option value="true">enabled</option>
            <option value="false">disabled</option>
          </select>
          <input className={inputClass} type="number" min="1" value={modelForm.max_context_tokens} onChange={(e) => setModelForm({ ...modelForm, max_context_tokens: Number(e.target.value) })} aria-label="Max context tokens" />
          <input className={inputClass} type="number" min="1" value={modelForm.max_output_tokens} onChange={(e) => setModelForm({ ...modelForm, max_output_tokens: Number(e.target.value) })} aria-label="Max output tokens" />
          <div className="flex gap-2 xl:col-span-2">
            <button type="submit" className={buttonClass}>{editingId ? "Update model" : "Create model"}</button>
            {editingId && <button type="button" className={secondaryButtonClass} onClick={startCreate}>Cancel</button>}
          </div>
        </form>
      </section>

      <section className="overflow-hidden rounded-lg border border-slate-200 bg-white">
        <div className="overflow-x-auto">
          <table className="w-full min-w-[900px] text-left text-sm">
            <thead className="border-b bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
              <tr>
                <th className="px-4 py-3">Platform</th>
                <th className="px-4 py-3">Upstream</th>
                <th className="px-4 py-3">Provider</th>
                <th className="px-4 py-3">Status</th>
                <th className="px-4 py-3">Limits</th>
                <th className="px-4 py-3 text-right">Actions</th>
              </tr>
            </thead>
            <tbody>
              {models.map((model) => (
                <tr key={model.id} className="border-b last:border-0">
                  <td className="px-4 py-3 font-medium">{model.platform_name}</td>
                  <td className="px-4 py-3">{model.upstream_name}</td>
                  <td className="px-4 py-3">{providerById.get(model.provider_id) || model.provider_id}</td>
                  <td className="px-4 py-3">{model.is_enabled ? "enabled" : "disabled"}</td>
                  <td className="px-4 py-3">{model.max_context_tokens} ctx / {model.max_output_tokens} out</td>
                  <td className="px-4 py-3 text-right">
                    <button type="button" className={secondaryButtonClass} onClick={() => startEdit(model)}>Edit</button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <section className="rounded-lg border border-slate-200 bg-white p-4">
        <h2 className="mb-3 text-base font-semibold">Create price version</h2>
        <form className="grid gap-3 md:grid-cols-2 xl:grid-cols-4" onSubmit={savePrice}>
          <select className={inputClass} value={priceForm.model_id} onChange={(e) => setPriceForm({ ...priceForm, model_id: e.target.value })} required>
            <option value="">Select model</option>
            {models.map((model) => (
              <option key={model.id} value={model.id}>{model.platform_name}</option>
            ))}
          </select>
          <input className={inputClass} placeholder="Input / 1k" value={priceForm.input_price_per_1k} onChange={(e) => setPriceForm({ ...priceForm, input_price_per_1k: e.target.value })} required />
          <input className={inputClass} placeholder="Output / 1k" value={priceForm.output_price_per_1k} onChange={(e) => setPriceForm({ ...priceForm, output_price_per_1k: e.target.value })} required />
          <input className={inputClass} placeholder="Currency" value={priceForm.currency || ""} onChange={(e) => setPriceForm({ ...priceForm, currency: e.target.value })} />
          <input className={inputClass} placeholder="Cache hit / 1k" value={priceForm.cache_hit_price_per_1k || ""} onChange={(e) => setPriceForm({ ...priceForm, cache_hit_price_per_1k: e.target.value })} />
          <input className={inputClass} placeholder="Cache miss / 1k" value={priceForm.cache_miss_price_per_1k || ""} onChange={(e) => setPriceForm({ ...priceForm, cache_miss_price_per_1k: e.target.value })} />
          <input className={inputClass} type="datetime-local" value={priceForm.effective_from || ""} onChange={(e) => setPriceForm({ ...priceForm, effective_from: e.target.value })} aria-label="Effective from" />
          <input className={inputClass} type="number" min="1" value={priceForm.version || 1} onChange={(e) => setPriceForm({ ...priceForm, version: Number(e.target.value) })} aria-label="Version" />
          <label className="flex items-center gap-2 text-sm text-slate-700">
            <input type="checkbox" checked={Boolean(priceForm.close_previous)} onChange={(e) => setPriceForm({ ...priceForm, close_previous: e.target.checked })} />
            Close previous
          </label>
          <button type="submit" className={buttonClass}>Create price</button>
        </form>
      </section>

      <section className="overflow-hidden rounded-lg border border-slate-200 bg-white">
        <div className="overflow-x-auto">
          <table className="w-full min-w-[900px] text-left text-sm">
            <thead className="border-b bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
              <tr>
                <th className="px-4 py-3">Model</th>
                <th className="px-4 py-3">Input</th>
                <th className="px-4 py-3">Output</th>
                <th className="px-4 py-3">Currency</th>
                <th className="px-4 py-3">Version</th>
                <th className="px-4 py-3">Effective</th>
              </tr>
            </thead>
            <tbody>
              {prices.map((price) => (
                <tr key={price.id} className="border-b last:border-0">
                  <td className="px-4 py-3 font-medium">{modelById.get(price.model_id) || price.model_id}</td>
                  <td className="px-4 py-3">{price.input_price_per_1k ?? "-"}</td>
                  <td className="px-4 py-3">{price.output_price_per_1k ?? "-"}</td>
                  <td className="px-4 py-3">{price.currency}</td>
                  <td className="px-4 py-3">{price.version}</td>
                  <td className="px-4 py-3">{new Date(price.effective_from).toLocaleString()} - {price.effective_until ? new Date(price.effective_until).toLocaleString() : "open"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>
    </div>
  );
}
