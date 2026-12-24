import { C } from '../../lib/theme'
import type { PageCounts } from '../../lib/api.pages'
import { percent } from './format'

export function Tile({ label, value, hint }: { label: string; value: string; hint: string }) {
  return (
    <div title={hint} style={{ background: C.surface, border: `1px solid ${C.border}`, borderRadius: 10, padding: '0.9rem 1rem' }}>
      <div style={{ fontSize: 12, color: C.muted }}>{label}</div>
      <div style={{ fontSize: 24, fontWeight: 700, color: C.text, marginTop: 4, fontVariantNumeric: 'tabular-nums' }}>{value}</div>
    </div>
  )
}

/** The totals of every page that matches the filters. */
export function PageStats({ pages, totals }: { pages: number; totals: PageCounts }) {
  return (
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(150px, 1fr))', gap: 12 }}>
      <Tile label="Pages" value={pages.toLocaleString()} hint="Pages with at least one view in the period" />
      <Tile label="Views" value={totals.views.toLocaleString()} hint="Page views in the period" />
      <Tile label="Engaged" value={percent(totals.engagement_rate)} hint="Views that lasted 15 seconds or passed half the page" />
      <Tile label="Bounce rate" value={percent(totals.bounce_rate)} hint="Visitors who landed, saw nothing else and did not engage" />
    </div>
  )
}
