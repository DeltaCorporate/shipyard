'use client'

import { useState, useEffect } from 'react'
import Link from 'next/link'
import { useParams } from 'next/navigation'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Separator } from '@/components/ui/separator'
import {
  ArrowLeft,
  Activity,
  RefreshCw,
  AlertCircle,
  CheckCircle2,
  XCircle,
  Clock,
  Cpu,
  MemoryStick,
  Server,
  Globe,
  Package
} from 'lucide-react'
import { LineChart, Line, XAxis, YAxis, CartesianGrid, Tooltip, ResponsiveContainer, Legend } from 'recharts'
import { api } from '@/lib/api'
import type { AppDetails, AppMetrics, HealthCheck } from '@/lib/types'

export default function AppDetailPage() {
  const params = useParams()
  const appName = params.name as string

  const [app, setApp] = useState<AppDetails | null>(null)
  const [metrics, setMetrics] = useState<AppMetrics[]>([])
  const [health, setHealth] = useState<HealthCheck | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [metricsPeriod, setMetricsPeriod] = useState<'1h' | '24h' | '7d'>('24h')

  useEffect(() => {
    loadAppData()
  }, [appName, metricsPeriod])

  const loadAppData = async () => {
    try {
      setError(null)
      const [appData, metricsData, healthData] = await Promise.all([
        api.getApp(appName),
        api.getAppMetrics(appName, metricsPeriod),
        api.getAppHealth(appName)
      ])
      setApp(appData)
      setMetrics(metricsData)
      setHealth(healthData)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load application')
    } finally {
      setLoading(false)
    }
  }

  const getStatusColor = (status: string) => {
    switch (status) {
      case 'running':
      case 'healthy':
        return 'bg-green-100 text-green-800 border-green-300'
      case 'pending':
        return 'bg-yellow-100 text-yellow-800 border-yellow-300'
      case 'error':
      case 'unhealthy':
        return 'bg-red-100 text-red-800 border-red-300'
      default:
        return 'bg-gray-100 text-gray-800 border-gray-300'
    }
  }

  const getHealthIcon = (status: string) => {
    switch (status) {
      case 'healthy':
        return <CheckCircle2 className="w-5 h-5 text-green-600" />
      case 'unhealthy':
        return <XCircle className="w-5 h-5 text-red-600" />
      default:
        return <AlertCircle className="w-5 h-5 text-yellow-600" />
    }
  }

  if (loading) {
    return (
      <div className="min-h-screen bg-gradient-to-br from-slate-50 to-slate-100">
        <header className="border-b bg-white/50 backdrop-blur-sm">
          <div className="container mx-auto px-6 py-4">
            <Skeleton className="h-10 w-64" />
          </div>
        </header>
        <main className="container mx-auto px-6 py-8">
          <Skeleton className="h-96 w-full" />
        </main>
      </div>
    )
  }

  if (error || !app) {
    return (
      <div className="min-h-screen bg-gradient-to-br from-slate-50 to-slate-100">
        <header className="border-b bg-white/50 backdrop-blur-sm">
          <div className="container mx-auto px-6 py-4">
            <Button variant="ghost" asChild>
              <Link href="/apps">
                <ArrowLeft className="w-4 h-4 mr-2" />
                Back to Applications
              </Link>
            </Button>
          </div>
        </header>
        <main className="container mx-auto px-6 py-8">
          <Card className="border-red-200 bg-red-50">
            <CardContent className="pt-6">
              <div className="flex items-start gap-3">
                <AlertCircle className="w-5 h-5 text-red-600 mt-0.5" />
                <div>
                  <h3 className="font-semibold text-red-900">Failed to load application</h3>
                  <p className="text-sm text-red-700 mt-1">{error}</p>
                  <Button variant="outline" size="sm" onClick={loadAppData} className="mt-3">
                    Try Again
                  </Button>
                </div>
              </div>
            </CardContent>
          </Card>
        </main>
      </div>
    )
  }

  return (
    <div className="min-h-screen bg-gradient-to-br from-slate-50 to-slate-100">
      {/* Header */}
      <header className="border-b bg-white/50 backdrop-blur-sm sticky top-0 z-10">
        <div className="container mx-auto px-6 py-4">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-4">
              <Button variant="ghost" asChild>
                <Link href="/apps">
                  <ArrowLeft className="w-4 h-4 mr-2" />
                  Back
                </Link>
              </Button>
              <Separator orientation="vertical" className="h-6" />
              <div>
                <h1 className="text-2xl font-bold text-slate-900">{app.name}</h1>
                <p className="text-sm text-slate-600">
                  Namespace: <span className="font-mono">{app.namespace}</span>
                </p>
              </div>
            </div>
            <div className="flex items-center gap-3">
              <Badge className={getStatusColor(app.status)}>
                {app.status}
              </Badge>
              <Button variant="outline" size="sm" onClick={loadAppData}>
                <RefreshCw className="w-4 h-4 mr-2" />
                Refresh
              </Button>
            </div>
          </div>
        </div>
      </header>

      {/* Main Content */}
      <main className="container mx-auto px-6 py-8">
        {/* Overview Cards */}
        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-6 mb-8">
          <Card>
            <CardHeader className="pb-3">
              <CardDescription className="flex items-center gap-2">
                <Server className="w-4 h-4" />
                Replicas
              </CardDescription>
              <CardTitle className="text-3xl">{app.replicas}</CardTitle>
            </CardHeader>
            <CardContent>
              <p className="text-sm text-muted-foreground">
                Min: {app.scaling.min} / Max: {app.scaling.max}
              </p>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="pb-3">
              <CardDescription className="flex items-center gap-2">
                <Cpu className="w-4 h-4" />
                CPU
              </CardDescription>
              <CardTitle className="text-3xl">{app.resources.cpu}</CardTitle>
            </CardHeader>
            <CardContent>
              <p className="text-sm text-muted-foreground">
                Target: {app.scaling.target_cpu}%
              </p>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="pb-3">
              <CardDescription className="flex items-center gap-2">
                <MemoryStick className="w-4 h-4" />
                Memory
              </CardDescription>
              <CardTitle className="text-3xl">{app.resources.memory}</CardTitle>
            </CardHeader>
            <CardContent>
              <p className="text-sm text-muted-foreground">
                Allocated
              </p>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="pb-3">
              <CardDescription className="flex items-center gap-2">
                <Activity className="w-4 h-4" />
                Health
              </CardDescription>
              <CardTitle className="text-2xl flex items-center gap-2">
                {health && getHealthIcon(health.status)}
                <span className="capitalize">{health?.status || 'Unknown'}</span>
              </CardTitle>
            </CardHeader>
            <CardContent>
              <p className="text-sm text-muted-foreground">
                All checks passed
              </p>
            </CardContent>
          </Card>
        </div>

        {/* Tabs */}
        <Tabs defaultValue="overview" className="space-y-6">
          <TabsList>
            <TabsTrigger value="overview">Overview</TabsTrigger>
            <TabsTrigger value="metrics">Metrics</TabsTrigger>
            <TabsTrigger value="config">Configuration</TabsTrigger>
            <TabsTrigger value="health">Health Checks</TabsTrigger>
          </TabsList>

          {/* Overview Tab */}
          <TabsContent value="overview" className="space-y-6">
            <Card>
              <CardHeader>
                <CardTitle>Application Information</CardTitle>
              </CardHeader>
              <CardContent className="space-y-4">
                <div className="grid grid-cols-2 gap-4">
                  <div>
                    <p className="text-sm font-medium text-slate-600">Image</p>
                    <p className="font-mono text-sm mt-1 break-all">{app.image}</p>
                  </div>
                  <div>
                    <p className="text-sm font-medium text-slate-600">Service Type</p>
                    <Badge variant="outline" className="mt-1">{app.service_type}</Badge>
                  </div>
                  <div>
                    <p className="text-sm font-medium text-slate-600">Port</p>
                    <p className="font-mono text-sm mt-1">{app.port}</p>
                  </div>
                  <div>
                    <p className="text-sm font-medium text-slate-600">Created</p>
                    <p className="text-sm mt-1">{new Date(app.created_at).toLocaleString()}</p>
                  </div>
                </div>
              </CardContent>
            </Card>

            {app.domains && app.domains.length > 0 && (
              <Card>
                <CardHeader>
                  <CardTitle className="flex items-center gap-2">
                    <Globe className="w-5 h-5" />
                    Domains
                  </CardTitle>
                </CardHeader>
                <CardContent>
                  <div className="space-y-2">
                    {app.domains.map((domain, idx) => (
                      <div key={idx} className="flex items-center gap-2">
                        <Badge variant="outline" className="font-mono">{domain}</Badge>
                      </div>
                    ))}
                  </div>
                </CardContent>
              </Card>
            )}

            {app.env && Object.keys(app.env).length > 0 && (
              <Card>
                <CardHeader>
                  <CardTitle>Environment Variables</CardTitle>
                  <CardDescription>{Object.keys(app.env).length} variables configured</CardDescription>
                </CardHeader>
                <CardContent>
                  <div className="space-y-2 font-mono text-sm">
                    {Object.entries(app.env).map(([key, value]) => (
                      <div key={key} className="flex items-start gap-2">
                        <span className="text-blue-600 font-semibold">{key}:</span>
                        <span className="text-slate-600 break-all">{value}</span>
                      </div>
                    ))}
                  </div>
                </CardContent>
              </Card>
            )}
          </TabsContent>

          {/* Metrics Tab */}
          <TabsContent value="metrics" className="space-y-6">
            <Card>
              <CardHeader>
                <div className="flex items-center justify-between">
                  <div>
                    <CardTitle>Performance Metrics</CardTitle>
                    <CardDescription>Resource usage over time</CardDescription>
                  </div>
                  <div className="flex gap-2">
                    {(['1h', '24h', '7d'] as const).map((period) => (
                      <Button
                        key={period}
                        variant={metricsPeriod === period ? 'default' : 'outline'}
                        size="sm"
                        onClick={() => setMetricsPeriod(period)}
                      >
                        {period}
                      </Button>
                    ))}
                  </div>
                </div>
              </CardHeader>
              <CardContent>
                {metrics.length > 0 ? (
                  <div className="space-y-8">
                    <div>
                      <h4 className="text-sm font-medium mb-4">CPU Usage (%)</h4>
                      <ResponsiveContainer width="100%" height={200}>
                        <LineChart data={metrics}>
                          <CartesianGrid strokeDasharray="3 3" />
                          <XAxis
                            dataKey="timestamp"
                            tickFormatter={(value) => new Date(value).toLocaleTimeString()}
                          />
                          <YAxis />
                          <Tooltip
                            labelFormatter={(value) => new Date(value).toLocaleString()}
                          />
                          <Line
                            type="monotone"
                            dataKey="cpu_usage"
                            stroke="#3b82f6"
                            strokeWidth={2}
                            dot={false}
                          />
                        </LineChart>
                      </ResponsiveContainer>
                    </div>

                    <div>
                      <h4 className="text-sm font-medium mb-4">Memory Usage (MB)</h4>
                      <ResponsiveContainer width="100%" height={200}>
                        <LineChart data={metrics}>
                          <CartesianGrid strokeDasharray="3 3" />
                          <XAxis
                            dataKey="timestamp"
                            tickFormatter={(value) => new Date(value).toLocaleTimeString()}
                          />
                          <YAxis />
                          <Tooltip
                            labelFormatter={(value) => new Date(value).toLocaleString()}
                          />
                          <Line
                            type="monotone"
                            dataKey="memory_usage"
                            stroke="#10b981"
                            strokeWidth={2}
                            dot={false}
                          />
                        </LineChart>
                      </ResponsiveContainer>
                    </div>

                    <div>
                      <h4 className="text-sm font-medium mb-4">Active Pods</h4>
                      <ResponsiveContainer width="100%" height={200}>
                        <LineChart data={metrics}>
                          <CartesianGrid strokeDasharray="3 3" />
                          <XAxis
                            dataKey="timestamp"
                            tickFormatter={(value) => new Date(value).toLocaleTimeString()}
                          />
                          <YAxis />
                          <Tooltip
                            labelFormatter={(value) => new Date(value).toLocaleString()}
                          />
                          <Line
                            type="stepAfter"
                            dataKey="pods"
                            stroke="#8b5cf6"
                            strokeWidth={2}
                            dot={false}
                          />
                        </LineChart>
                      </ResponsiveContainer>
                    </div>
                  </div>
                ) : (
                  <p className="text-center text-slate-500 py-8">No metrics data available</p>
                )}
              </CardContent>
            </Card>
          </TabsContent>

          {/* Configuration Tab */}
          <TabsContent value="config" className="space-y-6">
            <Card>
              <CardHeader>
                <CardTitle>Resource Configuration</CardTitle>
              </CardHeader>
              <CardContent className="space-y-6">
                <div>
                  <h4 className="font-medium mb-3">Resources</h4>
                  <div className="grid grid-cols-2 gap-4">
                    <div className="p-4 bg-slate-50 rounded-lg">
                      <p className="text-sm text-slate-600">CPU</p>
                      <p className="text-2xl font-semibold mt-1">{app.resources.cpu}</p>
                    </div>
                    <div className="p-4 bg-slate-50 rounded-lg">
                      <p className="text-sm text-slate-600">Memory</p>
                      <p className="text-2xl font-semibold mt-1">{app.resources.memory}</p>
                    </div>
                  </div>
                </div>

                <div>
                  <h4 className="font-medium mb-3">Auto-scaling</h4>
                  <div className="grid grid-cols-3 gap-4">
                    <div className="p-4 bg-slate-50 rounded-lg">
                      <p className="text-sm text-slate-600">Min Replicas</p>
                      <p className="text-2xl font-semibold mt-1">{app.scaling.min}</p>
                    </div>
                    <div className="p-4 bg-slate-50 rounded-lg">
                      <p className="text-sm text-slate-600">Max Replicas</p>
                      <p className="text-2xl font-semibold mt-1">{app.scaling.max}</p>
                    </div>
                    <div className="p-4 bg-slate-50 rounded-lg">
                      <p className="text-sm text-slate-600">Target CPU</p>
                      <p className="text-2xl font-semibold mt-1">{app.scaling.target_cpu}%</p>
                    </div>
                  </div>
                </div>
              </CardContent>
            </Card>
          </TabsContent>

          {/* Health Checks Tab */}
          <TabsContent value="health" className="space-y-6">
            <Card>
              <CardHeader>
                <CardTitle>Health Check Status</CardTitle>
                <CardDescription>Kubernetes liveness and readiness probes</CardDescription>
              </CardHeader>
              <CardContent>
                {health ? (
                  <div className="space-y-6">
                    <div className="flex items-center justify-between p-4 bg-slate-50 rounded-lg">
                      <div className="flex items-center gap-3">
                        {getHealthIcon(health.liveness.status)}
                        <div>
                          <p className="font-medium">Liveness Probe</p>
                          <p className="text-sm text-slate-600">
                            {app.health?.liveness_path || '/health'}
                          </p>
                        </div>
                      </div>
                      <div className="text-right">
                        <Badge className={getStatusColor(health.liveness.status)}>
                          {health.liveness.status}
                        </Badge>
                        <p className="text-xs text-slate-500 mt-1">
                          Last check: {new Date(health.liveness.last_check).toLocaleTimeString()}
                        </p>
                      </div>
                    </div>

                    <div className="flex items-center justify-between p-4 bg-slate-50 rounded-lg">
                      <div className="flex items-center gap-3">
                        {getHealthIcon(health.readiness.status)}
                        <div>
                          <p className="font-medium">Readiness Probe</p>
                          <p className="text-sm text-slate-600">
                            {app.health?.readiness_path || '/ready'}
                          </p>
                        </div>
                      </div>
                      <div className="text-right">
                        <Badge className={getStatusColor(health.readiness.status)}>
                          {health.readiness.status}
                        </Badge>
                        <p className="text-xs text-slate-500 mt-1">
                          Last check: {new Date(health.readiness.last_check).toLocaleTimeString()}
                        </p>
                      </div>
                    </div>
                  </div>
                ) : (
                  <p className="text-center text-slate-500 py-8">Health check information not available</p>
                )}
              </CardContent>
            </Card>
          </TabsContent>
        </Tabs>
      </main>
    </div>
  )
}
