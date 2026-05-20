import { useEffect, useState } from "react";
import { Link } from "react-router-dom";

import { api } from "../api/client";

type User = {
  id: string;
  username: string;
  email: string;
  display_name: string;
  is_active: boolean;
};

export default function Users() {
  const [users, setUsers] = useState<User[]>([]);
  const [error, setError] = useState("");
  const [form, setForm] = useState({
    username: "",
    email: "",
    password: "",
    display_name: "",
  });

  const loadUsers = async () => {
    setError("");
    try {
      setUsers((await api.get("/users")) as User[]);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load users");
    }
  };

  useEffect(() => {
    void loadUsers();
  }, []);

  const createUser = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    try {
      await api.post("/users", form);
      setForm({ username: "", email: "", password: "", display_name: "" });
      await loadUsers();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to create user");
    }
  };

  return (
    <div className="min-h-screen bg-slate-50 p-6 text-slate-950">
      <header className="mb-6 flex items-center justify-between">
        <h1 className="text-2xl font-bold">Users</h1>
        <Link className="text-sm text-slate-600 hover:text-slate-950" to="/">
          Dashboard
        </Link>
      </header>

      {error && (
        <div className="mb-4 rounded border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">
          {error}
        </div>
      )}

      <section className="mb-4 rounded border border-slate-200 bg-white p-4">
        <form className="grid gap-2 md:grid-cols-2" onSubmit={createUser}>
          <input
            className="rounded border border-slate-300 px-3 py-2 text-sm"
            placeholder="Username"
            value={form.username}
            onChange={(e) => setForm({ ...form, username: e.target.value })}
          />
          <input
            className="rounded border border-slate-300 px-3 py-2 text-sm"
            placeholder="Email"
            value={form.email}
            onChange={(e) => setForm({ ...form, email: e.target.value })}
          />
          <input
            className="rounded border border-slate-300 px-3 py-2 text-sm"
            placeholder="Display name"
            value={form.display_name}
            onChange={(e) => setForm({ ...form, display_name: e.target.value })}
          />
          <input
            className="rounded border border-slate-300 px-3 py-2 text-sm"
            placeholder="Password"
            type="password"
            value={form.password}
            onChange={(e) => setForm({ ...form, password: e.target.value })}
          />
          <button className="rounded bg-slate-900 px-3 py-2 text-sm font-medium text-white md:col-span-2">
            Create user
          </button>
        </form>
      </section>

      <section className="rounded border border-slate-200 bg-white p-4">
        <table className="w-full text-left text-sm">
          <thead className="border-b text-slate-500">
            <tr>
              <th className="py-2">Username</th>
              <th className="py-2">Email</th>
              <th className="py-2">Display name</th>
              <th className="py-2">Status</th>
            </tr>
          </thead>
          <tbody>
            {users.map((user) => (
              <tr key={user.id} className="border-b last:border-0">
                <td className="py-2 font-medium">{user.username}</td>
                <td className="py-2">{user.email}</td>
                <td className="py-2">{user.display_name}</td>
                <td className="py-2">{user.is_active ? "active" : "disabled"}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>
    </div>
  );
}
