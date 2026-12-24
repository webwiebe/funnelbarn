import { useCallback, type ReactNode } from 'react'
import { Link, useParams } from 'react-router-dom'
import Shell from '../components/shell/Shell'
import { PageOverview } from '../components/pages/PageOverview'
import { PageFilterBar } from '../components/pages/PageFilterBar'
import { PageStats } from '../components/pages/PageStats'
import { pageColumns } from '../components/pages/columns'
import { DataTable } from '../components/ui/DataTable'
import { Pager } from '../components/ui/Pager'
import { getPageOverview, listPages, type PageListing } from '../lib/api.pages'
import { useProjects } from '../lib/projects'
import { usePageFilters, type PageFilters } from '../lib/usePageFilters'
import { usePageData } from '../lib/usePageData'
import { withQuery } from '../lib/query'
import { C } from '../lib/theme'

function Notice({ children }: { children: ReactNode }) {
  return <div style={{ color: C.muted, textAlign: 'center', padding: '3rem 1rem', fontSize: 14 }}>{children}</div>
}

const actionStyle = {
  marginTop: 12, background: 'none', border: `1px solid ${C.border}`, borderRadius: 6,
  color: C.text, padding: '0.35rem 0.8rem', fontSize: 13, cursor: 'pointer', minHeight: 'unset',
} as const

function Empty({ filtered, onClear }: { filtered: boolean; onClear: () => void }) {
  if (!filtered) return <Notice>No page views in this period.</Notice>
  return (
    <Notice>
      No pages match these filters.
      <div><button type="button" style={actionStyle} onClick={onClear}>Clear filters</button></div>
    </Notice>
  )
}

// The page screen opens under the filters that also apply there.
function detailHref(projectId: string, page: string, filters: PageFilters): string {
  return withQuery(`/pages/${projectId}/view`, {
    page,
    range: filters.range === '30d' ? '' : filters.range,
    device: filters.device,
  })
}

function Table({ projectId, data, filters, onChange }: {
  projectId: string
  data: PageListing
  filters: PageFilters
  onChange: (change: Partial<PageFilters>) => void
}) {
  const maxViews = Math.max(0, ...data.pages.map((r) => r.views))
  return (
    <>
      <DataTable
        label="Pages"
        columns={pageColumns(maxViews, (page) => detailHref(projectId, page, filters))}
        rows={data.pages}
        rowKey={(r) => r.page}
        sort={filters.sort}
        order={filters.order}
        onSort={(sort, order) => onChange({ sort, order })}
      />
      <Pager
        total={data.total}
        limit={filters.limit}
        offset={filters.offset}
        onOffset={(offset) => onChange({ offset })}
        onLimit={(limit) => onChange({ limit })}
      />
    </>
  )
}

export default function Pages() {
  const { projectId } = useParams<{ projectId: string }>()
  const { selectedEnvironment } = useProjects()
  const { filters, setFilters } = usePageFilters()
  const { data, loading, error, retry } = usePageData(projectId, { ...filters, environment: selectedEnvironment }, listPages)
  // The overview follows the filters, and not the table's sort and position.
  const { range, device, q } = filters
  const overview = usePageData(projectId, { range, device, q, environment: selectedEnvironment }, getPageOverview)
  const search = useCallback((q: string) => setFilters({ q }), [setFilters])
  const filtered = Boolean(filters.q || filters.device)

  return (
    <Shell projectId={projectId}>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 12, justifyContent: 'space-between', alignItems: 'flex-end' }}>
          <div>
            <h1 style={{ fontSize: 22, fontWeight: 700, color: C.text, margin: 0 }}>Pages</h1>
            <p style={{ fontSize: 13, color: C.muted, margin: '4px 0 0' }}>
              What each page brings in, and where visitors stop. Counted per whole day (UTC).
            </p>
          </div>
          <Link to={`/pages/${projectId}/visitors`} style={{ ...actionStyle, marginTop: 0 }}>Visitors</Link>
        </div>

        <PageFilterBar filters={filters} onChange={setFilters} onSearch={search} />

        {error && (
          <Notice>
            Could not load the pages: {error}
            <div><button type="button" style={actionStyle} onClick={retry}>Try again</button></div>
          </Notice>
        )}
        {!data && !error && <Notice>Loading pages…</Notice>}

        {data && (
          <div aria-busy={loading} style={{ display: 'flex', flexDirection: 'column', gap: 16, opacity: loading ? 0.6 : 1, transition: 'opacity 0.15s' }}>
            <PageStats pages={data.total} totals={data.totals} />
            {data.total > 0 && overview.data && (
              <PageOverview data={overview.data} href={(page) => detailHref(projectId ?? '', page, filters)} />
            )}
            <div style={{ background: C.surface, border: `1px solid ${C.border}`, borderRadius: 12, overflow: 'hidden' }}>
              {data.total === 0
                ? <Empty filtered={filtered} onClear={() => setFilters({ q: '', device: '' })} />
                : <Table projectId={projectId ?? ''} data={data} filters={filters} onChange={setFilters} />}
            </div>
          </div>
        )}
      </div>
    </Shell>
  )
}
