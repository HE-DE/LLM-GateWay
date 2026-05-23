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
import { clearSession, getSession, isAdminSession, tokenExpired } from "./auth";

function PrivateRoute({ children }: { children: React.ReactNode }) {
  const session = getSession();
  if (tokenExpired(session)) {
    clearSession();
    return <Navigate to="/login" />;
  }
  return <>{children}</>;
}

function AdminRoute({ children }: { children: React.ReactNode }) {
  if (!isAdminSession(getSession())) {
    return <Navigate to="/usage" replace />;
  }
  return <>{children}</>;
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
          <Route path="/users" element={<AdminRoute><Users /></AdminRoute>} />
          <Route path="/keys" element={<AdminRoute><Keys /></AdminRoute>} />
          <Route path="/providers" element={<AdminRoute><Providers /></AdminRoute>} />
          <Route path="/models" element={<AdminRoute><Models /></AdminRoute>} />
          <Route path="/budgets" element={<AdminRoute><Budgets /></AdminRoute>} />
          <Route path="/usage" element={<Usage />} />
          <Route path="/exports" element={<AdminRoute><Exports /></AdminRoute>} />
          <Route path="/audit" element={<AdminRoute><Audit /></AdminRoute>} />
          <Route path="/settings" element={<AdminRoute><Settings /></AdminRoute>} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Route>
      </Routes>
    </BrowserRouter>
  );
}
