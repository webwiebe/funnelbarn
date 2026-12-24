import { Link } from 'react-router-dom'
import { C } from '../../lib/theme'
import type { PageOverviewData, PageRow } from '../../lib/api.pages'
import { percent, splitPage } from './format'
import { TrendChart } from './TrendChart'

interface RankingProps {
  title: string
  /** What the number on the right counts. */
  note: string
  rows: PageRow[]
  /** The number a page is ranked on, and its share of the bar. */
  value: (row: PageRow) => string
  share: (row: PageRow) => number
  colour: string
  href: (page: string) => string
}

function Ranking({ title, note, rows, value, share, colour, href }: RankingProps) {
  return (
    <section aria-label={title} style={{ background: C.surface, border: `1px solid ${C.border}`, borderRadius: 12, padding: '0.9rem 1rem', minWidth: 0 }}>
      <h2 style={{ fontSize: 14, fontWeight: 600, color: C.text, margin: 0 }}>{title}</h2>
      <p style={{ fontSize: 11, color: C.muted, margin: '2px 0 10px' }}>{note}</p>
      {rows.length === 0 && <p style={{ fontSize: 13, color: C.muted, margin: 0 }}>Not enough traffic to say yet.</p>}
      <ol style={{ listStyle: 'none', margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 6 }}>
        {rows.map((r) => (
          <li key={r.page}>
            <Link to={href(r.page)} title={r.page} style={{ display: 'block', color: C.text, fontSize: 13, textDecoration: 'none', minHeight: 'unset' }}>
              <span style={{ display: 'flex', justifyContent: 'space-between', gap: 12 }}>
                <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{splitPage(r.page).path}</span>
                <span style={{ fontVariantNumeric: 'tabular-nums' }}>{value(r)}</span>
              </span>
              <span aria-hidden style={{ display: 'block', height: 4, borderRadius: 2, background: C.border, marginTop: 3, overflow: 'hidden' }}>
                <span style={{ display: 'block', height: '100%', width: `${share(r) * 100}%`, background: colour }} />
              </span>
            </Link>
          </li>
        ))}
      </ol>
    </section>
  )
}

/** The pages at a glance: traffic per day, and which pages to look at. */
export function PageOverview({ data, href }: { data: PageOverviewData; href: (page: string) => string }) {
  const most = Math.max(1, ...data.busiest.map((r) => r.views))
  return (
    <>
      <TrendChart series={data.series} />
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(min(280px, 100%), 1fr))', gap: 12, alignItems: 'start' }}>
        <Ranking
          title="Busiest pages" note="Views in the period" rows={data.busiest} href={href} colour={C.amber}
          value={(r) => r.views.toLocaleString()} share={(r) => r.views / most}
        />
        <Ranking
          title="Losing visitors" note="Landed here and left at once, from 10 entries" rows={data.bouncing} href={href} colour={C.error}
          value={(r) => percent(r.bounce_rate)} share={(r) => r.bounce_rate ?? 0}
        />
        <Ranking
          title="Least engaging" note="Views that engaged, from 10 views" rows={data.unengaging} href={href} colour={C.success}
          value={(r) => percent(r.engagement_rate)} share={(r) => r.engagement_rate ?? 0}
        />
      </div>
    </>
  )
}
