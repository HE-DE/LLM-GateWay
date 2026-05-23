import { useCallback, useEffect, useMemo, useState } from "react";

import ConfirmDialog from "../components/ConfirmDialog";
import {
  createKey,
  disableKey,
  listKeys,
  listModels,
  listUsers,
  revokeKey,
  rotateKey,
  updateKeyModels,
  updateKeyPermissions,
  type KeyPermissionRequest,
  type Model,
  type User,
  type VirtualKey,
} from "../api/client";

const inputClass = "rounded-md border border-slate-300 px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-slate-400";
const buttonClass = "rounded-md bg-slate-900 px-3 py-2 text-sm font-medium text-white hover:bg-slate-800";
const secondaryButtonClass = "rounded-md border border-slate-300 px-3 py-2 text-sm font-medium hover:bg-slate-50";
const dangerButtonClass = "rounded-md border border-red-300 px-3 py-2 text-sm font-medium text-red-700 hover:bg-red-50";

const defaultPermissions: KeyPermissionRequest = {
  rpm_limit: 60,
  tpm_limit: 100000,
  max_concurrent: 5,
  max_output_tokens: 8192,
  allow_streaming: true,
};

type PendingAction = {
  title: string;
  message: string;
  label: string;
  variant?: "danger" | "default";
  run: () => Promise<void>;
} | null;

