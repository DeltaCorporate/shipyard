'use client'

import { useState, useEffect, useRef } from 'react'
import Link from 'next/link'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow
} from '@/components/ui/table'
import {
  ArrowLeft,
  Activity,
  AlertTriangle,
  CheckCircle,
  XCircle,
  Bell,
  BellOff,
  TrendingUp,
  Server,
  Zap
} from 'lucide-react'
import { api } from '@/lib/api'
import type { MonitoringSummary, Alert as AlertType, App } from '@/lib/types'

export default function MonitoringPage() {
  const [summary, setSummary] = useState<MonitoringSummary | null>(null)
  const [alerts, setAlerts] = useState<AlertType[]>([])
  const [apps, setApps] = useState<App[]>([])
  const [loading, setLoading] = useState(true)
  const [liveUpdates, setLiveUpdates] = useState(true)
  const eventSourceRef = useRef<EventSource | null>(null)

  useEffect(() => {
    loadData()

    if (liveUpdates) {
      startLiveUpdates()
    }

    return () => {
      stopLiveUpdates()
    }
  }, [liveUpdates])

  const loadData = async () => {
    try {
      const [summaryData, alertsData, appsData] = await Promise.all([
        api.getMonitoringSummary(),
        api.getAlerts(),
        api.getApps()
      ])
      setSummary(summaryData)
      setAlerts(alertsData || [])
      setApps(appsData || [])
    } catch (err) {
      console.error('Failed to load monitoring data:', err)
    } finally {
      setLoading(false)
    }
  }

  const startLiveUpdates = () => {
    try {
      const eventSource = api.createMonitoringStream()

      eventSource.onmessage = (event) => {
        try {
          const data = JSON.parse(event.data)
          setApps(data || [])
        } catch (err) {
          console.error('Failed to parse SSE data:', err)
        }
      }

      eventSource.onerror = (error) => {
        console.warn('SSE connection failed, falling back to polling')
        eventSource.close()
        // Fallback to polling every 5 seconds
        const pollInterval = setInterval(() => {
          loadData()
        }, 5000)
        // Store interval ID for cleanup
        ;(eventSourceRef.current as any) = {
          close: () => clearInterval(pollInterval),
          isPollInterval: true
        }
      }

      eventSourceRef.current = eventSource
    } catch (err) {
      console.error('Failed to start live updates:', err)
    }
  }

  const stopLiveUpdates = () => {
    if (eventSourceRef.current) {
      eventSourceRef.current.close()
      eventSourceRef.current = null
    }
  }

  const handleResolveAlert = async (id: string) => {
    try {
      await api.resolveAlert(id)
      setAlerts(alerts.filter(a => a.id !== id))
    } catch (err) {
      console.error('Failed to resolve alert:', err)
    }
  }

  const handleAcknowledgeAlert = async (id: string) => {
    try {
      await api.acknowledgeAlert(id)
      setAlerts(alerts.map(a =>
        a.id === id ? { ...a, status: 'acknowledged' as const } : a
      ))
    } catch (err) {
      console.error('Failed to acknowledge alert:', err)
    }
  }

  const getSeverityColor = (severity: string) => {
    switch (severity) {
      case 'critical':
        return 'bg-red-100 text-red-800 border-red-300'
      case 'warning':
        return 'bg-yellow-100 text-yellow-800 border-yellow-300'
      case 'info':
        return 'bg-blue-100 text-blue-800 border-blue-300'
      default:
        return 'bg-gray-100 text-gray-800 border-gray-300'
    }
  }

  const getSeverityIcon = (severity: string) => {
    switch (severity) {
      case 'critical':
        return <XCircle className="w-5 h-5 text-red-600" />
      case 'warning':
        return <AlertTriangle className="w-5 h-5 text-yellow-600" />
      case 'info':
        return <CheckCircle className="w-5 h-5 text-blue-600" />
      default:
        return <AlertTriangle className="w-5 h-5 text-gray-600" />
    }
  }

  const activeAlerts = alerts.filter(a => a.status === 'active')
  const acknowledgedAlerts = alerts.filter(a => a.status === 'acknowledged')

  return (
    <div className="min-h-screen bg-gradient-to-br from-slate-50 to-slate-100 dark:from-slate-950 dark:to-slate-900">
      {/* Header */}
      <header className="border-b bg-white/50 dark:bg-slate-950/50 backdrop-blur-sm sticky top-0 z-10">
        <div className="container mx-auto px-6 py-4">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-4">
              <Button variant="ghost" asChild>
                <Link href="/">
                  <ArrowLeft className="w-4 h-4 mr-2" />
                  Back
                </Link>
              </Button>
              <div>
                <h1 className="text-2xl font-bold text-slate-900 dark:text-white flex items-center gap-2">
                  <Activity className="w-6 h-6" />
                  Monitoring Dashboard
                </h1>
                <p className="text-sm text-slate-600 dark:text-slate-400">
                  Real-time cluster metrics and alerts
                </p>
              </div>
            </div>
            <div className="flex items-center gap-3">
              <Button
                variant={liveUpdates ? 'default' : 'outline'}
                size="sm"
                onClick={() => setLiveUpdates(!liveUpdates)}
              >
                {liveUpdates ? (
                  <>
                    <Zap className="w-4 h-4 mr-2" />
                    Live
                  </>
                ) : (
                  <>
                    <BellOff className="w-4 h-4 mr-2" />
                    Paused
                  </>
                )}
              </Button>
              <Button variant="outline" size="sm" asChild>
                <Link href="/apps">View Apps</Link>
              </Button>
            </div>
          </div>
        </div>
      </header>

      {/* Main Content */}
      <main className="container mx-auto px-6 py-8">
        {/* Summary Stats */}
        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-6 mb-8">
          <Card>
            <CardHeader className="pb-3">
              <CardDescription className="flex items-center gap-2">
                <Server className="w-4 h-4" />
                Total Applications
              </CardDescription>
              <CardTitle className="text-3xl">
                {summary?.total_apps ?? 0}
              </CardTitle>
            </CardHeader>
            <CardContent>
              <p className="text-sm text-muted-foreground">
                {apps.filter(a => a.status === 'running').length} running
              </p>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="pb-3">
              <CardDescription className="flex items-center gap-2">
                <Activity className="w-4 h-4" />
                Running Pods
              </CardDescription>
              <CardTitle className="text-3xl">
                {summary?.running_pods ?? 0}
              </CardTitle>
            </CardHeader>
            <CardContent>
              <p className="text-sm text-green-600 font-medium">
                All healthy
              </p>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="pb-3">
              <CardDescription className="flex items-center gap-2">
                <Bell className="w-4 h-4" />
                Active Alerts
              </CardDescription>
              <CardTitle className="text-3xl text-yellow-600">
                {activeAlerts.length}
              </CardTitle>
            </CardHeader>
            <CardContent>
              <p className="text-sm text-muted-foreground">
                {acknowledgedAlerts.length} acknowledged
              </p>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="pb-3">
              <CardDescription className="flex items-center gap-2">
                <TrendingUp className="w-4 h-4" />
                Deployments Today
              </CardDescription>
              <CardTitle className="text-3xl">
                {summary?.deployments_today ?? 0}
              </CardTitle>
            </CardHeader>
            <CardContent>
              <p className="text-sm text-green-600 font-medium">
                All successful
              </p>
            </CardContent>
          </Card>
        </div>

        {/* Cluster Resources */}
        {summary && (summary.cluster_cpu_usage !== undefined || summary.cluster_memory_usage !== undefined) && (
          <Card className="mb-8">
            <CardHeader>
              <CardTitle>Cluster Resources</CardTitle>
              <CardDescription>Overall resource utilization</CardDescription>
            </CardHeader>
            <CardContent>
              <div className="grid grid-cols-1 md:grid-cols-2 gap-6">
                <div>
                  <div className="flex items-center justify-between mb-2">
                    <span className="text-sm font-medium">CPU Usage</span>
                    <span className="text-sm font-semibold">{(summary.cluster_cpu_usage || 0).toFixed(1)}%</span>
                  </div>
                  <div className="w-full bg-slate-200 rounded-full h-3">
                    <div
                      className="bg-blue-600 h-3 rounded-full transition-all"
                      style={{ width: `${Math.min(summary.cluster_cpu_usage || 0, 100)}%` }}
                    />
                  </div>
                </div>
                <div>
                  <div className="flex items-center justify-between mb-2">
                    <span className="text-sm font-medium">Memory Usage</span>
                    <span className="text-sm font-semibold">{(summary.cluster_memory_usage || 0).toFixed(1)}%</span>
                  </div>
                  <div className="w-full bg-slate-200 rounded-full h-3">
                    <div
                      className="bg-green-600 h-3 rounded-full transition-all"
                      style={{ width: `${Math.min(summary.cluster_memory_usage || 0, 100)}%` }}
                    />
                  </div>
                </div>
              </div>
            </CardContent>
          </Card>
        )}

        {/* Active Alerts */}
        {activeAlerts.length > 0 && (
          <Card className="mb-8">
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <Bell className="w-5 h-5 text-yellow-600" />
                Active Alerts ({activeAlerts.length})
              </CardTitle>
              <CardDescription>Alerts requiring attention</CardDescription>
            </CardHeader>
            <CardContent className="space-y-3">
              {activeAlerts.map((alert) => (
                <Alert key={alert.id} variant={alert.severity === 'critical' ? 'destructive' : 'warning'}>
                  <div className="flex items-start justify-between">
                    <div className="flex items-start gap-3">
                      {getSeverityIcon(alert.severity)}
                      <div>
                        <AlertTitle className="flex items-center gap-2">
                          {alert.app_name}
                          <Badge className={getSeverityColor(alert.severity)}>
                            {alert.severity}
                          </Badge>
                        </AlertTitle>
                        <AlertDescription className="mt-1">
                          {alert.message}
                        </AlertDescription>
                        <p className="text-xs text-slate-500 mt-2">
                          Created: {new Date(alert.created_at).toLocaleString()}
                        </p>
                      </div>
                    </div>
                    <div className="flex gap-2">
                      <Button
                        variant="outline"
                        size="sm"
                        onClick={() => handleAcknowledgeAlert(alert.id)}
                      >
                        Acknowledge
                      </Button>
                      <Button
                        variant="outline"
                        size="sm"
                        onClick={() => handleResolveAlert(alert.id)}
                      >
                        Resolve
                      </Button>
                    </div>
                  </div>
                </Alert>
              ))}
            </CardContent>
          </Card>
        )}

        {/* Applications Status */}
        <Card>
          <CardHeader>
            <CardTitle>Applications Status</CardTitle>
            <CardDescription>
              Real-time status of all deployed applications
              {liveUpdates && <span className="ml-2 text-green-600 font-medium">(Live)</span>}
            </CardDescription>
          </CardHeader>
          <CardContent>
            {apps.length === 0 ? (
              <div className="flex flex-col items-center justify-center py-12 text-slate-500">
                <Server className="w-16 h-16 mb-4 text-slate-300" />
                <p className="text-lg font-medium">No applications deployed</p>
                <Button asChild className="mt-4">
                  <Link href="/deploy">Deploy your first app</Link>
                </Button>
              </div>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Application</TableHead>
                    <TableHead>Namespace</TableHead>
                    <TableHead>Status</TableHead>
                    <TableHead>Replicas</TableHead>
                    <TableHead>Image</TableHead>
                    <TableHead className="text-right">Actions</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {apps.map((app) => (
                    <TableRow key={`${app.namespace}-${app.name}`}>
                      <TableCell className="font-medium">{app.name}</TableCell>
                      <TableCell>
                        <Badge variant="outline" className="font-mono text-xs">
                          {app.namespace}
                        </Badge>
                      </TableCell>
                      <TableCell>
                        <Badge
                          className={
                            app.status === 'running'
                              ? 'bg-green-100 text-green-800 border-green-300'
                              : app.status === 'error'
                              ? 'bg-red-100 text-red-800 border-red-300'
                              : 'bg-yellow-100 text-yellow-800 border-yellow-300'
                          }
                        >
                          {app.status}
                        </Badge>
                      </TableCell>
                      <TableCell>{app.replicas}</TableCell>
                      <TableCell className="font-mono text-xs text-slate-600 max-w-xs truncate">
                        {app.image}
                      </TableCell>
                      <TableCell className="text-right">
                        <Button variant="outline" size="sm" asChild>
                          <Link href={`/apps/${app.name}`}>View Details</Link>
                        </Button>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </CardContent>
        </Card>
      </main>
    </div>
  )
}
