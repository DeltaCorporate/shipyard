// API Types for Shipyard

export interface App {
  name: string;
  namespace: string;
  image: string;
  replicas: number;
  status: 'running' | 'pending' | 'error' | 'stopped';
  created_at: string;
  updated_at: string;
}

export interface AppDetails extends App {
  port: number;
  service_type: string;
  resources: {
    cpu: string;
    memory: string;
  };
  scaling: {
    min: number;
    max: number;
    target_cpu: number;
  };
  env: Record<string, string>;
  domains: string[];
  health?: {
    liveness_path: string;
    readiness_path: string;
  };
}

export interface AppMetrics {
  timestamp: string;
  cpu_usage: number;
  memory_usage: number;
  pods: number;
  requests_per_second?: number;
}

export interface HealthCheck {
  status: 'healthy' | 'unhealthy' | 'unknown';
  liveness: {
    status: string;
    last_check: string;
  };
  readiness: {
    status: string;
    last_check: string;
  };
}

export interface Alert {
  id: string;
  app_name: string;
  severity: 'critical' | 'warning' | 'info';
  message: string;
  status: 'active' | 'acknowledged' | 'resolved';
  created_at: string;
  updated_at: string;
}

export interface MonitoringSummary {
  total_apps: number;
  running_pods: number;
  active_alerts: number;
  deployments_today: number;
  cluster_cpu_usage: number;
  cluster_memory_usage: number;
}

export interface DeploymentConfig {
  name: string;
  image: string;
  port: number;
  namespace?: string;
  service: {
    type: 'ClusterIP' | 'NodePort' | 'LoadBalancer';
    external_port?: number;
  };
  cicd?: {
    enabled: boolean;
    image_tag?: string;
  };
  resources: {
    cpu: string;
    memory: string;
  };
  scaling: {
    min: number;
    max: number;
    target_cpu: number;
  };
  env?: Record<string, string>;
  domains?: string[];
  health?: {
    liveness_path: string;
    readiness_path: string;
  };
}

export interface ApiError {
  error: string;
  message: string;
  code: number;
}
