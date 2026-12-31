'use client'

import { useState } from 'react'
import { Pause, Play } from 'lucide-react'
import { Alerts } from '@/components/Alerts'
import { AppTable, NoApps } from '@/components/AppTable'
import { CollectorNotice, LoadError, Loading, PageHeader, Panel, Stats } from '@/components/common'
import { Button } from '@/components/ui/button'
import { api } from '@/lib/api'
import { formatCpu, formatMemory } from '@/lib/format'
import type { App } from '@/lib/types'
import { useLive } from '@/lib/use-live'

function Ranking({ apps, value, format }: { apps: App[]; value: (app: App) => number | null; format: (value: number | null) => string }) {
  const ranked = apps.filter((app) => value(app) !== null).sort((a, b) => value(b)! - value(a)!).slice(0, 5)
  const highest = Math.max(...ranked.map((app) => value(app)!), 1)
  if (ranked.length === 0) return <p className="px-5 pb-5 text-sm text-muted-foreground">Nothing collected in the last 5 minutes</p>
  return (
    <ol className="space-y-4 px-5 pt-1 pb-5 text-sm">
      {ranked.map((app, i) => (
        <li key={app.name}>
          <div className="flex justify-between gap-4">
            <span className="truncate">{app.name}</span>
            <span className="shrink-0 tabular-nums">{format(value(app))}</span>
          </div>
          <div className="mt-2 h-1 rounded-full bg-muted">
            <div className={`h-1 rounded-full ${i === 0 ? 'bg-brand' : 'bg-muted-foreground/60'}`} style={{ width: `${(value(app)! / highest) * 100}%` }} />
          </div>
        </li>
      ))}
    </ol>
  )
}

export default function MonitoringPage() {
  const [live, setLive] = useState(true)
  const { data, error, reload } = useLive('monitoring', async () => {
    const [summary, alerts] = await Promise.all([api.getMonitoringSummary(), api.getAlerts()])
    return { summary, alerts }
  }, live)
  const header = (
    <PageHeader title="Monitoring" detail={live ? 'New data every 5 seconds' : 'Paused'}>
      <Button variant="outline" onClick={() => setLive(!live)}>
        {live ? <Pause strokeWidth={1.5} /> : <Play strokeWidth={1.5} />}
        {live ? 'Pause' : 'Resume'}
      </Button>
    </PageHeader>
  )
  if (!data) return <>{header}<LoadError error={error} stale={false} />{!error && <Loading />}</>

  const { summary, alerts } = data
  const active = alerts.filter((alert) => alert.status === 'active').length
  return (
    <>
      {header}
      <LoadError error={error} stale />
      <CollectorNotice apps={summary.apps} />
      <Stats
        items={[
          { label: 'CPU in use', value: formatCpu(summary.cpu_millicores), detail: 'all applications together' },
          { label: 'Memory in use', value: formatMemory(summary.memory_bytes), detail: 'all applications together' },
          { label: 'Pods ready', value: summary.running_pods, detail: 'at the last collection' },
          { label: 'Active alerts', value: active, detail: `${alerts.length - active} acknowledged` },
        ]}
      />
      <Panel title="Alerts" className="mb-6"><Alerts alerts={alerts} onChange={reload} /></Panel>
      <div className="mb-6 grid gap-6 md:grid-cols-2">
        <Panel title="Most CPU"><Ranking apps={summary.apps} value={(app) => app.cpu_millicores} format={formatCpu} /></Panel>
        <Panel title="Most memory"><Ranking apps={summary.apps} value={(app) => app.memory_bytes} format={formatMemory} /></Panel>
      </div>
      <Panel title="All applications" className="overflow-hidden">
        {summary.apps.length > 0 ? <AppTable apps={summary.apps} /> : <NoApps />}
      </Panel>
    </>
  )
}
