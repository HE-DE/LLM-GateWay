import { clearSession } from "../auth";

const BASE_URL = "/api/admin";

async function request<T>(path: string, options: RequestInit = {}): Promise<T> {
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
    clearSession();
    window.location.href = "/login";
  }
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new Error(body.error || `Request failed: ${res.status}`);
  }
  if (res.status === 204) {
    return null as T;
  }
  return res.json() as Promise<T>;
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
  delete: (path: string) =>
    request(path, {
      method: "DELETE",
    }),
};

function query(params: Record<string, string | number | boolean | undefined | null>) {
  const search = new URLSearchParams();
  Object.entries(params).forEach(([key, value]) => {
    if (value !== undefined && value !== null && value !== "") {
      search.set(key, String(value));
    }
  });
  const value = search.toString();
  return value ? `?${value}` : "";
}

export type TodayUsage = {
  request_count: string;
  success_count: string;
  error_count: string;
  input_tokens: string;
  output_tokens: string;
  total_tokens: string;
  upstream_cost_micros: string;
  estimated_count: string;
  internal_cost_micros: string;
};

export function getTodayUsage(): Promise<TodayUsage> {
  return request<TodayUsage>("/usage/today");
}

export type Role = {
  id: string;
  name: string;
  description: string;
};

export type User = {
  id: string;
  username: string;
  email: string;
  display_name: string;
  is_active: boolean;
  roles?: string[];
  created_at?: string;
  updated_at?: string;
};

export type CreateUserRequest = {
  username: string;
  email: string;
  password: string;
  display_name: string;
};

export type UpdateUserRequest = {
  email: string;
  display_name: string;
  is_active: boolean;
};

export function listUsers(params: { limit?: number; offset?: number } = {}): Promise<User[]> {
  return request<User[]>(`/users${query(params)}`);
}

export function getUser(id: string): Promise<User> {
  return request<User>(`/users/${id}`);
}

export function createUser(body: CreateUserRequest): Promise<User> {
  return request<User>("/users", { method: "POST", body: JSON.stringify(body) });
}

export function updateUser(id: string, body: UpdateUserRequest): Promise<User> {
  return request<User>(`/users/${id}`, { method: "PUT", body: JSON.stringify(body) });
}

export function deleteUser(id: string): Promise<null> {
  return request<null>(`/users/${id}`, { method: "DELETE" });
}

export function listRoles(): Promise<Role[]> {
  return request<Role[]>("/roles");
}

export function replaceUserRoles(id: string, roles: string[]): Promise<{ user_id: string; roles: string[] }> {
  return request(`/users/${id}/roles`, { method: "PUT", body: JSON.stringify({ roles }) });
}

export type VirtualKey = {
  id: string;
  user_id: string;
  name: string;
  masked_key: string;
  status: string;
  expires_at?: string | null;
  created_at: string;
  permissions?: KeyPermissionRequest;
  model_ids?: string[];
  allows_all_enabled_models?: boolean;
};

export type KeyPermissionRequest = {
  rpm_limit: number;
  tpm_limit: number;
  max_concurrent: number;
  max_output_tokens: number;
  allow_streaming: boolean;
};

export type CreateKeyResponse = VirtualKey & { key: string };

export function listKeys(): Promise<VirtualKey[]> {
  return request<VirtualKey[]>("/keys");
}

export function createKey(body: { user_id: string; name: string }): Promise<CreateKeyResponse> {
  return request<CreateKeyResponse>("/keys", { method: "POST", body: JSON.stringify(body) });
}

export function updateKeyPermissions(id: string, body: KeyPermissionRequest): Promise<KeyPermissionRequest> {
  return request<KeyPermissionRequest>(`/keys/${id}/permissions`, { method: "PUT", body: JSON.stringify(body) });
}

export function updateKeyModels(id: string, model_ids: string[]): Promise<{ id: string; model_ids: string[] }> {
  return request(`/keys/${id}/models`, { method: "PUT", body: JSON.stringify({ model_ids }) });
}

export function rotateKey(id: string, body: { name?: string } = {}): Promise<CreateKeyResponse> {
  return request<CreateKeyResponse>(`/keys/${id}/rotate`, { method: "POST", body: JSON.stringify(body) });
}

export function disableKey(id: string): Promise<VirtualKey> {
  return request<VirtualKey>(`/keys/${id}/disable`, { method: "POST" });
}

export function revokeKey(id: string): Promise<VirtualKey> {
  return request<VirtualKey>(`/keys/${id}/revoke`, { method: "POST" });
}

