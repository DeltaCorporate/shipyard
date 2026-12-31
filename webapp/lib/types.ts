// Answers of the Shipyard API. Values are null when nothing was collected recently.

export type AppStatus = 'running' | 'degraded' | 'down' | 'stopped' | 'unknown';
export type HealthStatus = 'healthy' | 'unhealthy' | 'timeout' | 'error' | 'unknown';
export type Period = '1h' | '24h' | '7d';

export interface App {
  name: string;
  namespace: string;
  image: string;
  version: string;
  status: AppStatus;
  health_status: HealthStatus;
  replicas: number | null;
  desired_replicas: number | null;
  cpu_millicores: number | null;
  memory_bytes: number | null;
  collected_at: string | null;
  last_deployed: string | null;
}

export interface Deployment {
  app_name: string;
  version: string;
  image: string;
  status: 'pending' | 'success' | 'failed';
  rollback_to: string;
  error: string;
  deployed_at: string;
}

export interface AppDetails extends App {
  port: number;
  service_type: string;
  cicd: boolean;
  resources: { cpu: string; memory: string };
  scaling: { min: number; max: number; target_cpu: number };
  probes: { liveness: string; readiness: string };
  domains: string[];
  env_names: string[];
  deployments: Deployment[];
}

export interface MetricPoint {
  timestamp: string;
  cpu_millicores: number | null;
  memory_bytes: number | null;
  pods: number | null;
}

export interface AppMetrics {
  period: Period;
  points: MetricPoint[];
  summary: { cpu_max_millicores: number | null; memory_max_bytes: number | null };
}

export interface HealthCheck {
  status: HealthStatus;
  status_code: number;
  response_time: number;
  last_check: string | null;
  uptime_percent: number | null;
  history: {
    timestamp: string;
    status: HealthStatus;
    status_code: number;
    response_time: number;
    error: string;
  }[];
}

export interface Alert {
  id: number;
  app_name: string;
  severity: 'critical' | 'warning' | 'info';
  message: string;
  status: 'active' | 'acknowledged' | 'resolved';
  created_at: string;
}

export interface MonitoringSummary {
  total_apps: number;
  running_pods: number;
  active_alerts: number;
  deployments_last_day: number;
  cpu_millicores: number | null;
  memory_bytes: number | null;
  recent_deployments: Deployment[];
  apps: App[];
}
