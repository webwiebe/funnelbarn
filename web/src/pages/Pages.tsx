import { useCallback, type ReactNode } from 'react'
import { useParams } from 'react-router-dom'
import Shell from '../components/shell/Shell'
import { PageFilterBar } from '../components/pages/PageFilterBar'
import { PageStats } from '../components/pages/PageStats'
import { pageColumns } from '../components/pages/columns'
import { DataTable } from '../components/ui/DataTable'
import { Pager } from '../components/ui/Pager'
import type { PageListing } from '../lib/api.pages'
import { useProjects } from '../lib/projects'
import { usePageFilters, type PageFilters } from '../lib/usePageFilters'
import { usePageList } from '../lib/usePageList'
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

function Table({ data, filters, onChange }: {
  data: PageListing
  filters: PageFilters
  onChange: (change: Partial<PageFilters>) => void
}) {
  const maxViews = Math.max(0, ...data.pages.map((r) => r.views))
  return (
    <>
      <DataTable
        label="Pages"
        columns={pageColumns(maxViews)}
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
  const { data, loading, error, retry } = usePageList(projectId, { ...filters, environment: selectedEnvironment })
  const search = useCallback((q: string) => setFilters({ q }), [setFilters])
  const filtered = Boolean(filters.q || filters.device)

  return (
    <Shell projectId={projectId}>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
        <div>
          <h1 style={{ fontSize: 22, fontWeight: 700, color: C.text, margin: 0 }}>Pages</h1>
          <p style={{ fontSize: 13, color: C.muted, margin: '4px 0 0' }}>
            What each page brings in, and where visitors stop. Counted per whole day (UTC).
          </p>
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
            <div style={{ background: C.surface, border: `1px solid ${C.border}`, borderRadius: 12, overflow: 'hidden' }}>
              {data.total === 0
                ? <Empty filtered={filtered} onClear={() => setFilters({ q: '', device: '' })} />
                : <Table data={data} filters={filters} onChange={setFilters} />}
            </div>
          </div>
        )}
      </div>
    </Shell>
  )
}
