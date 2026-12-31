import Link from 'next/link'
import { Status } from '@/components/common'
import { formatAge, formatDate } from '@/lib/format'
import type { Deployment } from '@/lib/types'

export function Deployments({ deployments, showApp }: { deployments: Deployment[]; showApp?: boolean }) {
  if (deployments.length === 0) return <p className="px-5 pb-5 text-sm text-muted-foreground">No deployment made from this machine yet</p>
  return (
    <ul className="divide-y border-t">
      {deployments.map((deployment) => (
        <li key={`${deployment.app_name} ${deployment.version}`} className="flex items-start justify-between gap-4 px-5 py-3 text-sm">
          <div className="min-w-0">
            {showApp && (
              <Link href={`/apps/${encodeURIComponent(deployment.app_name)}`} className="font-medium hover:text-brand-ink">{deployment.app_name}</Link>
            )}
            <p className="truncate font-mono text-xs leading-5 text-muted-foreground" title={deployment.image}>{deployment.image}</p>
            <p className="text-xs leading-5 text-muted-foreground">
              {deployment.version}{deployment.rollback_to && `, back to ${deployment.rollback_to}`}
            </p>
            {deployment.error && <p className="mt-1 text-xs break-words text-negative-ink">{deployment.error}</p>}
          </div>
          <div className="shrink-0 text-right">
            <Status value={deployment.status} />
            <p className="mt-0.5 text-xs text-muted-foreground" title={formatDate(deployment.deployed_at)}>{formatAge(deployment.deployed_at)}</p>
          </div>
        </li>
      ))}
    </ul>
  )
}
