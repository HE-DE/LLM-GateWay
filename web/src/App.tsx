import { BrowserRouter, Routes, Route, Navigate } from "react-router-dom";
import Layout from "./components/Layout";
import Login from "./pages/Login";
import Dashboard from "./pages/Dashboard";
import Users from "./pages/Users";
import Keys from "./pages/Keys";
import Providers from "./pages/Providers";
import Models from "./pages/Models";
import Budgets from "./pages/Budgets";
import Usage from "./pages/Usage";
import Exports from "./pages/Exports";
import Audit from "./pages/Audit";
import Settings from "./pages/Settings";

function PrivateRoute({ children }: { children: React.ReactNode }) {
  const token = localStorage.getItem("token");
  if (!token || tokenExpired(token)) {
    localStorage.removeItem("token");
    localStorage.removeItem("username");
    return <Navigate to="/login" />;
  }
  return <>{children}</>;
}

function tokenExpired(token: string) {
  try {
    const payload = JSON.parse(atob(token.split(".")[1] || ""));
    return typeof payload.exp === "number" && payload.exp * 1000 <= Date.now();
  } catch {
    return true;
  }
}

export default function App() {
  return (
    <BrowserRouter>
      <Routes>
        <Route path="/login" element={<Login />} />
        <Route
          element={
            <PrivateRoute>
              <Layout />
            </PrivateRoute>
          }
        >
          <Route path="/" element={<Dashboard />} />
          <Route path="/users" element={<Users />} />
          <Route path="/keys" element={<Keys />} />
          <Route path="/providers" element={<Providers />} />
          <Route path="/models" element={<Models />} />
          <Route path="/budgets" element={<Budgets />} />
          <Route path="/usage" element={<Usage />} />
          <Route path="/exports" element={<Exports />} />
          <Route path="/audit" element={<Audit />} />
          <Route path="/settings" element={<Settings />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Route>
      </Routes>
    </BrowserRouter>
  );
}
