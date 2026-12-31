// API Client for Shipyard Backend

import type {
  App,
  AppDetails,
  AppMetrics,
  HealthCheck,
  Alert,
  MonitoringSummary,
  DeploymentConfig,
  ApiError,
} from './types';

const API_BASE_URL = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080';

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

class ApiClient {
  private baseUrl: string;

  constructor(baseUrl: string = API_BASE_URL) {
    this.baseUrl = baseUrl;
  }

  private async request<T>(
    endpoint: string,
    options: RequestInit = {}
  ): Promise<T> {
    const url = `${this.baseUrl}${endpoint}`;

    try {
      const response = await fetch(url, {
        ...options,
        headers: {
          'Content-Type': 'application/json',
          ...authorization(),
          ...options.headers,
        },
      });

      if (response.status === 401) {
        window.dispatchEvent(new Event(UNAUTHORIZED_EVENT));
      }
      if (!response.ok) {
        const error: ApiError = await response.json();
        throw new Error(error.message || 'API request failed');
      }

      return await response.json();
    } catch (error) {
      console.error('API Error:', error);
      throw error;
    }
  }

  // Health Check
  async healthCheck(): Promise<{ status: string; version: string; service: string }> {
    return this.request('/api/health');
  }

  // Applications
  async getApps(): Promise<App[]> {
    return this.request('/api/apps');
  }

  async getApp(name: string): Promise<AppDetails> {
    return this.request(`/api/apps/${name}`);
  }

  async getAppMetrics(
    name: string,
    period: '1h' | '24h' | '7d' = '24h'
  ): Promise<AppMetrics[]> {
    return this.request(`/api/apps/${name}/metrics?period=${period}`);
  }

  async getAppHealth(name: string): Promise<HealthCheck> {
    return this.request(`/api/apps/${name}/health`);
  }

  // Monitoring
  async getMonitoringSummary(): Promise<MonitoringSummary> {
    return this.request('/api/monitoring/summary');
  }

  // Alerts
  async getAlerts(): Promise<Alert[]> {
    return this.request('/api/alerts');
  }

  async resolveAlert(id: string): Promise<void> {
    await this.request(`/api/alerts/${id}/resolve`, {
      method: 'POST',
    });
  }

  async acknowledgeAlert(id: string): Promise<void> {
    await this.request(`/api/alerts/${id}/acknowledge`, {
      method: 'POST',
    });
  }

  // Deployment (if the API supports it in the future)
  async deployApp(config: DeploymentConfig): Promise<void> {
    await this.request('/api/deploy', {
      method: 'POST',
      body: JSON.stringify(config),
    });
  }
}

// Export singleton instance
export const api = new ApiClient();
export default api;
