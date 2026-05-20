import { useEffect, useState } from "react";
import { Link } from "react-router-dom";

import { api } from "../api/client";

type User = {
  id: string;
  username: string;
};

type VirtualKey = {
  id: string;
  user_id: string;
  name: string;
  masked_key: string;
  status: string;
  created_at: string;
};

export default function Keys() {
  const [users, setUsers] = useState<User[]>([]);
  const [keys, setKeys] = useState<VirtualKey[]>([]);
  const [error, setError] = useState("");
  const [newKey, setNewKey] = useState("");
  const [form, setForm] = useState({ user_id: "", name: "" });

  const loadData = async () => {
    setError("");
    try {
      const [loadedUsers, loadedKeys] = await Promise.all([
        api.get("/users") as Promise<User[]>,
        api.get("/keys") as Promise<VirtualKey[]>,
      ]);
      setUsers(loadedUsers);
      setKeys(loadedKeys);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load keys");
    }
  };

  useEffect(() => {
    void loadData();
  }, []);

  const createKey = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    setNewKey("");
    try {
      const created = (await api.post("/keys", form)) as { key: string };
      setNewKey(created.key);
      setForm({ user_id: "", name: "" });
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to create key");
    }
  };

  return (
    <div className="min-h-screen bg-slate-50 p-6 text-slate-950">
      <header className="mb-6 flex items-center justify-between">
        <h1 className="text-2xl font-bold">Virtual Keys</h1>
        <Link className="text-sm text-slate-600 hover:text-slate-950" to="/">
          Dashboard
        </Link>
      </header>

      {error && (
        <div className="mb-4 rounded border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">
          {error}
        </div>
      )}
      {newKey && (
        <div className="mb-4 rounded border border-amber-300 bg-amber-50 px-4 py-3 text-sm text-amber-900">
          New key: <span className="font-mono">{newKey}</span>
        </div>
      )}

      <section className="mb-4 rounded border border-slate-200 bg-white p-4">
        <form className="grid gap-2" onSubmit={createKey}>
          <select
            className="rounded border border-slate-300 px-3 py-2 text-sm"
            value={form.user_id}
            onChange={(e) => setForm({ ...form, user_id: e.target.value })}
          >
            <option value="">Select user</option>
            {users.map((user) => (
              <option key={user.id} value={user.id}>
                {user.username}
              </option>
            ))}
          </select>
          <input
            className="rounded border border-slate-300 px-3 py-2 text-sm"
            placeholder="Key name"
            value={form.name}
            onChange={(e) => setForm({ ...form, name: e.target.value })}
          />
          <button className="rounded bg-slate-900 px-3 py-2 text-sm font-medium text-white">
            Create key
          </button>
        </form>
      </section>

      <section className="rounded border border-slate-200 bg-white p-4">
        <table className="w-full text-left text-sm">
          <thead className="border-b text-slate-500">
            <tr>
              <th className="py-2">Name</th>
              <th className="py-2">Key</th>
              <th className="py-2">Status</th>
              <th className="py-2">Created</th>
            </tr>
          </thead>
          <tbody>
            {keys.map((key) => (
              <tr key={key.id} className="border-b last:border-0">
                <td className="py-2 font-medium">{key.name}</td>
                <td className="py-2 font-mono">{key.masked_key}</td>
                <td className="py-2">{key.status}</td>
                <td className="py-2">{new Date(key.created_at).toLocaleString()}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>
    </div>
  );
}
