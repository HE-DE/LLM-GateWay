import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { getTodayUsage, type TodayUsage } from "../api/client";

export default function Dashboard() {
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

  return (
    <div>
      <h1 className="mb-6 text-2xl font-semibold">Dashboard</h1>
      <div className="mb-6 grid gap-3 md:grid-cols-4">
        <Stat label="Requests" value={usage?.request_count ?? "0"} />
        <Stat label="Tokens" value={usage?.total_tokens ?? "0"} />
        <Stat label="Estimated" value={usage?.estimated_count ?? "0"} />
        <Stat label="Cost micros" value={usage?.internal_cost_micros ?? "0"} />
      </div>

      <div className="grid gap-4 md:grid-cols-2">
        <Link className="rounded-lg border border-slate-200 bg-white p-5 hover:border-slate-400" to="/users">
          <h2 className="mb-2 text-base font-semibold">Users</h2>
          <p className="text-sm text-slate-600">Create users and review account status.</p>
        </Link>
        <Link className="rounded-lg border border-slate-200 bg-white p-5 hover:border-slate-400" to="/keys">
          <h2 className="mb-2 text-base font-semibold">Virtual Keys</h2>
          <p className="text-sm text-slate-600">Create keys and inspect masked key status.</p>
        </Link>
      </div>
    </div>
  );
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-lg border border-slate-200 bg-white p-4">
      <div className="text-xs font-medium uppercase text-slate-500">{label}</div>
      <div className="mt-2 text-xl font-semibold">{value}</div>
    </div>
  );
}
