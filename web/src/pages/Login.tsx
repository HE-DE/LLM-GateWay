import { useState } from "react";
import { useNavigate } from "react-router-dom";

import { storeSession } from "../auth";

export default function Login() {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const navigate = useNavigate();

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    try {
      const res = await fetch("/api/admin/login", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ username, password }),
      });
      if (!res.ok) {
        setError("用户名或密码不正确");
        return;
      }
      const data = await res.json();
      storeSession(data);
      navigate("/");
    } catch {
      setError("网络异常，请稍后重试");
    }
  };

  return (
    <div className="flex min-h-screen items-center justify-center bg-[#f3f7fb] px-4">
      <div className="w-full max-w-md rounded-[28px] bg-white p-8 shadow-sm">
        <div className="mb-8">
          <div className="mb-4 flex h-12 w-12 items-center justify-center rounded-2xl bg-emerald-500 text-base font-bold text-white">
            L
          </div>
          <h1 className="text-2xl font-bold text-slate-950">登录 LLM Gateway</h1>
          <p className="mt-2 text-sm text-slate-500">管理员和普通用户使用同一入口，登录后按权限展示功能。</p>
        </div>
        <form onSubmit={handleSubmit} className="space-y-4">
          <input
            className="w-full rounded-2xl border border-slate-200 bg-slate-50 px-4 py-3 text-sm outline-none transition focus:border-emerald-400 focus:bg-white focus:ring-2 focus:ring-emerald-100"
            placeholder="用户名"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
          />
          <input
            type="password"
            className="w-full rounded-2xl border border-slate-200 bg-slate-50 px-4 py-3 text-sm outline-none transition focus:border-emerald-400 focus:bg-white focus:ring-2 focus:ring-emerald-100"
            placeholder="密码"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
          {error && <p className="rounded-2xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}
          <button
            type="submit"
            className="w-full rounded-2xl bg-emerald-500 py-3 text-sm font-semibold text-white transition hover:bg-emerald-600"
          >
            登录
          </button>
        </form>
      </div>
    </div>
  );
}
