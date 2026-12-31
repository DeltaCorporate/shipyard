'use client'

import Link from 'next/link'
import { Alerts } from '@/components/Alerts'
import { NoApps } from '@/components/AppTable'
import { CollectorNotice, LoadError, Loading, PageHeader, Panel, Stats } from '@/components/common'
import { Deployments } from '@/components/Deployments'
import { Quay } from '@/components/Quay'
import { Button } from '@/components/ui/button'
import { api } from '@/lib/api'
import { formatCpu, formatMemory, plural } from '@/lib/format'
import { useLive } from '@/lib/use-live'

export default function OverviewPage() {
  const { data, error, reload } = useLive('overview', async () => {
    const [summary, alerts] = await Promise.all([api.getMonitoringSummary(), api.getAlerts()])
    return { summary, alerts }
  })
  const header = (
    <PageHeader title="Overview">
      <Button asChild><Link href="/deploy">Prepare a deployment</Link></Button>
    </PageHeader>
  )
  if (!data) return <>{header}<LoadError error={error} stale={false} />{!error && <Loading />}</>

  const { summary, alerts } = data
  const running = summary.apps.filter((app) => app.status === 'running').length
  const wanted = summary.apps.reduce((total, app) => total + Math.max(app.desired_replicas ?? 0, app.replicas ?? 0), 0)
  const acknowledged = alerts.filter((alert) => alert.status === 'acknowledged').length
  const active = alerts.filter((alert) => alert.status === 'active')
  return (
    <>
      {header}
      <LoadError error={error} stale />
      <CollectorNotice apps={summary.apps} />
      <Stats
        items={[
          { label: 'Applications', value: summary.total_apps, detail: `${running} running` },
          { label: 'Pods ready', value: summary.running_pods, detail: `of ${wanted} wanted` },
          { label: 'Active alerts', value: active.length, detail: `${acknowledged} acknowledged` },
          { label: 'Deployments in 24 h', value: summary.deployments_last_day, detail: 'from the machine of the API' },
        ]}
      />
      <Panel
        title="On the quay"
        className="mb-6"
        action={summary.apps.length > 0 && (
          <p className="text-sm text-muted-foreground tabular-nums">
            {formatCpu(summary.cpu_millicores)} CPU and {formatMemory(summary.memory_bytes)} memory in use
          </p>
        )}
      >
        {summary.apps.length > 0 ? <Quay apps={summary.apps} alerts={new Set(active.map((alert) => alert.app_name))} /> : <NoApps />}
      </Panel>
      <div className="grid items-start gap-6 xl:grid-cols-[3fr_2fr]">
        <Panel title="Recent deployments" action={<Link href="/apps" className="text-sm text-brand-ink hover:underline">{plural(summary.total_apps, 'application')}</Link>}>
          <Deployments deployments={summary.recent_deployments} showApp />
        </Panel>
        <Panel title="Needs attention"><Alerts alerts={alerts} onChange={reload} /></Panel>
      </div>
    </>
  )
}
