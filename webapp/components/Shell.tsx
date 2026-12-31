'use client'

import { useEffect, useState } from 'react'
import Link from 'next/link'
import { usePathname } from 'next/navigation'
import { Activity, Boxes, FileCode, LayoutDashboard, Menu, Moon, Rocket, Sun } from 'lucide-react'
import { Logo } from '@/components/Logo'
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { API_BASE_URL } from '@/lib/api'
import { cn } from '@/lib/utils'

const groups = [
  {
    label: 'Your server',
    links: [
      { href: '/', label: 'Overview', icon: LayoutDashboard },
      { href: '/apps', label: 'Applications', icon: Boxes },
      { href: '/monitoring', label: 'Monitoring', icon: Activity },
    ],
  },
  {
    label: 'Ship',
    links: [
      { href: '/deploy', label: 'Prepare a deployment', icon: Rocket },
      { href: '/generator', label: 'paas.yaml generator', icon: FileCode },
    ],
  },
]

function Brand() {
  return (
    <Link href="/" className="flex items-center gap-2 rounded-md px-2 text-base font-semibold">
      <Logo className="h-7 w-6" />
      Shipyard
    </Link>
  )
}

function ThemeButton() {
  const toggle = () => {
    const dark = document.documentElement.classList.toggle('dark')
    localStorage.setItem('shipyard-theme', dark ? 'dark' : 'light')
  }
  return (
    <button
      type="button"
      onClick={toggle}
      className="flex h-9 w-full items-center gap-2.5 rounded-lg px-2.5 text-sm text-muted-foreground transition-colors hover:bg-sidebar-accent hover:text-foreground"
    >
      <Moon className="size-4 dark:hidden" strokeWidth={1.5} />
      <Sun className="hidden size-4 dark:block" strokeWidth={1.5} />
      <span className="dark:hidden">Dark theme</span>
      <span className="hidden dark:inline">Light theme</span>
    </button>
  )
}

function Navigation({ onNavigate }: { onNavigate?: () => void }) {
  const pathname = usePathname()
  return (
    <>
      <nav className="flex-1 space-y-6">
        {groups.map((group) => (
          <div key={group.label}>
            <p className="mb-2 px-2.5 text-xs text-muted-foreground">{group.label}</p>
            <ul className="space-y-0.5">
              {group.links.map(({ href, label, icon: Icon }) => {
                const active = href === '/' ? pathname === '/' : pathname.startsWith(href)
                return (
                  <li key={href}>
                    <Link
                      href={href}
                      onClick={onNavigate}
                      aria-current={active ? 'page' : undefined}
                      className={cn(
                        'flex h-9 items-center gap-2.5 rounded-lg px-2.5 text-sm transition-colors hover:bg-sidebar-accent',
                        active ? 'bg-sidebar-accent font-medium' : 'text-muted-foreground hover:text-foreground',
                      )}
                    >
                      <Icon className={cn('size-4', active && 'text-brand-ink')} strokeWidth={1.5} />
                      {label}
                    </Link>
                  </li>
                )
              })}
            </ul>
          </div>
        ))}
      </nav>
      <div className="space-y-2">
        <ThemeButton />
        <p className="truncate px-2.5 font-mono text-xs text-muted-foreground" title={`API: ${API_BASE_URL}`}>
          {API_BASE_URL.replace(/^https?:\/\//, '')}
        </p>
      </div>
    </>
  )
}

export function Shell({ children }: { children: React.ReactNode }) {
  const [open, setOpen] = useState(false)
  const pathname = usePathname()
  useEffect(() => setOpen(false), [pathname])

  return (
    <div className="min-h-dvh lg:grid lg:grid-cols-[248px_minmax(0,1fr)]">
      <aside className="sticky top-0 hidden h-dvh flex-col gap-8 border-r bg-sidebar px-3 py-5 lg:flex">
        <Brand />
        <Navigation />
      </aside>

      <header className="sticky top-0 z-20 flex h-14 items-center justify-between border-b bg-background px-3 lg:hidden">
        <Brand />
        <button
          type="button"
          onClick={() => setOpen(true)}
          aria-label="Open the menu"
          className="flex size-10 items-center justify-center rounded-lg text-muted-foreground transition-colors hover:bg-accent"
        >
          <Menu className="size-5" strokeWidth={1.5} />
        </button>
      </header>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent aria-describedby={undefined} className="flex min-h-96 max-w-[calc(100%-2rem)] flex-col gap-6 sm:max-w-sm">
          <DialogTitle className="px-2.5 text-base font-medium">Menu</DialogTitle>
          <Navigation onNavigate={() => setOpen(false)} />
        </DialogContent>
      </Dialog>

      <main className="mx-auto w-full max-w-[1440px] px-4 py-6 sm:px-6 lg:px-8 lg:py-8">{children}</main>
    </div>
  )
}
