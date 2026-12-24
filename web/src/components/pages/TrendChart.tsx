import { Area, AreaChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { C } from '../../lib/theme'
import type { DayCounts } from '../../lib/api.pages'

const tick = { fill: C.muted, fontSize: 12 }

function dayLabel(day: string): string {
  return new Date(`${day}T00:00:00Z`).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', timeZone: 'UTC' })
}

/** Views and visits of a page for every day of the period. */
export function TrendChart({ series }: { series: DayCounts[] }) {
  const data = series.map((d) => ({ day: dayLabel(d.day), Views: d.views, Visits: d.visits }))
  return (
    <section aria-label="Views per day" style={{ background: C.surface, border: `1px solid ${C.border}`, borderRadius: 12, padding: '0.9rem 1rem' }}>
      <h2 style={{ fontSize: 14, fontWeight: 600, color: C.text, margin: '0 0 8px' }}>Views per day</h2>
      <div style={{ height: 220 }}>
        <ResponsiveContainer width="100%" height="100%">
          <AreaChart data={data} margin={{ top: 4, right: 4, left: -20, bottom: 0 }}>
            <CartesianGrid strokeDasharray="3 3" stroke={C.border} />
            <XAxis dataKey="day" tick={tick} axisLine={false} tickLine={false} />
            <YAxis tick={tick} axisLine={false} tickLine={false} allowDecimals={false} />
            <Tooltip contentStyle={{ background: C.surface, border: `1px solid ${C.border}`, borderRadius: 8 }} labelStyle={{ color: C.text }} />
            <Area type="monotone" dataKey="Views" stroke={C.amber} strokeWidth={2} fill={C.amber} fillOpacity={0.15} dot={false} />
            <Area type="monotone" dataKey="Visits" stroke={C.success} strokeWidth={2} fill="none" dot={false} />
          </AreaChart>
        </ResponsiveContainer>
      </div>
    </section>
  )
}
