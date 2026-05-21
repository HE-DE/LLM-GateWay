const BASE_URL = "/api/admin";

async function request(path: string, options: RequestInit = {}) {
  const token = localStorage.getItem("token");
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    ...(options.headers as Record<string, string>),
  };
  if (token) {
    headers["Authorization"] = `Bearer ${token}`;
  }
  const res = await fetch(`${BASE_URL}${path}`, { ...options, headers });
  if (res.status === 401) {
    localStorage.removeItem("token");
    localStorage.removeItem("username");
    window.location.href = "/login";
  }
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new Error(body.error || `Request failed: ${res.status}`);
  }
  if (res.status === 204) {
    return null;
  }
  return res.json();
}

export const api = {
  get: (path: string) => request(path),
  put: (path: string, body: unknown) =>
    request(path, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  post: (path: string, body: unknown) =>
    request(path, {
      method: "POST",
      body: JSON.stringify(body),
    }),
};

export type TodayUsage = {
  request_count: string;
  total_tokens: string;
  estimated_count: string;
  internal_cost_micros: string;
};

export function getTodayUsage(): Promise<TodayUsage> {
  return api.get("/usage/today");
}
