import { useCallback, useEffect, useState } from "react";

import { listSettings, updateSetting, type SystemSetting } from "../api/client";
import ConfirmDialog from "../components/ConfirmDialog";

const inputClass = "rounded-md border border-slate-300 px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-slate-400";
const secondaryButtonClass = "rounded-md border border-slate-300 px-3 py-2 text-sm font-medium hover:bg-slate-50";

type EditState = {
  setting: SystemSetting;
  valueText: string;
  reason: string;
};

export default function Settings() {
  const [settings, setSettings] = useState<SystemSetting[]>([]);
  const [editing, setEditing] = useState<EditState | null>(null);
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [error, setError] = useState("");

  const loadSettings = useCallback(async () => {
    setError("");
    try {
      setSettings(await listSettings());
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load settings");
    }
  }, []);

  useEffect(() => {
    const timeout = window.setTimeout(() => {
      void loadSettings();
    }, 0);
    return () => window.clearTimeout(timeout);
  }, [loadSettings]);

  const startEdit = (setting: SystemSetting) => {
    setError("");
    setConfirmOpen(false);
    setEditing({
      setting,
      valueText: JSON.stringify(setting.config_value, null, 2),
      reason: "",
    });
  };

  const requestSave = (event: React.FormEvent) => {
    event.preventDefault();
    if (!editing) {
      return;
    }
    if (!editing.reason.trim()) {
      setError("Reason is required.");
      return;
    }
    try {
      JSON.parse(editing.valueText);
    } catch {
      setError("Setting value must be valid JSON.");
      return;
    }
    setError("");
    setConfirmOpen(true);
  };

  const confirmSave = async () => {
    if (!editing) {
      return;
    }
    setError("");
    try {
      await updateSetting(editing.setting.config_key, {
        config_value: JSON.parse(editing.valueText),
        expected_version: editing.setting.version,
        reason: editing.reason.trim(),
      });
      setEditing(null);
      setConfirmOpen(false);
      await loadSettings();
    } catch (err) {
      const message = err instanceof Error ? err.message : "Failed to update setting";
      setError(message === "setting_version_conflict" ? "Setting was changed by another admin. Refresh and retry with the latest version." : message);
      setConfirmOpen(false);
    }
  };

  return (
    <div className="space-y-5">
      <header className="flex items-center justify-between gap-3">
        <h1 className="text-2xl font-bold">Settings</h1>
        <button type="button" className={secondaryButtonClass} onClick={() => void loadSettings()}>
          Refresh
        </button>
      </header>

      {error && <div className="rounded-md border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">{error}</div>}

      <section className="overflow-hidden rounded-lg border border-slate-200 bg-white">
        <div className="overflow-x-auto">
          <table className="w-full min-w-[950px] text-left text-sm">
            <thead className="border-b bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
              <tr>
                <th className="px-4 py-3">Key</th>
                <th className="px-4 py-3">Value</th>
                <th className="px-4 py-3">Version</th>
                <th className="px-4 py-3">Updated</th>
                <th className="px-4 py-3">Description</th>
                <th className="px-4 py-3 text-right">Actions</th>
              </tr>
            </thead>
            <tbody>
              {settings.map((setting) => (
                <tr key={setting.config_key} className="border-b last:border-0">
                  <td className="px-4 py-3 font-medium">{setting.config_key}</td>
                  <td className="px-4 py-3 max-w-72 truncate font-mono text-xs">{displayValue(setting)}</td>
                  <td className="px-4 py-3">{setting.version}</td>
                  <td className="px-4 py-3 whitespace-nowrap">{formatDate(setting.updated_at)}</td>
                  <td className="px-4 py-3 text-slate-600">{setting.description}</td>
                  <td className="px-4 py-3 text-right">
                    <button type="button" className={secondaryButtonClass} onClick={() => startEdit(setting)}>
                      Edit
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      {editing && (
        <section className="rounded-lg border border-slate-200 bg-white p-4">
          <form className="space-y-3" onSubmit={requestSave}>
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div>
                <h2 className="text-base font-semibold">{editing.setting.config_key}</h2>
                <div className="text-sm text-slate-500">Expected version {editing.setting.version}</div>
              </div>
              <button type="button" className={secondaryButtonClass} onClick={() => setEditing(null)}>
                Cancel
              </button>
            </div>
            <textarea
              className={`${inputClass} min-h-36 w-full font-mono`}
              value={editing.valueText}
              onChange={(event) => setEditing({ ...editing, valueText: event.target.value })}
              required
            />
            <input
              className={`${inputClass} w-full`}
              placeholder="Reason"
              value={editing.reason}
              onChange={(event) => setEditing({ ...editing, reason: event.target.value })}
              required
            />
            <button type="submit" className="rounded-md bg-slate-900 px-3 py-2 text-sm font-medium text-white hover:bg-slate-800">
              Update setting
            </button>
          </form>
        </section>
      )}

      <ConfirmDialog
        open={confirmOpen}
        title="Update setting"
        message={`Update ${editing?.setting.config_key || "this setting"} using expected version ${editing?.setting.version || ""}?`}
        confirmLabel="Update"
        onConfirm={() => void confirmSave()}
        onCancel={() => setConfirmOpen(false)}
      />
    </div>
  );
}

function formatDate(value: string) {
  return new Date(value).toLocaleString();
}

function displayValue(setting: SystemSetting) {
  if (sensitiveSettingKey(setting.config_key)) {
    return "configured";
  }
  return JSON.stringify(setting.config_value);
}

function sensitiveSettingKey(key: string) {
  const normalized = key.toLowerCase();
  return ["directory", "path", "root", "location", "prefix"].some((token) => normalized.includes(token));
}