export default function Keys() {
  const [users, setUsers] = useState<User[]>([]);
  const [keys, setKeys] = useState<VirtualKey[]>([]);
  const [models, setModels] = useState<Model[]>([]);
  const [error, setError] = useState("");
  const [oneTimeKey, setOneTimeKey] = useState("");
  const [form, setForm] = useState({ user_id: "", name: "" });
  const [permissionKeyId, setPermissionKeyId] = useState("");
  const [modelKeyId, setModelKeyId] = useState("");
  const [permissions, setPermissions] = useState<KeyPermissionRequest>(defaultPermissions);
  const [selectedModels, setSelectedModels] = useState<string[]>([]);
  const [pendingAction, setPendingAction] = useState<PendingAction>(null);

  const userById = useMemo(() => new Map(users.map((user) => [user.id, user.username])), [users]);

  const loadData = useCallback(async () => {
    setError("");
    try {
      const [loadedUsers, loadedKeys, loadedModels] = await Promise.all([
        listUsers({ limit: 100, offset: 0 }),
        listKeys(),
        listModels("all"),
      ]);
      setUsers(loadedUsers);
      setKeys(loadedKeys);
      setModels(loadedModels);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load keys");
    }
  }, []);

  useEffect(() => {
    const timeout = window.setTimeout(() => {
      void loadData();
    }, 0);
    return () => window.clearTimeout(timeout);
  }, [loadData]);

  const handleCreate = async (event: React.FormEvent) => {
    event.preventDefault();
    setError("");
    setOneTimeKey("");
    try {
      const created = await createKey(form);
      setOneTimeKey(created.key);
      setForm({ user_id: "", name: "" });
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to create key");
    }
  };

  const runConfirmed = async () => {
    if (!pendingAction) {
      return;
    }
    setError("");
    try {
      await pendingAction.run();
      setPendingAction(null);
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Action failed");
      setPendingAction(null);
    }
  };

  const confirmStatus = (key: VirtualKey, status: "disabled" | "revoked") => {
    setPendingAction({
      title: status === "disabled" ? "Disable key" : "Revoke key",
      message: `${status === "disabled" ? "Disable" : "Revoke"} ${key.name}? Existing clients using this key may stop working.`,
      label: status === "disabled" ? "Disable" : "Revoke",
      variant: "danger",
      run: () => (status === "disabled" ? disableKey(key.id) : revokeKey(key.id)).then(() => undefined),
    });
  };

  const confirmRotate = (key: VirtualKey) => {
    setPendingAction({
      title: "Rotate key",
      message: `Rotate ${key.name}? The current key will be revoked and the replacement is shown once.`,
      label: "Rotate",
      variant: "danger",
      run: async () => {
        const rotated = await rotateKey(key.id);
        setOneTimeKey(rotated.key);
      },
    });
  };

  const requestPermissionReplacement = (event: React.FormEvent) => {
    event.preventDefault();
    if (!permissionKeyId) {
      return;
    }
    setPendingAction({
      title: "Replace permissions",
      message: "Replace this key's current permission limits with the values shown in the form?",
      label: "Replace",
      variant: "danger",
      run: async () => {
        await updateKeyPermissions(permissionKeyId, permissions);
        setPermissionKeyId("");
      },
    });
  };

  const requestModelReplacement = (event: React.FormEvent) => {
    event.preventDefault();
    if (!modelKeyId) {
      return;
    }
    setPendingAction({
      title: "Replace model whitelist",
      message: selectedModels.length
        ? "Replace this key's current explicit model whitelist with the selected models?"
        : "Replace this key's current explicit model whitelist with an empty list? Empty means all enabled models are allowed.",
      label: "Replace",
      variant: "danger",
      run: async () => {
        await updateKeyModels(modelKeyId, selectedModels);
        setModelKeyId("");
      },
    });
  };

  const toggleModel = (id: string) => {
    setSelectedModels((current) => (current.includes(id) ? current.filter((item) => item !== id) : [...current, id]));
  };

  const openPermissionReplacement = (keyId: string) => {
    const key = keys.find((item) => item.id === keyId);
    setPermissionKeyId(keyId);
    setPermissions(key?.permissions ? { ...key.permissions } : { ...defaultPermissions });
  };

  const openModelReplacement = (keyId: string) => {
    const key = keys.find((item) => item.id === keyId);
    setModelKeyId(keyId);
    setSelectedModels([...(key?.model_ids || [])]);
  };

  const closePermissionReplacement = () => {
    setPermissionKeyId("");
    setPermissions({ ...defaultPermissions });
  };

  return (
    <div className="space-y-5">
      <header>
        <h1 className="text-2xl font-bold">Virtual Keys</h1>
      </header>

      {error && <div className="rounded-md border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">{error}</div>}
      {oneTimeKey && (
        <div className="rounded-md border border-amber-300 bg-amber-50 px-4 py-3 text-sm text-amber-900">
          <div className="font-medium">One-time key value</div>
          <div className="mt-1 break-all font-mono">{oneTimeKey}</div>
        </div>
      )}

      <section className="rounded-lg border border-slate-200 bg-white p-4">
        <form className="grid gap-3 md:grid-cols-[1fr_1fr_auto]" onSubmit={handleCreate}>
          <select className={inputClass} value={form.user_id} onChange={(e) => setForm({ ...form, user_id: e.target.value })} required>
            <option value="">Select user</option>
            {users.map((user) => (
              <option key={user.id} value={user.id}>{user.username}</option>
            ))}
          </select>
          <input className={inputClass} placeholder="Key name" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} required />
          <button className={buttonClass} type="submit">Create key</button>
        </form>
      </section>

      <section className="overflow-hidden rounded-lg border border-slate-200 bg-white">
        <div className="overflow-x-auto">
          <table className="w-full min-w-[900px] text-left text-sm">
            <thead className="border-b bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
              <tr>
                <th className="px-4 py-3">Name</th>
                <th className="px-4 py-3">Owner</th>
                <th className="px-4 py-3">Masked key</th>
                <th className="px-4 py-3">Status</th>
                <th className="px-4 py-3">Created</th>
                <th className="px-4 py-3 text-right">Actions</th>
              </tr>
            </thead>
            <tbody>
              {keys.map((key) => (
                <tr key={key.id} className="border-b last:border-0">
                  <td className="px-4 py-3 font-medium">{key.name}</td>
                  <td className="px-4 py-3">{userById.get(key.user_id) || key.user_id}</td>
                  <td className="px-4 py-3 font-mono">{key.masked_key}</td>
                  <td className="px-4 py-3">{key.status}</td>
                  <td className="px-4 py-3">{new Date(key.created_at).toLocaleString()}</td>
                  <td className="px-4 py-3">
                    <div className="flex flex-wrap justify-end gap-2">
                      <button type="button" className={secondaryButtonClass} onClick={() => openPermissionReplacement(key.id)}>Replace permissions</button>
                      <button type="button" className={secondaryButtonClass} onClick={() => openModelReplacement(key.id)}>Replace models</button>
                      <button type="button" className={secondaryButtonClass} onClick={() => confirmRotate(key)} disabled={key.status !== "active"}>Rotate</button>
                      <button type="button" className={dangerButtonClass} onClick={() => confirmStatus(key, "disabled")}>Disable</button>
                      <button type="button" className={dangerButtonClass} onClick={() => confirmStatus(key, "revoked")}>Revoke</button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      {permissionKeyId && (
        <section className="rounded-lg border border-slate-200 bg-white p-4">
          <h2 className="mb-1 text-base font-semibold">Replace permissions</h2>
          <p className="mb-3 text-xs text-slate-500">Current key permissions are prefilled.</p>
          <form className="grid gap-3 md:grid-cols-3 xl:grid-cols-6" onSubmit={requestPermissionReplacement}>
            <input className={inputClass} type="number" min="1" value={permissions.rpm_limit} onChange={(e) => setPermissions({ ...permissions, rpm_limit: Number(e.target.value) })} aria-label="RPM limit" />
            <input className={inputClass} type="number" min="1" value={permissions.tpm_limit} onChange={(e) => setPermissions({ ...permissions, tpm_limit: Number(e.target.value) })} aria-label="TPM limit" />
            <input className={inputClass} type="number" min="1" value={permissions.max_concurrent} onChange={(e) => setPermissions({ ...permissions, max_concurrent: Number(e.target.value) })} aria-label="Max concurrent" />
            <input className={inputClass} type="number" min="1" value={permissions.max_output_tokens} onChange={(e) => setPermissions({ ...permissions, max_output_tokens: Number(e.target.value) })} aria-label="Max output tokens" />
            <label className="flex items-center gap-2 text-sm text-slate-700">
              <input type="checkbox" checked={permissions.allow_streaming} onChange={(e) => setPermissions({ ...permissions, allow_streaming: e.target.checked })} />
              Streaming
            </label>
            <div className="flex gap-2">
              <button type="submit" className={buttonClass}>Replace</button>
              <button type="button" className={secondaryButtonClass} onClick={closePermissionReplacement}>Cancel</button>
            </div>
          </form>
        </section>
      )}

      {modelKeyId && (
        <section className="rounded-lg border border-slate-200 bg-white p-4">
          <h2 className="mb-1 text-base font-semibold">Replace model whitelist</h2>
          <p className="mb-3 text-xs text-slate-500">
            {selectedModels.length === 0
              ? "No explicit models selected. This key allows all enabled models."
              : "Current explicit model whitelist is preselected."}
          </p>
          <form className="space-y-3" onSubmit={requestModelReplacement}>
            <div className="grid gap-2 md:grid-cols-2 xl:grid-cols-3">
              {models.filter((model) => model.is_enabled).map((model) => (
                <label key={model.id} className="flex items-center gap-2 rounded-md border border-slate-200 px-3 py-2 text-sm">
                  <input type="checkbox" checked={selectedModels.includes(model.id)} onChange={() => toggleModel(model.id)} />
                  <span>{model.platform_name}</span>
                </label>
              ))}
            </div>
            <p className="text-xs text-slate-500">Leaving all models unselected replaces the whitelist with an empty list, which allows all enabled models.</p>
            <div className="flex gap-2">
              <button type="submit" className={buttonClass}>Replace whitelist</button>
              <button type="button" className={secondaryButtonClass} onClick={() => setModelKeyId("")}>Cancel</button>
            </div>
          </form>
        </section>
      )}

      <ConfirmDialog
        open={pendingAction !== null}
        title={pendingAction?.title || ""}
        message={pendingAction?.message || ""}
        confirmLabel={pendingAction?.label || "Confirm"}
        variant={pendingAction?.variant || "default"}
        onConfirm={() => void runConfirmed()}
        onCancel={() => setPendingAction(null)}
      />
    </div>
  );
}
