import type { PageCounts, Timing } from '../../lib/api.pages'
import { percent } from './format'
import { Tile } from './PageStats'

const GRID = { display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(140px, 1fr))', gap: 12 } as const

function duration(ms: number | null): string {
  if (ms === null) return '–'
  return ms < 1000 ? `${ms} ms` : `${(ms / 1000).toFixed(1)} s`
}

export function DetailStats({ totals, timing }: { totals: PageCounts; timing: Timing }) {
  return (
    <>
      <div style={GRID}>
        <Tile label="Views" value={totals.views.toLocaleString()} hint="Page views in the period" />
        <Tile label="Visits" value={totals.visits.toLocaleString()} hint="Sessions that saw the page, counted per day" />
        <Tile label="Returning" value={totals.returning_visits.toLocaleString()} hint="Visits by someone seen before" />
        <Tile label="Engaged" value={percent(totals.engagement_rate)} hint="Views that lasted 15 seconds or passed half the page" />
        <Tile label="Bounce rate" value={percent(totals.bounce_rate)} hint="Visitors who landed, saw nothing else and did not engage" />
        <Tile label="Exit rate" value={percent(totals.exit_rate)} hint="Views after which the visitor left the site" />
      </div>
      {timing.samples > 0 && (
        <div style={GRID}>
          <Tile label="Largest paint" value={duration(timing.lcp_ms)} hint="Three in four views painted the largest element within this time" />
          <Tile label="First paint" value={duration(timing.fcp_ms)} hint="Three in four views painted something within this time" />
          <Tile label="Server response" value={duration(timing.ttfb_ms)} hint="Three in four views got the first byte within this time" />
        </div>
      )}
    </>
  )
}
