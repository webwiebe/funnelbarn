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
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', margin: '0 0 8px' }}>
        <h2 style={{ fontSize: 14, fontWeight: 600, color: C.text, margin: 0 }}>Views per day</h2>
        <div style={{ display: 'flex', gap: 12, fontSize: 12, color: C.muted }}>
          {([['Views', C.amber], ['Visits', C.success]] as const).map(([name, colour]) => (
            <span key={name} style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}>
              <span aria-hidden style={{ width: 10, height: 3, borderRadius: 2, background: colour }} />
              {name}
            </span>
          ))}
        </div>
      </div>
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
