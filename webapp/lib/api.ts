import type { Alert, App, AppDetails, AppMetrics, HealthCheck, MonitoringSummary, Period } from './types';

export const API_BASE_URL = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080';

const TOKEN_KEY = 'shipyard-api-token';
export const UNAUTHORIZED_EVENT = 'shipyard:unauthorized';

// The token is typed by the user: a NEXT_PUBLIC_ variable would give it to every visitor.
export function saveToken(token: string) {
  sessionStorage.setItem(TOKEN_KEY, token);
}

function authorization(): Record<string, string> {
  const token = typeof window === 'undefined' ? null : sessionStorage.getItem(TOKEN_KEY);
  return token ? { Authorization: `Bearer ${token}` } : {};
}

// ApiError has no status when the API did not answer at all.
export class ApiError extends Error {
  constructor(message: string, readonly status?: number) {
    super(message);
  }
}

async function request<T>(path: string, method = 'GET'): Promise<T> {
  let response: Response;
  try {
    response = await fetch(`${API_BASE_URL}${path}`, { method, headers: authorization() });
  } catch {
    throw new ApiError(`No answer from the API at ${API_BASE_URL}`);
  }
  if (response.status === 401) {
    window.dispatchEvent(new Event(UNAUTHORIZED_EVENT));
  }
  const body = await response.json().catch(() => null);
  if (!response.ok || body === null) {
    throw new ApiError(body?.message || `The API answered with status ${response.status}`, response.status);
  }
  return body;
}

const app = (name: string) => `/api/apps/${encodeURIComponent(name)}`;

export const api = {
  getApps: () => request<App[]>('/api/apps'),
  getApp: (name: string) => request<AppDetails>(app(name)),
  getAppMetrics: (name: string, period: Period) => request<AppMetrics>(`${app(name)}/metrics?period=${period}`),
  getAppHealth: (name: string) => request<HealthCheck>(`${app(name)}/health`),
  getMonitoringSummary: () => request<MonitoringSummary>('/api/monitoring/summary'),
  getAlerts: () => request<Alert[]>('/api/alerts'),
  resolveAlert: (id: number) => request<unknown>(`/api/alerts/${id}/resolve`, 'POST'),
  acknowledgeAlert: (id: number) => request<unknown>(`/api/alerts/${id}/acknowledge`, 'POST'),
};
