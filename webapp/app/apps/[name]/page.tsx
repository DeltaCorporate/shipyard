'use client'

import { useState } from 'react'
import Link from 'next/link'
import { useParams } from 'next/navigation'
import { CollectorNotice, LoadError, Loading, PageHeader, Panel, Stats, Status } from '@/components/common'
import { Deployments } from '@/components/Deployments'
import { measures, UsageChart, type Measure } from '@/components/UsageChart'
import { Button } from '@/components/ui/button'
import { api, ApiError } from '@/lib/api'
import { formatAge, formatCpu, formatMemory, NONE } from '@/lib/format'
import type { AppDetails, HealthCheck, Period } from '@/lib/types'
import { useLive } from '@/lib/use-live'
import { cn } from '@/lib/utils'

function Choice<T extends string>({ label, options, value, onChange }: { label: string; options: readonly (readonly [T, string])[]; value: T; onChange: (value: T) => void }) {
  return (
    <div role="group" aria-label={label} className="flex rounded-lg bg-muted p-0.5">
      {options.map(([option, text]) => (
        <button
          key={option}
          type="button"
          aria-pressed={option === value}
          onClick={() => onChange(option)}
          className={cn('h-8 rounded-md px-3 text-sm transition-colors', option === value ? 'bg-card font-medium shadow-xs dark:bg-accent' : 'text-muted-foreground hover:text-foreground')}
        >
          {text}
        </button>
      ))}
    </div>
  )
}

function Health({ app, health }: { app: AppDetails; health: HealthCheck }) {
  const last = health.history[0]
  return (
    <div className="space-y-5 px-5 pb-5 text-sm">
      {last ? (
        <>
          <div className="flex items-center justify-between gap-4">
            <Status value={health.status} />
            <span className="text-muted-foreground">{formatAge(health.last_check)}</span>
          </div>
          {last.error && <p className="text-xs break-words text-negative-ink">{last.error}</p>}
          <div>
            <div className="flex h-8 gap-0.5" aria-hidden="true">
              {[...health.history].reverse().map((check) => (
                <span
                  key={check.timestamp}
                  title={`${new Date(check.timestamp).toLocaleTimeString('en-GB')}, ${check.status}, ${check.response_time} ms`}
                  className={cn('min-w-px flex-1 rounded-[1px]', check.status === 'healthy' ? 'bg-muted-foreground/40' : 'bg-negative')}
                />
              ))}
            </div>
            <p className="mt-2 text-xs text-muted-foreground">Last {health.history.length} checks, the latest on the right</p>
          </div>
          <Facts items={[
            ['Healthy over 24 hours', health.uptime_percent === null ? NONE : `${Math.floor(health.uptime_percent * 10) / 10}%`],
            ['Average answer', `${health.response_time} ms`],
            ['Last HTTP status', health.status_code || NONE],
          ]} />
        </>
      ) : <p className="text-muted-foreground">No check in the last 24 hours</p>}
      <Facts items={[['Liveness probe', app.probes.liveness || 'Not set'], ['Readiness probe', app.probes.readiness || 'Not set']]} />
    </div>
  )
}

function Facts({ items }: { items: [string, React.ReactNode][] }) {
  return (
    <dl className="space-y-3 text-sm">
      {items.map(([label, value]) => (
        <div key={label} className="flex justify-between gap-6">
          <dt className="shrink-0 text-muted-foreground">{label}</dt>
          <dd className="min-w-0 text-right break-words tabular-nums">{value}</dd>
        </div>
      ))}
    </dl>
  )
}

