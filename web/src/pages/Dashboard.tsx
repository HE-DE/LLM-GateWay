import { Link, useNavigate } from "react-router-dom";

export default function Dashboard() {
  const navigate = useNavigate();
  const username = localStorage.getItem("username");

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
