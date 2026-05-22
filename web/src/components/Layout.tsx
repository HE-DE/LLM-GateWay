import { NavLink, Outlet, useNavigate } from "react-router-dom";

const navItems = [
  { to: "/", label: "Dashboard" },
  { to: "/users", label: "Users" },
  { to: "/keys", label: "Keys" },
  { to: "/providers", label: "Providers" },
  { to: "/models", label: "Models" },
  { to: "/budgets", label: "Budgets" },
  { to: "/usage", label: "Usage" },
  { to: "/exports", label: "Exports" },
  { to: "/audit", label: "Audit" },
  { to: "/settings", label: "Settings" },
];

export default function Layout() {
  const navigate = useNavigate();
  const username = localStorage.getItem("username") || "Admin";

  const handleLogout = () => {
    localStorage.removeItem("token");
    localStorage.removeItem("username");
    navigate("/login");
  };

  return (
    <div className="min-h-screen bg-slate-50 text-slate-950">
      <aside className="fixed inset-y-0 left-0 hidden w-60 border-r border-slate-200 bg-white lg:block">
        <div className="border-b border-slate-200 px-5 py-4">
          <div className="text-base font-semibold">LLM Gateway</div>
          <div className="text-xs text-slate-500">Admin Console</div>
        </div>
        <nav className="px-3 py-3">
          {navItems.map((item) => (
            <NavLink
              key={item.to}
              to={item.to}
              end={item.to === "/"}
              className={({ isActive }) =>
                [
                  "mb-1 block rounded-md px-3 py-2 text-sm font-medium",
                  isActive ? "bg-slate-900 text-white" : "text-slate-600 hover:bg-slate-100 hover:text-slate-950",
                ].join(" ")
              }
            >
              {item.label}
            </NavLink>
          ))}
        </nav>
      </aside>

      <div className="lg:pl-60">
        <header className="sticky top-0 z-10 border-b border-slate-200 bg-white">
          <div className="flex min-h-14 items-center justify-between gap-4 px-4 lg:px-6">
            <nav className="flex gap-2 overflow-x-auto py-2 lg:hidden">
              {navItems.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end={item.to === "/"}
                  className={({ isActive }) =>
                    [
                      "whitespace-nowrap rounded-md px-3 py-2 text-sm font-medium",
                      isActive ? "bg-slate-900 text-white" : "text-slate-600 hover:bg-slate-100",
                    ].join(" ")
                  }
                >
                  {item.label}
                </NavLink>
              ))}
            </nav>
            <div className="ml-auto flex items-center gap-3">
              <span className="max-w-40 truncate text-sm text-slate-600">{username}</span>
              <button
                type="button"
                className="rounded-md border border-slate-300 px-3 py-2 text-sm font-medium hover:bg-slate-50"
                onClick={handleLogout}
              >
                Logout
              </button>
            </div>
          </div>
        </header>
        <main className="px-4 py-5 lg:px-6">
          <Outlet />
        </main>
      </div>
    </div>
  );
}
