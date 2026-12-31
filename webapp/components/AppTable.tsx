import Link from 'next/link'
import { Pods, Status } from '@/components/common'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { formatAge, formatCpu, formatMemory } from '@/lib/format'
import type { App } from '@/lib/types'

export function AppTable({ apps }: { apps: App[] }) {
  return (
    <Table>
      <TableHeader>
        <TableRow className="hover:bg-transparent">
          <TableHead className="pl-5">Application</TableHead>
          <TableHead>Status</TableHead>
          <TableHead>Pods</TableHead>
          <TableHead className="hidden text-right sm:table-cell">CPU</TableHead>
          <TableHead className="hidden text-right sm:table-cell">Memory</TableHead>
          <TableHead className="hidden pl-8 xl:table-cell">Image</TableHead>
          <TableHead className="hidden pr-5 text-right md:table-cell">Deployed</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {apps.map((app) => (
          <TableRow key={app.name} className="relative">
            <TableCell className="pl-5">
              {/* The link covers the whole row */}
              <Link href={`/apps/${encodeURIComponent(app.name)}`} className="font-medium outline-none after:absolute after:inset-0 focus-visible:after:ring-2 focus-visible:after:ring-ring focus-visible:after:ring-inset">
                {app.name}
              </Link>
              {app.namespace && app.namespace !== app.name && (
                <span className="block font-mono text-xs text-muted-foreground">{app.namespace}</span>
              )}
            </TableCell>
            <TableCell><Status value={app.status} /></TableCell>
            <TableCell><Pods app={app} /></TableCell>
            <TableCell className="hidden text-right tabular-nums sm:table-cell">{formatCpu(app.cpu_millicores)}</TableCell>
            <TableCell className="hidden text-right tabular-nums sm:table-cell">{formatMemory(app.memory_bytes)}</TableCell>
            <TableCell className="hidden max-w-72 truncate pl-8 font-mono text-xs text-muted-foreground xl:table-cell" title={app.image}>{app.image}</TableCell>
            <TableCell className="hidden pr-5 text-right text-muted-foreground md:table-cell">{formatAge(app.last_deployed)}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

export function NoApps() {
  return (
    <div className="px-5 pt-2 pb-8 text-sm text-muted-foreground">
      <p className="text-base text-foreground">The quay is empty</p>
      <p className="mt-1 max-w-prose">
        Applications appear here after a first <code className="font-mono">shipyard deploy</code>, made by the user account that runs the API.
        {' '}<Link href="/deploy" className="text-brand-ink underline underline-offset-4">Prepare a paas.yaml</Link>
      </p>
    </div>
  )
}
