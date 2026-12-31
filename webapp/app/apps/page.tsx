'use client'

import { useState } from 'react'
import Link from 'next/link'
import { Search } from 'lucide-react'
import { AppTable, NoApps } from '@/components/AppTable'
import { CollectorNotice, LoadError, Loading, PageHeader, Panel } from '@/components/common'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { api } from '@/lib/api'
import { plural } from '@/lib/format'
import { useLive } from '@/lib/use-live'

export default function AppsPage() {
  const [search, setSearch] = useState('')
  const { data: apps, error } = useLive('apps', api.getApps)
  const words = search.trim().toLowerCase()
  const found = (apps ?? []).filter((app) => [app.name, app.namespace, app.image].some((text) => text.toLowerCase().includes(words)))

  return (
    <>
      <PageHeader title="Applications" detail={apps && plural(apps.length, 'application')}>
        <div className="relative">
          <Search className="absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" strokeWidth={1.5} />
          <Input aria-label="Search by name, namespace or image" placeholder="Search" value={search} onChange={(event) => setSearch(event.target.value)} className="w-56 pl-9" />
        </div>
        <Button asChild><Link href="/deploy">Prepare a deployment</Link></Button>
      </PageHeader>
      <LoadError error={error} stale={!!apps} />
      {!apps && !error && <Loading rows={6} />}
      {apps && (
        <>
          <CollectorNotice apps={apps} />
          <Panel className="overflow-hidden">
            {found.length > 0 ? <AppTable apps={found} />
              : apps.length === 0 ? <div className="pt-6"><NoApps /></div>
              : <p className="p-5 text-sm text-muted-foreground">No application matches “{search.trim()}”</p>}
          </Panel>
        </>
      )}
    </>
  )
}
