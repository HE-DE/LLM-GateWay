import { useCallback, useEffect, useState } from "react";

import ConfirmDialog from "../components/ConfirmDialog";
import {
  createUser,
  deleteUser,
  getUser,
  listRoles,
  listUsers,
  replaceUserRoles,
  updateUser,
  type Role,
  type User,
} from "../api/client";

const pageSize = 20;
const inputClass = "rounded-md border border-slate-300 px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-slate-400";
const buttonClass = "rounded-md bg-slate-900 px-3 py-2 text-sm font-medium text-white hover:bg-slate-800";
const secondaryButtonClass = "rounded-md border border-slate-300 px-3 py-2 text-sm font-medium hover:bg-slate-50";
const dangerButtonClass = "rounded-md border border-red-300 px-3 py-2 text-sm font-medium text-red-700 hover:bg-red-50";

function currentUserHasRole(role: string) {
  const token = localStorage.getItem("token");
  if (!token) {
    return false;
  }
  try {
    const payload = token.split(".")[1];
    const base64 = payload.replace(/-/g, "+").replace(/_/g, "/").padEnd(Math.ceil(payload.length / 4) * 4, "=");
    const decoded = JSON.parse(atob(base64)) as { roles?: string[] };
    return decoded.roles?.includes(role) || false;
  } catch {
    return false;
  }
}