export type Provider = {
  id: string;
  name: string;
  provider_type: string;
  base_url: string;
  has_api_key: boolean;
  is_enabled: boolean;
  circuit_state: string;
};

export type ProviderRequest = {
  name: string;
  provider_type: string;
  base_url: string;
  api_key_replacement?: string;
  is_enabled: boolean;
  circuit_state: string;
};

export function listProviders(): Promise<Provider[]> {
  return request<Provider[]>("/providers");
}

export function createProvider(body: ProviderRequest): Promise<Provider> {
  return request<Provider>("/providers", { method: "POST", body: JSON.stringify(providerPayload(body)) });
}

export function updateProvider(id: string, body: ProviderRequest): Promise<Provider> {
  return request<Provider>(`/providers/${id}`, { method: "PUT", body: JSON.stringify(providerPayload(body)) });
}

function providerPayload(body: ProviderRequest) {
  return {
    name: body.name,
    provider_type: body.provider_type,
    base_url: body.base_url,
    api_key_encrypted: body.api_key_replacement || "",
    is_enabled: body.is_enabled,
    circuit_state: body.circuit_state,
  };
}

export type Model = {
  id: string;
  provider_id: string;
  platform_name: string;
  upstream_name: string;
  is_enabled: boolean;
  max_context_tokens: number;
  max_output_tokens: number;
};

export type ModelRequest = Omit<Model, "id">;

export function listModels(enabled: "true" | "false" | "all" = "all"): Promise<Model[]> {
  return request<Model[]>(`/models${query({ enabled })}`);
}

export function createModel(body: ModelRequest): Promise<Model> {
  return request<Model>("/models", { method: "POST", body: JSON.stringify(body) });
}

export function updateModel(id: string, body: ModelRequest): Promise<Model> {
  return request<Model>(`/models/${id}`, { method: "PUT", body: JSON.stringify(body) });
}

export function deleteModel(id: string): Promise<null> {
  return request<null>(`/models/${id}`, { method: "DELETE" });
}

export type Price = {
  id: string;
  model_id: string;
  input_price_per_1k: string | number | null;
  output_price_per_1k: string | number | null;
  cache_hit_price_per_1k?: string | number | null;
  cache_miss_price_per_1k?: string | number | null;
  currency: string;
  effective_from: string;
  effective_until?: string | null;
  version: number;
};

export type PriceRequest = {
  model_id: string;
  input_price_per_1k: string;
  output_price_per_1k: string;
  cache_hit_price_per_1k?: string;
  cache_miss_price_per_1k?: string;
  currency?: string;
  effective_from?: string;
  effective_until?: string | null;
  version?: number;
  close_previous?: boolean;
};

export function listPrices(model_id?: string): Promise<Price[]> {
  return request<Price[]>(`/prices${query({ model_id })}`);
}

export function createPrice(body: PriceRequest): Promise<Price> {
  return request<Price>("/prices", { method: "POST", body: JSON.stringify(body) });
}

export type Budget = {
  id: string;
  name: string;
  target_type: string;
  target_id: string | null;
  budget_type: string;
  limit_currency?: string | number | null;
  limit_tokens?: number | null;
  action_on_exceed: string;
  is_active: boolean;
};

export type BudgetRequest = Omit<Budget, "id">;

export function listBudgets(params: { target_type?: string; target_id?: string; is_active?: boolean } = {}): Promise<Budget[]> {
  return request<Budget[]>(`/budgets${query(params)}`);
}

export function createBudget(body: BudgetRequest): Promise<Budget> {
  return request<Budget>("/budgets", { method: "POST", body: JSON.stringify(body) });
}

export function updateBudget(id: string, is_active: boolean): Promise<Budget> {
  return request<Budget>(`/budgets/${id}`, { method: "PUT", body: JSON.stringify({ is_active }) });
}

export type UsageFilters = {
  preset?: string;
  start_at?: string;
  end_at?: string;
  user_id?: string;
  key_id?: string;
  provider_id?: string;
  model_id?: string;
  status?: string;
  usage_source?: string;
  group_by?: string;
  limit?: number;
  offset?: number;
};

export type UsageTotals = {
  request_count: number;
  success_count: number;
  error_count: number;
  input_tokens: number;
  output_tokens: number;
  total_tokens: number;
  upstream_cost: string;
  internal_cost: string;
  estimated_count: number;
};

