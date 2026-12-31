'use client'

import { useState } from 'react'
import { Check, Copy } from 'lucide-react'
import type { App, AppStatus, Deployment, HealthStatus } from '@/lib/types'
import { cn } from '@/lib/utils'

export function PageHeader({ title, detail, children }: { title: string; detail?: React.ReactNode; children?: React.ReactNode }) {
  return (
    <div className="mb-6 flex flex-wrap items-end justify-between gap-x-6 gap-y-4">
      <title>{`${title} · Shipyard`}</title>
      <div className="min-w-0">
        <h1 className="text-2xl font-medium break-words">{title}</h1>
        {detail && <div className="mt-1 text-sm text-muted-foreground">{detail}</div>}
      </div>
      {children && <div className="flex flex-wrap items-center gap-2">{children}</div>}
    </div>
  )
}

export function Panel({ title, action, className, children }: {
  title?: React.ReactNode; action?: React.ReactNode; className?: string; children: React.ReactNode
}) {
  return (
    <section className={cn('min-w-0 rounded-xl border bg-card', className)}>
      {title && (
        <div className="flex min-h-14 flex-wrap items-center justify-between gap-x-4 gap-y-2 px-5 py-3">
          <h2 className="text-base font-medium">{title}</h2>
          {action}
        </div>
      )}
      {children}
    </section>
  )
}

export function Stats({ items }: { items: { label: string; value: React.ReactNode; detail?: React.ReactNode }[] }) {
  return (
    <dl className="mb-6 grid grid-cols-2 gap-px overflow-hidden rounded-xl border bg-border bg-clip-padding lg:grid-cols-4">
      {items.map(({ label, value, detail }) => (
        <div key={label} className="bg-card p-4 sm:px-5">
          <dt className="text-sm text-muted-foreground">{label}</dt>
          <dd className="mt-2 text-2xl leading-8 font-medium tabular-nums">{value}</dd>
          <dd className="mt-1 text-xs text-muted-foreground tabular-nums">{detail}</dd>
        </div>
      ))}
    </dl>
  )
}

const labels: Record<AppStatus | HealthStatus | Deployment['status'], [string, string]> = {
  running: ['Running', 'bg-positive'],
  degraded: ['Pods missing', 'bg-signal'],
  down: ['Down', 'bg-negative'],
  stopped: ['Stopped', 'border border-muted-foreground'],
  unknown: ['No recent data', 'border border-muted-foreground'],
  healthy: ['Healthy', 'bg-positive'],
  unhealthy: ['Unhealthy', 'bg-negative'],
  timeout: ['Timed out', 'bg-negative'],
  error: ['No answer', 'bg-negative'],
  success: ['Deployed', 'bg-positive'],
  failed: ['Failed', 'bg-negative'],
  pending: ['In progress', 'bg-brand'],
}

export function Status({ value }: { value: keyof typeof labels }) {
  const [label, dot] = labels[value] ?? [value, 'bg-muted-foreground']
  return (
    <span className="inline-flex items-center gap-2 whitespace-nowrap">
      <span className={cn('size-2 shrink-0 rounded-full', dot)} />
      {label}
    </span>
  )
}

// Pods draws one container per wanted pod: filled when it is ready, outlined when it is missing.
export function Pods({ app }: { app: App }) {
  if (app.replicas === null) return <span className="text-muted-foreground">–</span>
  const wanted = Math.max(app.desired_replicas ?? 0, app.replicas)
  return (
    <span className="inline-flex items-center gap-2 tabular-nums">
      <span className="flex gap-0.5" aria-hidden="true">
        {Array.from({ length: Math.min(wanted, 6) }, (_, i) => (
          <span
            key={i}
            className={cn('h-2.5 w-4 rounded-[2px]', i < app.replicas! ? 'bg-brand' : 'border border-dashed border-signal')}
          />
        ))}
      </span>
      <span>{app.replicas}/{wanted}</span>
    </span>
  )
}

export function CopyCommand({ command }: { command: string }) {
  const [copied, setCopied] = useState(false)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(command)
      setCopied(true)
      setTimeout(() => setCopied(false), 1500)
    } catch {
      // Browsers refuse the clipboard over plain HTTP: the text can still be selected
    }
  }
  return (
    <span className="inline-flex h-9 max-w-full items-center gap-2 rounded-lg border bg-muted pr-1 pl-3 font-mono text-sm">
      <code className="truncate select-all">{command}</code>
      <button
        type="button"
        onClick={copy}
        aria-label={copied ? 'Copied' : `Copy ${command}`}
        className="flex size-7 shrink-0 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
      >
        {copied ? <Check className="size-4 text-positive" strokeWidth={1.5} /> : <Copy className="size-4" strokeWidth={1.5} />}
      </button>
    </span>
  )
}

export function Notice({ title, tone = 'signal', children }: { title: string; tone?: 'signal' | 'negative'; children?: React.ReactNode }) {
  return (
    <div
      role="status"
      className={cn('mb-6 rounded-xl border bg-card p-4 sm:px-5', tone === 'signal' ? 'border-signal/50' : 'border-negative/50')}
    >
      <p className="text-sm font-medium">{title}</p>
      {children && <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-3 text-sm text-muted-foreground">{children}</div>}
    </div>
  )
}

export function LoadError({ error, stale }: { error?: Error; stale: boolean }) {
  if (!error) return null
  return (
    <Notice title={error.message} tone="negative">
      {stale ? 'This page shows the last data received and keeps trying' : 'This page keeps trying every 5 seconds'}
    </Notice>
  )
}

// Metrics only arrive while the CLI collects them: without this, an idle collector looks like an outage.
export function CollectorNotice({ apps }: { apps: App[] }) {
  if (apps.length === 0 || apps.some((app) => app.status !== 'unknown')) return null
  return (
    <Notice title="No metrics in the last 5 minutes">
      Pods, CPU and memory are collected while this command runs
      <CopyCommand command="shipyard monitor" />
    </Notice>
  )
}

export function Loading({ rows = 4 }: { rows?: number }) {
  return (
    <div role="status" aria-label="Loading" className="space-y-3 rounded-xl border bg-card p-5">
      {Array.from({ length: rows }, (_, i) => <div key={i} className="h-9 rounded-lg bg-muted" />)}
    </div>
  )
}