export default function Users() {
  const canManageRoles = currentUserHasRole("super_admin");
  const [users, setUsers] = useState<User[]>([]);
  const [roles, setRoles] = useState<Role[]>([]);
  const [offset, setOffset] = useState(0);
  const [error, setError] = useState("");
  const [editingId, setEditingId] = useState("");
  const [deleteTarget, setDeleteTarget] = useState<User | null>(null);
  const [statusTarget, setStatusTarget] = useState<User | null>(null);
  const [form, setForm] = useState({
    username: "",
    email: "",
    password: "",
    display_name: "",
  });
  const [editForm, setEditForm] = useState({
    email: "",
    display_name: "",
    roles: [] as string[],
  });

  const loadData = useCallback(async () => {
    setError("");
    try {
      const loadedUsers = await listUsers({ limit: pageSize, offset });
      const loadedRoles = canManageRoles ? await listRoles() : [];
      setUsers(loadedUsers);
      setRoles(loadedRoles);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load users");
    }
  }, [canManageRoles, offset]);

  useEffect(() => {
    const timeout = window.setTimeout(() => {
      void loadData();
    }, 0);
    return () => window.clearTimeout(timeout);
  }, [loadData]);

  const handleCreate = async (event: React.FormEvent) => {
    event.preventDefault();
    setError("");
    try {
      await createUser(form);
      setForm({ username: "", email: "", password: "", display_name: "" });
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to create user");
    }
  };

  const startEdit = (user: User) => {
    setEditingId(user.id);
    setEditForm({
      email: user.email,
      display_name: user.display_name,
      roles: user.roles || [],
    });
  };

  const saveUser = async (user: User) => {
    setError("");
    try {
      await updateUser(user.id, {
        email: editForm.email,
        display_name: editForm.display_name,
        is_active: user.is_active,
      });
      if (canManageRoles) {
        await replaceUserRoles(user.id, editForm.roles);
      }
      setEditingId("");
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to update user");
    }
  };

  const confirmDelete = async () => {
    if (!deleteTarget) {
      return;
    }
    setError("");
    try {
      await deleteUser(deleteTarget.id);
      setDeleteTarget(null);
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to delete user");
      setDeleteTarget(null);
    }
  };

  const confirmStatusToggle = async () => {
    if (!statusTarget) {
      return;
    }
    setError("");
    try {
      const latest = await getUser(statusTarget.id);
      await updateUser(latest.id, {
        email: latest.email,
        display_name: latest.display_name,
        is_active: !statusTarget.is_active,
      });
      setStatusTarget(null);
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to update user status");
      setStatusTarget(null);
    }
  };

  const toggleRole = (role: string) => {
    setEditForm((current) => ({
      ...current,
      roles: current.roles.includes(role) ? current.roles.filter((item) => item !== role) : [...current.roles, role],
    }));
  };

  return (
    <div className="space-y-5">
      <header>
        <h1 className="text-2xl font-bold">Users</h1>
      </header>

      {error && <div className="rounded-md border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">{error}</div>}

      <section className="rounded-lg border border-slate-200 bg-white p-4">
        <form className="grid gap-3 md:grid-cols-2 xl:grid-cols-5" onSubmit={handleCreate}>
          <input className={inputClass} placeholder="Username" value={form.username} onChange={(e) => setForm({ ...form, username: e.target.value })} required />
          <input className={inputClass} placeholder="Email" type="email" value={form.email} onChange={(e) => setForm({ ...form, email: e.target.value })} required />
          <input className={inputClass} placeholder="Display name" value={form.display_name} onChange={(e) => setForm({ ...form, display_name: e.target.value })} required />
          <input className={inputClass} placeholder="Password" type="password" value={form.password} onChange={(e) => setForm({ ...form, password: e.target.value })} required />
          <button className={buttonClass} type="submit">Create user</button>
        </form>
      </section>

      <section className="overflow-hidden rounded-lg border border-slate-200 bg-white">
        <div className="overflow-x-auto">
          <table className="w-full min-w-[900px] text-left text-sm">
            <thead className="border-b bg-slate-50 text-xs uppercase tracking-wide text-slate-500">
              <tr>
                <th className="px-4 py-3">Username</th>
                <th className="px-4 py-3">Email</th>
                <th className="px-4 py-3">Display name</th>
                <th className="px-4 py-3">Status</th>
                <th className="px-4 py-3">Roles</th>
                <th className="px-4 py-3 text-right">Actions</th>
              </tr>
            </thead>
            <tbody>
              {users.map((user) => {
                const isEditing = editingId === user.id;
                return (
                  <tr key={user.id} className="border-b last:border-0">
                    <td className="px-4 py-3 font-medium">{user.username}</td>
                    <td className="px-4 py-3">
                      {isEditing ? <input className={inputClass} value={editForm.email} onChange={(e) => setEditForm({ ...editForm, email: e.target.value })} /> : user.email}
                    </td>
                    <td className="px-4 py-3">
                      {isEditing ? <input className={inputClass} value={editForm.display_name} onChange={(e) => setEditForm({ ...editForm, display_name: e.target.value })} /> : user.display_name}
                    </td>
                    <td className="px-4 py-3">
                      <span className={user.is_active ? "text-emerald-700" : "text-slate-500"}>{user.is_active ? "active" : "disabled"}</span>
                    </td>
                    <td className="px-4 py-3">
                      {isEditing && canManageRoles ? (
                        <div className="flex flex-wrap gap-2">
                          {roles.map((role) => (
                            <label key={role.id} className="flex items-center gap-1 text-xs text-slate-700">
                              <input type="checkbox" checked={editForm.roles.includes(role.name)} onChange={() => toggleRole(role.name)} />
                              {role.name}
                            </label>
                          ))}
                        </div>
                      ) : (
                        <span className="text-slate-600">{(user.roles || []).join(", ") || "-"}</span>
                      )}
                    </td>
                    <td className="px-4 py-3">
                      <div className="flex justify-end gap-2">
                        {isEditing ? (
                          <>
                            <button type="button" className={buttonClass} onClick={() => void saveUser(user)}>Save</button>
                            <button type="button" className={secondaryButtonClass} onClick={() => setEditingId("")}>Cancel</button>
                          </>
                        ) : (
                          <>
                            <button type="button" className={secondaryButtonClass} onClick={() => startEdit(user)}>Edit</button>
                            <button type="button" className={secondaryButtonClass} onClick={() => setStatusTarget(user)}>{user.is_active ? "Disable" : "Enable"}</button>
                            <button type="button" className={dangerButtonClass} onClick={() => setDeleteTarget(user)}>Delete</button>
                          </>
                        )}
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
        <div className="flex items-center justify-between border-t border-slate-200 px-4 py-3 text-sm">
          <span className="text-slate-500">Showing {users.length === 0 ? "0-0" : `${offset + 1}-${offset + users.length}`}</span>
          <div className="flex gap-2">
            <button type="button" className={secondaryButtonClass} disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - pageSize))}>Previous</button>
            <button type="button" className={secondaryButtonClass} disabled={users.length < pageSize} onClick={() => setOffset(offset + pageSize)}>Next</button>
          </div>
        </div>
      </section>

      <ConfirmDialog
        open={deleteTarget !== null}
        title="Delete user"
        message={`Delete ${deleteTarget?.username || "this user"}? This cannot be undone.`}
        confirmLabel="Delete"
        variant="danger"
        onConfirm={() => void confirmDelete()}
        onCancel={() => setDeleteTarget(null)}
      />
      <ConfirmDialog
        open={statusTarget !== null}
        title={statusTarget?.is_active ? "Disable user" : "Enable user"}
        message={`${statusTarget?.is_active ? "Disable" : "Enable"} ${statusTarget?.username || "this user"}?`}
        confirmLabel={statusTarget?.is_active ? "Disable" : "Enable"}
        variant={statusTarget?.is_active ? "danger" : "default"}
        onConfirm={() => void confirmStatusToggle()}
        onCancel={() => setStatusTarget(null)}
      />
    </div>
  );
}