export type UsageDaily = UsageTotals & { date: string };
export type UsageBreakdown = UsageTotals & { group_id: string; group_name: string };
export type UsageEvent = {
  id: string;
  request_id: string;
  user_id: string;
  key_id: string;
  provider_id: string;
  model_id: string;
  request_status: string;
  error_type?: string;
  input_tokens: number;
  output_tokens: number;
  total_tokens: number;
  cache_hit_input_tokens: number;
  cache_miss_input_tokens: number;
  upstream_cost: string;
  internal_cost: string;
  currency: string;
  latency_ms: number;
  first_token_latency_ms?: number;
  usage_source: string;
  is_estimated: boolean;
  reconciliation_status: string;
  is_streaming: boolean;
  stream_interrupted: boolean;
  created_at: string;
};

export type UsageTrendPoint = {
  bucket: string;
  group_id: string;
  group_name: string;
  input_tokens: number;
  output_tokens: number;
  total_tokens: number;
};

export type UsageTrend = {
  range: "24h" | "7d" | "month";
  bucket: "minute" | "hour" | "day";
  group_by: "model" | "user" | "key";
  start_at: string;
  end_at: string;
  points: UsageTrendPoint[];
};

export function getUsageSummary(filters: UsageFilters = {}): Promise<UsageTotals> {
  return request<UsageTotals>(`/usage/summary${query(filters)}`);
}

export function getUsageDaily(filters: UsageFilters = {}): Promise<UsageDaily[]> {
  return request<UsageDaily[]>(`/usage/daily${query(filters)}`);
}

export function getUsageBreakdown(filters: UsageFilters = {}): Promise<UsageBreakdown[]> {
  return request<UsageBreakdown[]>(`/usage/breakdown${query(filters)}`);
}

export function getUsageEvents(filters: UsageFilters = {}): Promise<UsageEvent[]> {
  return request<UsageEvent[]>(`/usage/events${query(filters)}`);
}

export function getUsageTrend(filters: { range?: "24h" | "7d" | "month"; group_by?: "model" | "user" | "key"; key_id?: string; model_id?: string; user_id?: string } = {}): Promise<UsageTrend> {
  return request<UsageTrend>(`/usage/trend${query(filters)}`);
}

export type ExportTask = {
  id: string;
  creator_id: string;
  status: string;
  params: Record<string, unknown>;
  file_size_bytes?: number | null;
  record_count?: number | null;
  error_message?: string | null;
  created_at: string;
  updated_at: string;
};

export type CreateExportRequest = {
  type: "usage_summary" | "usage_events" | "budget_report";
  preset: string;
  start_at?: string;
  end_at?: string;
  user_id?: string;
  key_id?: string;
  provider_id?: string;
  model_id?: string;
  status?: string;
  usage_source?: string;
};

export function createExport(body: CreateExportRequest): Promise<ExportTask> {
  return request<ExportTask>("/exports", { method: "POST", body: JSON.stringify(body) });
}

export function listExports(params: { limit?: number; offset?: number } = {}): Promise<ExportTask[]> {
  return request<ExportTask[]>(`/exports${query(params)}`);
}

export function getExport(id: string): Promise<ExportTask> {
  return request<ExportTask>(`/exports/${id}`);
}

export function cancelExport(id: string): Promise<ExportTask> {
  return request<ExportTask>(`/exports/${id}/cancel`, { method: "POST" });
}

export async function downloadExport(id: string): Promise<Blob> {
  const token = localStorage.getItem("token");
  const headers: Record<string, string> = {};
  if (token) {
    headers["Authorization"] = `Bearer ${token}`;
  }
  const res = await fetch(`${BASE_URL}/exports/${id}/download`, { headers });
  if (res.status === 401) {
    clearSession();
    window.location.href = "/login";
  }
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new Error(body.error || `Request failed: ${res.status}`);
  }
  return res.blob();
}

export type AuditLog = {
  id: string;
  actor_id?: string | null;
  action: string;
  target_type: string;
  target_id?: string | null;
  detail?: unknown;
  ip_address?: string | null;
  created_at: string;
};

export function listAudit(params: { actor_id?: string; action?: string; target_type?: string; start_at?: string; end_at?: string; limit?: number; offset?: number } = {}): Promise<AuditLog[]> {
  return request<AuditLog[]>(`/audit${query(params)}`);
}

export type SystemSetting = {
  config_key: string;
  config_value: unknown;
  version: number;
  description: string;
  updated_at: string;
};

export function listSettings(): Promise<SystemSetting[]> {
  return request<SystemSetting[]>("/settings");
}

export function updateSetting(configKey: string, body: { config_value: unknown; expected_version: number; reason: string }): Promise<SystemSetting> {
  return request<SystemSetting>(`/settings/${encodeURIComponent(configKey)}`, { method: "PUT", body: JSON.stringify(body) });
}
