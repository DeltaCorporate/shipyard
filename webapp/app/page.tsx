'use client'

import { useState, useEffect } from 'react'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import Link from "next/link"
import { Activity, Server, Bell, TrendingUp, ArrowRight } from 'lucide-react'
import { api } from '@/lib/api'
import type { MonitoringSummary, App, Alert } from '@/lib/types'

export default function Home() {
  const [summary, setSummary] = useState<MonitoringSummary | null>(null)
  const [recentApps, setRecentApps] = useState<App[]>([])
  const [alerts, setAlerts] = useState<Alert[]>([])
  const [loading, setLoading] = useState(true)
  const [apiConnected, setApiConnected] = useState(false)

  useEffect(() => {
    loadDashboardData()
  }, [])

  const loadDashboardData = async () => {
    try {
      const [summaryData, appsData, alertsData] = await Promise.all([
        api.getMonitoringSummary(),
        api.getApps(),
        api.getAlerts()
      ])
      setSummary(summaryData)
      setRecentApps((appsData || []).slice(0, 5)) // Get 5 most recent apps
      setAlerts((alertsData || []).filter(a => a.status === 'active').slice(0, 3))
      setApiConnected(true)
    } catch (err) {
      console.error('Failed to load dashboard data:', err)
      setApiConnected(false)
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="min-h-screen bg-gradient-to-br from-slate-50 to-slate-100 dark:from-slate-950 dark:to-slate-900">
      {/* Header */}
      <header className="border-b bg-white/50 dark:bg-slate-950/50 backdrop-blur-sm">
        <div className="container mx-auto px-6 py-4 flex items-center justify-between">
          <div className="flex items-center gap-3">
            <div className="w-10 h-10 bg-gradient-to-br from-blue-600 to-cyan-500 rounded-lg flex items-center justify-center">
              <svg className="w-6 h-6 text-white" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M20 7l-8-4-8 4m16 0l-8 4m8-4v10l-8 4m0-10L4 7m8 4v10M4 7v10l8 4" />
              </svg>
            </div>
            <div>
              <h1 className="text-xl font-bold text-slate-900 dark:text-white">Shipyard</h1>
              <p className="text-xs text-slate-600 dark:text-slate-400">Kubernetes PaaS</p>
            </div>
          </div>
          <div className="flex items-center gap-4">
            <Badge
              variant="outline"
              className={apiConnected
                ? "bg-green-50 text-green-700 border-green-200"
                : "bg-red-50 text-red-700 border-red-200"
              }
            >
              <span className={`w-2 h-2 ${apiConnected ? 'bg-green-500' : 'bg-red-500'} rounded-full mr-2 ${apiConnected ? 'animate-pulse' : ''}`}></span>
              {apiConnected ? 'API Connected' : 'API Disconnected'}
            </Badge>
          </div>
        </div>
      </header>

      {/* Main Content */}
      <main className="container mx-auto px-6 py-8">
        {/* Welcome Section */}
        <div className="mb-8">
          <h2 className="text-3xl font-bold text-slate-900 dark:text-white mb-2">
            Welcome to Shipyard
          </h2>
          <p className="text-slate-600 dark:text-slate-400">
            Deploy and monitor your Kubernetes applications with ease
          </p>
        </div>

        {/* Stats Grid */}
        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-6 mb-8">
          <Card>
            <CardHeader className="pb-3">
              <CardDescription className="flex items-center gap-2">
                <Server className="w-4 h-4" />
                Total Applications
              </CardDescription>
              {loading ? (
                <Skeleton className="h-9 w-20" />
              ) : (
                <CardTitle className="text-3xl">{summary?.total_apps ?? 0}</CardTitle>
              )}
            </CardHeader>
            <CardContent>
              <div className="text-sm text-muted-foreground">
                {loading ? (
                  <Skeleton className="h-4 w-24" />
                ) : (
                  <span className="text-green-600">
                    {recentApps.filter(a => a.status === 'running').length} running
                  </span>
                )}
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="pb-3">
              <CardDescription className="flex items-center gap-2">
                <Activity className="w-4 h-4" />
                Running Pods
              </CardDescription>
              {loading ? (
                <Skeleton className="h-9 w-20" />
              ) : (
                <CardTitle className="text-3xl">{summary?.running_pods ?? 0}</CardTitle>
              )}
            </CardHeader>
            <CardContent>
              <div className="text-sm text-muted-foreground">
                {loading ? (
                  <Skeleton className="h-4 w-24" />
                ) : (
                  <span className="text-green-600 font-medium">All healthy</span>
                )}
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="pb-3">
              <CardDescription className="flex items-center gap-2">
                <Bell className="w-4 h-4" />
                Active Alerts
              </CardDescription>
              {loading ? (
                <Skeleton className="h-9 w-20" />
              ) : (
                <CardTitle className={`text-3xl ${alerts.length > 0 ? 'text-yellow-600' : ''}`}>
                  {alerts.length}
                </CardTitle>
              )}
            </CardHeader>
            <CardContent>
              <div className="text-sm text-muted-foreground">
                {loading ? (
                  <Skeleton className="h-4 w-24" />
                ) : alerts.length > 0 ? (
                  <span className="text-yellow-600">Needs attention</span>
                ) : (
                  'No critical issues'
                )}
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="pb-3">
              <CardDescription className="flex items-center gap-2">
                <TrendingUp className="w-4 h-4" />
                Deployments Today
              </CardDescription>
              {loading ? (
                <Skeleton className="h-9 w-20" />
              ) : (
                <CardTitle className="text-3xl">{summary?.deployments_today ?? 0}</CardTitle>
              )}
            </CardHeader>
            <CardContent>
              <div className="text-sm text-muted-foreground">
                {loading ? (
                  <Skeleton className="h-4 w-24" />
                ) : (
                  <span className="text-green-600 font-medium">All successful</span>
                )}
              </div>
            </CardContent>
          </Card>
        </div>

        {/* Quick Actions */}
        <Card className="mb-8">
          <CardHeader>
            <CardTitle>Quick Actions</CardTitle>
            <CardDescription>Get started with common tasks</CardDescription>
          </CardHeader>
          <CardContent>
            <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-4">
              <Button className="h-auto flex-col items-start p-6 bg-gradient-to-br from-blue-600 to-cyan-500 hover:from-blue-700 hover:to-cyan-600" asChild>
                <Link href="/apps">
                  <svg className="w-8 h-8 mb-3" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                    <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M19 11H5m14 0a2 2 0 012 2v6a2 2 0 01-2 2H5a2 2 0 01-2-2v-6a2 2 0 012-2m14 0V9a2 2 0 00-2-2M5 11V9a2 2 0 012-2m0 0V5a2 2 0 012-2h6a2 2 0 012 2v2M7 7h10" />
                  </svg>
                  <span className="font-semibold text-lg">View Applications</span>
                  <span className="text-sm text-blue-100 mt-1">Manage your deployed apps</span>
                </Link>
              </Button>

              <Button className="h-auto flex-col items-start p-6 bg-gradient-to-br from-purple-600 to-pink-500 hover:from-purple-700 hover:to-pink-600" asChild>
                <Link href="/monitoring">
                  <svg className="w-8 h-8 mb-3" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                    <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M9 19v-6a2 2 0 00-2-2H5a2 2 0 00-2 2v6a2 2 0 002 2h2a2 2 0 002-2zm0 0V9a2 2 0 012-2h2a2 2 0 012 2v10m-6 0a2 2 0 002 2h2a2 2 0 002-2m0 0V5a2 2 0 012-2h2a2 2 0 012 2v14a2 2 0 01-2 2h-2a2 2 0 01-2-2z" />
                  </svg>
                  <span className="font-semibold text-lg">Monitoring</span>
                  <span className="text-sm text-purple-100 mt-1">Real-time metrics and alerts</span>
                </Link>
              </Button>

              <Button className="h-auto flex-col items-start p-6 bg-gradient-to-br from-green-600 to-emerald-500 hover:from-green-700 hover:to-emerald-600" asChild>
                <Link href="/deploy">
                  <svg className="w-8 h-8 mb-3" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                    <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M7 16a4 4 0 01-.88-7.903A5 5 0 1115.9 6L16 6a5 5 0 011 9.9M15 13l-3-3m0 0l-3 3m3-3v12" />
                  </svg>
                  <span className="font-semibold text-lg">Deploy New App</span>
                  <span className="text-sm text-green-100 mt-1">Upload your paas.yaml</span>
                </Link>
              </Button>

              <Button className="h-auto flex-col items-start p-6 bg-gradient-to-br from-orange-600 to-amber-500 hover:from-orange-700 hover:to-amber-600" asChild>
                <Link href="/generator">
                  <svg className="w-8 h-8 mb-3" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                    <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M10 20l4-16m4 4l4 4-4 4M6 16l-4-4 4-4" />
                  </svg>
                  <span className="font-semibold text-lg">YAML Generator</span>
                  <span className="text-sm text-orange-100 mt-1">Create paas.yaml config</span>
                </Link>
              </Button>
            </div>
          </CardContent>
        </Card>

        {/* Recent Activity / Applications */}
        <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
          <Card>
            <CardHeader>
              <div className="flex items-center justify-between">
                <div>
                  <CardTitle>Recent Applications</CardTitle>
                  <CardDescription>Latest deployed applications</CardDescription>
                </div>
                <Button variant="ghost" size="sm" asChild>
                  <Link href="/apps" className="gap-1">
                    View all
                    <ArrowRight className="w-4 h-4" />
                  </Link>
                </Button>
              </div>
            </CardHeader>
            <CardContent>
              {loading ? (
                <div className="space-y-3">
                  {[1, 2, 3].map(i => (
                    <Skeleton key={i} className="h-16 w-full" />
                  ))}
                </div>
              ) : recentApps.length === 0 ? (
                <div className="flex items-center justify-center py-12 text-slate-500">
                  <div className="text-center">
                    <Server className="w-12 h-12 mx-auto mb-3 text-slate-300" />
                    <p className="font-medium">No applications yet</p>
                    <p className="text-sm text-slate-400 mt-1">Deploy your first app to get started</p>
                    <Button asChild className="mt-4" size="sm">
                      <Link href="/deploy">Deploy App</Link>
                    </Button>
                  </div>
                </div>
              ) : (
                <div className="space-y-3">
                  {recentApps.map((app) => (
                    <Link
                      key={`${app.namespace}-${app.name}`}
                      href={`/apps/${app.name}`}
                      className="flex items-center justify-between p-3 rounded-lg bg-slate-50 hover:bg-slate-100 transition-colors"
                    >
                      <div className="flex items-center gap-3">
                        <div className="w-10 h-10 bg-gradient-to-br from-blue-500 to-cyan-500 rounded-lg flex items-center justify-center">
                          <Server className="w-5 h-5 text-white" />
                        </div>
                        <div>
                          <p className="font-medium text-slate-900">{app.name}</p>
                          <p className="text-xs text-slate-500 font-mono">{app.namespace}</p>
                        </div>
                      </div>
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
                    </Link>
                  ))}
                </div>
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <div className="flex items-center justify-between">
                <div>
                  <CardTitle>Active Alerts</CardTitle>
                  <CardDescription>Alerts requiring attention</CardDescription>
                </div>
                <Button variant="ghost" size="sm" asChild>
                  <Link href="/monitoring" className="gap-1">
                    View all
                    <ArrowRight className="w-4 h-4" />
                  </Link>
                </Button>
              </div>
            </CardHeader>
            <CardContent>
              {loading ? (
                <div className="space-y-3">
                  {[1, 2, 3].map(i => (
                    <Skeleton key={i} className="h-16 w-full" />
                  ))}
                </div>
              ) : alerts.length === 0 ? (
                <div className="flex items-center justify-center py-12 text-slate-500">
                  <div className="text-center">
                    <Bell className="w-12 h-12 mx-auto mb-3 text-slate-300" />
                    <p className="font-medium">No active alerts</p>
                    <p className="text-sm text-slate-400 mt-1">All systems running smoothly</p>
                  </div>
                </div>
              ) : (
                <div className="space-y-3">
                  {alerts.map((alert) => (
                    <div
                      key={alert.id}
                      className={`p-3 rounded-lg border ${
                        alert.severity === 'critical'
                          ? 'bg-red-50 border-red-200'
                          : alert.severity === 'warning'
                          ? 'bg-yellow-50 border-yellow-200'
                          : 'bg-blue-50 border-blue-200'
                      }`}
                    >
                      <div className="flex items-start justify-between">
                        <div className="flex-1">
                          <div className="flex items-center gap-2">
                            <p className="font-medium text-sm">{alert.app_name}</p>
                            <Badge
                              className={
                                alert.severity === 'critical'
                                  ? 'bg-red-100 text-red-800 border-red-300'
                                  : alert.severity === 'warning'
                                  ? 'bg-yellow-100 text-yellow-800 border-yellow-300'
                                  : 'bg-blue-100 text-blue-800 border-blue-300'
                              }
                            >
                              {alert.severity}
                            </Badge>
                          </div>
                          <p className="text-xs text-slate-600 mt-1">{alert.message}</p>
                          <p className="text-xs text-slate-400 mt-1">
                            {new Date(alert.created_at).toLocaleString()}
                          </p>
                        </div>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </CardContent>
          </Card>
        </div>
      </main>
    </div>
  )
}
