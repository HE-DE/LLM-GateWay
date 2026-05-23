import { NavLink, Outlet, useNavigate } from "react-router-dom";

import { clearSession, getSession, isAdminSession } from "../auth";

const adminNavItems = [
  { to: "/", label: "仪表盘", icon: "grid" },
  { to: "/users", label: "用户管理", icon: "users" },
  { to: "/keys", label: "Key 管理", icon: "key" },
  { to: "/providers", label: "供应商", icon: "cloud" },
  { to: "/models", label: "模型与价格", icon: "box" },
  { to: "/budgets", label: "预算策略", icon: "wallet" },
  { to: "/usage", label: "API 日志", icon: "chart" },
  { to: "/exports", label: "导出任务", icon: "download" },
  { to: "/audit", label: "审计日志", icon: "shield" },
  { to: "/settings", label: "系统设置", icon: "settings" },
];

const userNavItems = [
  { to: "/", label: "仪表盘", icon: "grid" },
  { to: "/usage", label: "API 日志", icon: "chart" },
];

export default function Layout() {
  const navigate = useNavigate();
  const session = getSession();
  const isAdmin = isAdminSession(session);
  const username = session?.username || "用户";
  const roleLabel = isAdmin ? "管理员" : "普通用户";
  const navItems = isAdmin ? adminNavItems : userNavItems;

  const handleLogout = () => {
    clearSession();
    navigate("/login");
  };

  return (
    <div className="min-h-screen bg-[#f3f7fb] text-slate-950">
      <aside className="fixed inset-y-0 left-0 hidden w-64 bg-[#eef5fb] px-4 py-5 lg:block">
        <div className="mb-6 flex items-center gap-3 px-2">
          <div className="flex h-10 w-10 items-center justify-center rounded-2xl bg-emerald-500 text-sm font-bold text-white shadow-sm">
            L
          </div>
          <div>
            <div className="text-base font-semibold">LLM Gateway</div>
            <div className="text-xs text-slate-500">智能网关控制台</div>
          </div>
        </div>
        <nav className="space-y-1">
          {navItems.map((item) => (
            <NavLink
              key={item.to}
              to={item.to}
              end={item.to === "/"}
              className={({ isActive }) =>
                [
                  "flex items-center gap-3 rounded-2xl px-3 py-3 text-sm font-medium transition",
                  isActive ? "bg-white text-slate-950 shadow-sm" : "text-slate-600 hover:bg-white/70 hover:text-slate-950",
                ].join(" ")
              }
            >
              {({ isActive }) => (
                <>
                  <span className={["flex h-8 w-8 items-center justify-center rounded-xl", isActive ? "bg-emerald-100 text-emerald-700" : "bg-white/70 text-slate-400"].join(" ")}>
                    <NavIcon name={item.icon} />
                  </span>
                  <span>{item.label}</span>
                </>
              )}
            </NavLink>
          ))}
        </nav>
      </aside>

      <div className="lg:pl-64">
        <header className="sticky top-0 z-10 border-b border-white/70 bg-[#f3f7fb]/95 backdrop-blur">
          <div className="flex min-h-20 items-center justify-between gap-4 px-4 lg:px-8">
            <nav className="flex gap-2 overflow-x-auto py-3 lg:hidden">
              {navItems.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end={item.to === "/"}
                  className={({ isActive }) =>
                    [
                      "whitespace-nowrap rounded-2xl px-3 py-2 text-sm font-medium transition",
                      isActive ? "bg-white text-slate-950 shadow-sm" : "text-slate-600 hover:bg-white/70",
                    ].join(" ")
                  }
                >
                  {item.label}
                </NavLink>
              ))}
            </nav>
            <div className="ml-auto flex min-w-0 items-center gap-3 rounded-3xl bg-white px-3 py-2 shadow-sm">
              <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-2xl bg-slate-100 text-sm font-semibold text-slate-700">
                {username.slice(0, 1).toUpperCase()}
              </div>
              <div className="min-w-0">
                <div className="max-w-40 truncate text-sm font-semibold text-slate-900">{username}</div>
                <div className="text-xs text-slate-500">{roleLabel}</div>
              </div>
              <button
                type="button"
                className="rounded-2xl px-3 py-2 text-sm font-medium text-red-600 transition hover:bg-red-50"
                onClick={handleLogout}
              >
                退出
              </button>
            </div>
          </div>
        </header>
        <main className="px-4 py-6 lg:px-8">
          <Outlet />
        </main>
      </div>
    </div>
  );
}

function NavIcon({ name }: { name: string }) {
  switch (name) {
    case "grid":
      return (
        <svg viewBox="0 0 24 24" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth="2">
          <path d="M4 4h6v6H4zM14 4h6v6h-6zM4 14h6v6H4zM14 14h6v6h-6z" />
        </svg>
      );
    case "users":
      return (
        <svg viewBox="0 0 24 24" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth="2">
          <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" />
          <circle cx="9" cy="7" r="4" />
          <path d="M22 21v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75" />
        </svg>
      );
    case "key":
      return (
        <svg viewBox="0 0 24 24" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth="2">
          <circle cx="7.5" cy="15.5" r="4.5" />
          <path d="m10.5 12.5 8-8M15 5l4 4M17 7l-2 2" />
        </svg>
      );
    case "chart":
      return (
        <svg viewBox="0 0 24 24" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth="2">
          <path d="M4 19V5M4 19h16M8 16v-5M12 16V8M16 16v-3" />
        </svg>
      );
    case "wallet":
      return (
        <svg viewBox="0 0 24 24" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth="2">
          <path d="M3 7h18v13H3zM16 12h5M6 7V5h12v2" />
        </svg>
      );
    case "download":
      return (
        <svg viewBox="0 0 24 24" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth="2">
          <path d="M12 3v12M7 10l5 5 5-5M5 21h14" />
        </svg>
      );
    case "shield":
      return (
        <svg viewBox="0 0 24 24" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth="2">
          <path d="M12 3 5 6v5c0 5 3 8 7 10 4-2 7-5 7-10V6z" />
        </svg>
      );
    case "settings":
      return (
        <svg viewBox="0 0 24 24" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth="2">
          <circle cx="12" cy="12" r="3" />
          <path d="M19.4 15a7.8 7.8 0 0 0 .1-1l2-1.5-2-3.5-2.4 1a7 7 0 0 0-1.7-1L15 6.5h-4L10.6 9a7 7 0 0 0-1.7 1l-2.4-1-2 3.5 2 1.5a7.8 7.8 0 0 0 .1 1l-2 1.5 2 3.5 2.4-1a7 7 0 0 0 1.7 1l.4 2.5h4l.4-2.5a7 7 0 0 0 1.7-1l2.4 1 2-3.5z" />
        </svg>
      );
    case "cloud":
      return (
        <svg viewBox="0 0 24 24" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth="2">
          <path d="M17.5 19H8a5 5 0 1 1 .9-9.9 6 6 0 0 1 11.3 2.7A3.8 3.8 0 0 1 17.5 19z" />
        </svg>
      );
    default:
      return (
        <svg viewBox="0 0 24 24" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth="2">
          <path d="M4 5h16M4 12h16M4 19h16" />
        </svg>
      );
  }
}
