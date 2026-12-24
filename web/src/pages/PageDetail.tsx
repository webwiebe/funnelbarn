import { Fragment, type ReactNode } from 'react'
import { ArrowLeft, ExternalLink, X } from 'lucide-react'
import { Link, useParams } from 'react-router-dom'
import Shell from '../components/shell/Shell'
import { ActivityPanel } from '../components/pages/ActivityPanel'
import { BreakdownCard } from '../components/pages/BreakdownCard'
import { DetailStats } from '../components/pages/DetailStats'
import { PageRecordings } from '../components/pages/PageRecordings'
import { Choices, RANGES } from '../components/pages/PageFilterBar'
import { TrendChart } from '../components/pages/TrendChart'
import { VisitorsTable } from '../components/pages/VisitorsTable'
import { DIMENSIONS, valueLabel } from '../components/pages/dimensions'
import { splitPage } from '../components/pages/format'
import { getPageDetail, NO_VALUE, type PageDetailData } from '../lib/api.pages'
import { useProjects } from '../lib/projects'
import { withQuery } from '../lib/query'
import { useDetailFilters } from '../lib/useDetailFilters'
import { usePageData } from '../lib/usePageData'
import { C } from '../lib/theme'

const chip = {
  display: 'inline-flex', alignItems: 'center', gap: 6, padding: '0.3rem 0.6rem', borderRadius: 999,
  border: `1px solid ${C.amber}`, background: 'rgba(245,158,11,0.1)', color: C.amber,
  fontSize: 12, cursor: 'pointer', minHeight: 'unset',
} as const

const plain = {
  background: 'none', border: `1px solid ${C.border}`, borderRadius: 6, color: C.text,
  padding: '0.3rem 0.7rem', fontSize: 12, cursor: 'pointer', minHeight: 'unset',
} as const

function Notice({ children }: { children: ReactNode }) {
  return <div style={{ color: C.muted, textAlign: 'center', padding: '3rem 1rem', fontSize: 14 }}>{children}</div>
}

function Title({ page, back }: { page: string; back: string }) {
  const { host, path } = splitPage(page)
  return (
    <div>
      <Link to={back} style={{ display: 'inline-flex', alignItems: 'center', gap: 4, color: C.muted, fontSize: 13, minHeight: 'unset' }}>
        <ArrowLeft size={14} aria-hidden /> All pages
      </Link>
      <h1 style={{ fontSize: 22, fontWeight: 700, color: C.text, margin: '6px 0 0', overflowWrap: 'anywhere' }}>{path}</h1>
      <a href={`https://${page}`} target="_blank" rel="noopener noreferrer" style={{ display: 'inline-flex', alignItems: 'center', gap: 4, color: C.muted, fontSize: 13, minHeight: 'unset' }}>
        {host} <ExternalLink size={12} aria-hidden />
      </a>
    </div>
  )
}

/** The filters in force, each removable. */
function Chips({ filters, onRemove, onClear }: {
  filters: Record<string, string>
  onRemove: (key: string) => void
  onClear: () => void
}) {
  const active = DIMENSIONS.filter((d) => filters[d.key])
  if (active.length === 0) return null
  return (
    <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
      {active.map((d) => {
        const value = filters[d.key] === NO_VALUE ? '' : filters[d.key]
        return (
          <button key={d.key} type="button" style={chip} aria-label={`Remove filter ${d.title}`} onClick={() => onRemove(d.key)}>
            {d.title}: {valueLabel(d, value)} <X size={12} aria-hidden />
          </button>
        )
      })}
      <button type="button" style={plain} onClick={onClear}>Clear all</button>
    </div>
  )
}

function Body({ data, onFilter, pageHref }: {
  data: PageDetailData
  onFilter: (key: string, value: string) => void
  pageHref: (page: string) => string
}) {
  if (data.totals.views === 0) return <Notice>No views of this page match the period and filters.</Notice>
  return (
    <>
      <DetailStats totals={data.totals} timing={data.timing} />
      <TrendChart series={data.series} />
      <ActivityPanel activity={data.activity} actions={data.actions} />
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(min(420px, 100%), 1fr))', gap: 12, alignItems: 'start' }}>
        {DIMENSIONS.map((d) => (
          <BreakdownCard
            key={d.key}
            dimension={d}
            rows={data.breakdowns[d.key] ?? []}
            onFilter={(value) => onFilter(d.key, value || NO_VALUE)}
            pageHref={pageHref}
          />
        ))}
      </div>
    </>
  )
}

export default function PageDetail() {
  const { projectId } = useParams<{ projectId: string }>()
  const { selectedEnvironment } = useProjects()
  const { page, range, filters, setFilter, setRange, clearFilters } = useDetailFilters()
  const params = { page, range, environment: selectedEnvironment, filters }
  const { data, loading, error, retry } = usePageData(projectId, params, getPageDetail)

  const periodQuery = range === '30d' ? '' : range
  const pageHref = (target: string) => withQuery(`/pages/${projectId}/view`, { page: target, range: periodQuery })
  // While the next page loads, the previous one must not sit under its title.
  const current = data?.page === page ? data : null

  return (
    <Shell projectId={projectId}>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
        <Title page={page} back={withQuery(`/pages/${projectId}`, { range: periodQuery })} />
        <Choices label="Period" value={range} options={RANGES} onPick={setRange} />
        <Chips filters={filters} onRemove={(key) => setFilter(key, '')} onClear={clearFilters} />

        {error && (
          <Notice>
            Could not load this page: {error}
            <div><button type="button" style={{ ...plain, marginTop: 12 }} onClick={retry}>Try again</button></div>
          </Notice>
        )}
        {!current && !error && <Notice>Loading page…</Notice>}

        {current && (
          <div aria-busy={loading} style={{ display: 'flex', flexDirection: 'column', gap: 16, opacity: loading ? 0.6 : 1, transition: 'opacity 0.15s' }}>
            <Body data={current} onFilter={setFilter} pageHref={pageHref} />
            {current.totals.views > 0 && (
              <Fragment key={JSON.stringify(params)}>
                <VisitorsTable projectId={projectId ?? ''} params={params} />
                <PageRecordings projectId={projectId ?? ''} params={params} />
              </Fragment>
            )}
          </div>
        )}
      </div>
    </Shell>
  )
}