export default function AppPage() {
  const params = useParams<{ name: string }>()
  const name = decodeURIComponent(params.name)
  const [period, setPeriod] = useState<Period>('1h')
  const [measure, setMeasure] = useState<Measure>('cpu')
  const { data, error } = useLive(name, async () => {
    const [app, health] = await Promise.all([api.getApp(name), api.getAppHealth(name)])
    return { app, health }
  })
  const { data: metrics, error: metricsError } = useLive(`${name} ${period}`, () => api.getAppMetrics(name, period), true, period === '7d' ? 60_000 : undefined)

  const back = <Link href="/apps" className="hover:text-foreground">Applications</Link>
  if (error instanceof ApiError && error.status === 404) {
    return (
      <>
        <PageHeader title={name} detail={back} />
        <Panel className="p-5 text-sm">
          <p>Shipyard does not know this application</p>
          <Button variant="outline" asChild className="mt-4"><Link href="/apps">See all applications</Link></Button>
        </Panel>
      </>
    )
  }
  if (!data) return <><PageHeader title={name} detail={back} /><LoadError error={error} stale={false} />{!error && <Loading rows={6} />}</>

  const { app, health } = data
  const hasMetrics = metrics?.points.some((point) => point[measures[measure].key] !== null)
  const peak = metrics && { cpu: formatCpu(metrics.summary.cpu_max_millicores), memory: formatMemory(metrics.summary.memory_max_bytes), pods: '' }[measure]
  return (
    <>
      <PageHeader
        title={app.name}
        detail={<span className="flex flex-wrap items-center gap-x-4 gap-y-1">{back}<span className="text-foreground"><Status value={app.status} /></span>{app.namespace && <span>Namespace <span className="font-mono">{app.namespace}</span></span>}</span>}
      >
        {app.domains.map((domain) => (
          domain.startsWith('*') ? <span key={domain} className="px-3 text-sm text-muted-foreground">{domain}</span> :
          <Button key={domain} variant="outline" size="sm" asChild><a href={`https://${domain}`} target="_blank" rel="noreferrer">{domain}</a></Button>
        ))}
      </PageHeader>
      <LoadError error={error} stale />
      <CollectorNotice apps={[app]} />
      <Stats
        items={[
          { label: 'Pods ready', value: app.replicas ?? NONE, detail: app.desired_replicas === null ? 'not collected' : `of ${app.desired_replicas} wanted` },
          { label: 'CPU', value: formatCpu(app.cpu_millicores), detail: `limit ${app.resources.cpu || 'not known'} per pod` },
          { label: 'Memory', value: formatMemory(app.memory_bytes), detail: `limit ${app.resources.memory || 'not known'} per pod` },
          { label: 'Last deployed', value: formatAge(app.last_deployed), detail: app.version },
        ]}
      />
      <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_22rem]">
        <div className="min-w-0 space-y-6">
          <Panel
            title="Usage"
            action={
              <div className="flex flex-wrap gap-2">
                <Choice label="Measure" value={measure} onChange={setMeasure} options={[['cpu', 'CPU'], ['memory', 'Memory'], ['pods', 'Pods']]} />
                <Choice label="Period" value={period} onChange={setPeriod} options={[['1h', '1 h'], ['24h', '24 h'], ['7d', '7 d']]} />
              </div>
            }
          >
            <div className="px-3 pb-4 sm:px-5">
              {metricsError && <p role="alert" className="pb-3 text-sm text-negative-ink">{metricsError.message}</p>}
              {metrics && hasMetrics ? (
                <>
                  <UsageChart points={metrics.points} measure={measure} period={period} />
                  <p className="mt-3 text-xs text-muted-foreground">All pods together{peak && `, highest ${peak}`}</p>
                </>
              ) : (
                <p className="flex h-[300px] items-center justify-center text-sm text-muted-foreground">{metrics ? 'Nothing collected over this period' : metricsError ? '' : 'Loading'}</p>
              )}
            </div>
          </Panel>
          <Panel title="Deployments"><Deployments deployments={app.deployments} /></Panel>
        </div>
        <div className="min-w-0 space-y-6">
          <Panel title="Health"><Health app={app} health={health} /></Panel>
          <Panel title="Configuration">
            <div className="space-y-5 px-5 pb-5">
              <p className="text-sm text-muted-foreground">From the last successful deployment</p>
              <Facts items={[
                ['Port', app.port || NONE],
                ['Service', app.service_type || 'ClusterIP'],
                ['Autoscaling', app.scaling.max ? `${app.scaling.min} to ${app.scaling.max} pods at ${app.scaling.target_cpu}% CPU` : NONE],
                ['Images', app.cicd ? 'Set by your pipeline' : 'Set by paas.yaml'],
              ]} />
              <div className="text-sm">
                <p className="text-muted-foreground">Environment variables</p>
                {app.env_names.length > 0
                  ? <ul className="mt-2 space-y-1 font-mono text-xs leading-5">{app.env_names.map((variable) => <li key={variable} className="break-all">{variable}</li>)}</ul>
                  : <p className="mt-2">None</p>}
                <p className="mt-2 text-xs text-muted-foreground">Names only: values can be sensitive</p>
              </div>
            </div>
          </Panel>
        </div>
      </div>
    </>
  )
}
