import Link from 'next/link'
import { Logo } from '@/components/Logo'
import type { App } from '@/lib/types'
import { cn } from '@/lib/utils'

const TALLEST = 6

// Quay shows every app as a stack of containers, one per pod, next to the ship.
export function Quay({ apps, alerts }: { apps: App[]; alerts: Set<string> }) {
  return (
    <>
      <div className="flex items-end overflow-x-auto px-5 pt-4 pb-5">
        <ul className="flex min-w-0 flex-1 items-end">
          {apps.map((app) => {
            const ready = app.replicas ?? 0
            const wanted = Math.max(app.desired_replicas ?? 0, ready)
            const shown = Math.min(wanted, TALLEST)
            const missing = Math.min(wanted - ready, shown)
            const alert = alerts.has(app.name)
            return (
              <li key={app.name} className="max-w-44 min-w-28 flex-1">
                <Link href={`/apps/${encodeURIComponent(app.name)}`} className="group block rounded-lg outline-none focus-visible:ring-[3px] focus-visible:ring-ring/40">
                  <span className="flex h-44 flex-col justify-end gap-0.5 border-b-2 border-foreground/70 px-3">
                    {wanted > TALLEST && <span className="mb-1 text-center text-xs text-muted-foreground">+{wanted - TALLEST}</span>}
                    {wanted === 0 && (
                      <span className="pb-2 text-center text-xs text-muted-foreground">{app.status === 'stopped' ? 'Stopped' : 'No data'}</span>
                    )}
                    {Array.from({ length: shown }, (_, i) => (
                      <span
                        key={i}
                        className={cn(
                          'h-6 rounded-[3px]',
                          i < missing
                            ? 'border border-dashed border-muted-foreground'
                            : cn('ribs transition-opacity group-hover:opacity-85', alert ? 'bg-signal' : 'bg-brand'),
                        )}
                      />
                    ))}
                  </span>
                  <span className="block truncate px-2 pt-2 text-center text-sm group-hover:text-brand-ink">{app.name}</span>
                  <span className="block text-center text-xs text-muted-foreground tabular-nums">
                    {app.replicas === null ? 'unknown' : `${ready} of ${wanted} ready`}
                  </span>
                </Link>
              </li>
            )
          })}
        </ul>
        <div className="hidden shrink-0 pl-6 xl:block" aria-hidden="true">
          <Logo className="h-44 w-36" />
          <div className="h-11" />
        </div>
      </div>
      <ul className="flex flex-wrap gap-x-5 gap-y-1 border-t px-5 py-3 text-xs text-muted-foreground">
        {[['bg-brand', 'Pod ready'], ['border border-dashed border-muted-foreground', 'Pod missing'], ['bg-signal', 'Active alert']].map(([look, label]) => (
          <li key={label} className="flex items-center gap-2"><span className={cn('h-2.5 w-4 rounded-[2px]', look)} />{label}</li>
        ))}
      </ul>
    </>
  )
}
