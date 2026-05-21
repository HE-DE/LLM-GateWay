import { useEffect, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { getTodayUsage, type TodayUsage } from "../api/client";

export default function Dashboard() {
  const navigate = useNavigate();
  const username = localStorage.getItem("username");
  const [usage, setUsage] = useState<TodayUsage | null>(null);

  useEffect(() => {
    getTodayUsage()
      .then(setUsage)
      .catch(() => {
        setUsage({
          request_count: "0",
          total_tokens: "0",
          estimated_count: "0",
          internal_cost_micros: "0",
        });
      });
  }, []);

  const handleLogout = () => {
    localStorage.removeItem("token");
    localStorage.removeItem("username");
    navigate("/login");
  };

  return (
    <div className="min-h-screen bg-slate-50 p-6 text-slate-950">
      <header className="mb-6 flex items-center justify-between">
        <h1 className="text-2xl font-bold">LLM Gateway Admin</h1>
        <div className="flex items-center gap-4">
          <span className="text-sm text-slate-600">{username}</span>
          <button
            className="rounded border border-slate-300 px-4 py-2 text-sm hover:bg-white"
            onClick={handleLogout}
          >
            Logout
          </button>
        </div>
      </header>

      <div className="mb-6 grid gap-3 md:grid-cols-4">
        <Stat label="Requests" value={usage?.request_count ?? "0"} />
        <Stat label="Tokens" value={usage?.total_tokens ?? "0"} />
        <Stat label="Estimated" value={usage?.estimated_count ?? "0"} />
        <Stat label="Cost micros" value={usage?.internal_cost_micros ?? "0"} />
      </div>

      <div className="grid gap-4 md:grid-cols-2">
        <Link className="rounded border border-slate-200 bg-white p-5 hover:border-slate-400" to="/users">
          <h2 className="mb-2 text-base font-semibold">Users</h2>
          <p className="text-sm text-slate-600">Create users and review account status.</p>
        </Link>
        <Link className="rounded border border-slate-200 bg-white p-5 hover:border-slate-400" to="/keys">
          <h2 className="mb-2 text-base font-semibold">Virtual Keys</h2>
          <p className="text-sm text-slate-600">Create keys and inspect masked key status.</p>
        </Link>
      </div>
    </div>
  );
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded border border-slate-200 bg-white p-4">
      <div className="text-xs font-medium uppercase text-slate-500">{label}</div>
      <div className="mt-2 text-xl font-semibold">{value}</div>
    </div>
  );
}
