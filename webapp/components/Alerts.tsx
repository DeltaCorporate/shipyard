'use client'

import { useState } from 'react'
import Link from 'next/link'
import { Button } from '@/components/ui/button'
import { api } from '@/lib/api'
import { formatAge } from '@/lib/format'
import type { Alert } from '@/lib/types'
import { cn } from '@/lib/utils'

export function Alerts({ alerts, onChange }: { alerts: Alert[]; onChange: () => void }) {
  const [failure, setFailure] = useState('')
  const [busy, setBusy] = useState(0)
  const act = async (alert: Alert, action: (id: number) => Promise<unknown>) => {
    setBusy(alert.id)
    try {
      await action(alert.id)
      setFailure('')
    } catch (error) {
      setFailure((error as Error).message)
    }
    setBusy(0)
    onChange()
  }

  if (alerts.length === 0) return <p className="px-5 pb-5 text-sm text-muted-foreground">Nothing needs your attention</p>
  return (
    <>
      {failure && <p role="alert" className="px-5 pb-3 text-sm text-negative-ink">{failure}</p>}
      <ul className="divide-y border-t">
        {alerts.map((alert) => (
          <li key={alert.id} className="flex flex-wrap items-center justify-between gap-3 px-5 py-3">
            <div className="min-w-0 text-sm">
              <p className="flex flex-wrap items-center gap-x-2">
                <Link href={`/apps/${encodeURIComponent(alert.app_name)}`} className="font-medium hover:text-brand-ink">{alert.app_name}</Link>
                <span className={cn('text-xs', alert.severity === 'critical' ? 'text-negative-ink' : alert.severity === 'warning' ? 'text-signal-ink' : 'text-muted-foreground')}>
                  {alert.severity === 'critical' ? 'Critical' : alert.severity === 'warning' ? 'Warning' : 'Info'}
                </span>
              </p>
              <p className="mt-0.5 break-words">{alert.message}</p>
              <p className="mt-0.5 text-xs text-muted-foreground">
                {formatAge(alert.created_at)}{alert.status === 'acknowledged' && ', acknowledged'}
              </p>
            </div>
            <div className="flex gap-2">
              {alert.status === 'active' && (
                <Button size="sm" variant="outline" disabled={busy === alert.id} onClick={() => act(alert, api.acknowledgeAlert)}>Acknowledge</Button>
              )}
              <Button size="sm" variant="outline" disabled={busy === alert.id} onClick={() => act(alert, api.resolveAlert)}>Resolve</Button>
            </div>
          </li>
        ))}
      </ul>
    </>
  )
}
