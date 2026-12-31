'use client'

import { Area, AreaChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { formatCpu, formatDate, formatMemory } from '@/lib/format'
import type { MetricPoint, Period } from '@/lib/types'

export const measures = {
  cpu: { label: 'CPU', key: 'cpu_millicores', format: formatCpu },
  memory: { label: 'Memory', key: 'memory_bytes', format: formatMemory },
  pods: { label: 'Pods', key: 'pods', format: (value: number | null) => (value === null ? '–' : `${Math.round(value * 10) / 10}`) },
} as const
export type Measure = keyof typeof measures

const tick = { fill: 'var(--muted-foreground)', fontSize: 12, fontFamily: 'var(--font-plex-mono)' }

export function UsageChart({ points, measure, period }: { points: MetricPoint[]; measure: Measure; period: Period }) {
  const { label, key, format } = measures[measure]
  const time = (date: string) => new Date(date).toLocaleString('en-GB', period === '7d' ? { weekday: 'short', day: 'numeric' } : { hour: '2-digit', minute: '2-digit' })
  // A value alone between two gaps would draw nothing: give it a dot
  const isAlone = (i: number) => points[i]?.[key] != null && points[i - 1]?.[key] == null && points[i + 1]?.[key] == null
  return (
    <ResponsiveContainer width="100%" height={300}>
      <AreaChart data={points} margin={{ top: 8, right: 24, bottom: 0, left: 0 }}>
        <CartesianGrid vertical={false} stroke="var(--border)" />
        <XAxis dataKey="timestamp" tickFormatter={time} tick={tick} tickLine={false} axisLine={false} minTickGap={56} />
        <YAxis tickFormatter={(value) => format(value)} tick={tick} tickLine={false} axisLine={false} width={76} allowDecimals={measure !== 'pods'} domain={[0, 'auto']} />
        <Tooltip
          cursor={{ stroke: 'var(--muted-foreground)', strokeDasharray: '3 3' }}
          content={({ active, payload }) => {
            const point = active && (payload?.[0]?.payload as MetricPoint | undefined)
            if (!point) return null
            return (
              <div className="rounded-lg border bg-popover px-3 py-2 text-sm shadow-sm">
                <p className="text-xs text-muted-foreground">{formatDate(point.timestamp)}</p>
                <p className="mt-0.5 tabular-nums">{label} {format(point[key])}</p>
              </div>
            )
          }}
        />
        <Area
          type={measure === 'pods' ? 'step' : 'monotone'}
          dataKey={key}
          stroke="var(--brand)"
          strokeWidth={2}
          fill="var(--brand)"
          fillOpacity={0.1}
          isAnimationActive={false}
          activeDot={{ r: 4 }}
          dot={({ index, cx, cy }: { index?: number; cx?: number; cy?: number }) => (
            <circle key={index} cx={cx ?? 0} cy={cy ?? 0} r={index !== undefined && isAlone(index) ? 2.5 : 0} fill="var(--brand)" />
          )}
        />
      </AreaChart>
    </ResponsiveContainer>
  )
}
