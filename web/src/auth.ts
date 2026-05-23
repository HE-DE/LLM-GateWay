export type Session = {
  token: string;
  userId: string;
  username: string;
  roles: string[];
  exp?: number;
};

type Claims = {
  user_id?: string;
  username?: string;
  roles?: string[];
  exp?: number;
};

export function storeSession(data: { token: string; username?: string; user_id?: string }) {
  localStorage.setItem("token", data.token);
  const claims = decodeToken(data.token);
  localStorage.setItem("username", data.username || claims?.username || "");
  localStorage.setItem("user_id", data.user_id || claims?.user_id || "");
}

export function clearSession() {
  localStorage.removeItem("token");
  localStorage.removeItem("username");
  localStorage.removeItem("user_id");
}

export function getSession(): Session | null {
  const token = localStorage.getItem("token");
  if (!token) {
    return null;
  }
  const claims = decodeToken(token);
  if (!claims) {
    return null;
  }
  return {
    token,
    userId: claims.user_id || localStorage.getItem("user_id") || "",
    username: claims.username || localStorage.getItem("username") || "用户",
    roles: claims.roles || [],
    exp: claims.exp,
  };
}

export function tokenExpired(session: Session | null) {
  return !session || (typeof session.exp === "number" && session.exp * 1000 <= Date.now());
}

export function isAdminSession(session: Session | null) {
  return Boolean(session?.roles.some((role) => role === "super_admin" || role === "admin"));
}

function decodeToken(token: string): Claims | null {
  try {
    const payload = token.split(".")[1] || "";
    const base64 = payload.replace(/-/g, "+").replace(/_/g, "/").padEnd(Math.ceil(payload.length / 4) * 4, "=");
    return JSON.parse(atob(base64)) as Claims;
  } catch {
    return null;
  }
}
