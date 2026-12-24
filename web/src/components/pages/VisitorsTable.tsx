import { useState } from 'react'
import { Link } from 'react-router-dom'
import { getPageVisitors, type PageDetailParams, type VisitorRow } from '../../lib/api.pages'
import { usePageData } from '../../lib/usePageData'
import { withQuery } from '../../lib/query'
import { C } from '../../lib/theme'
import { formatDate } from '../sessions/RecordingRows'
import { DataTable, type Column, type SortOrder } from '../ui/DataTable'
import { Pager } from '../ui/Pager'
import { Choices } from './PageFilterBar'
import { dimensionText, visitorName } from './visitorText'

const WHO = [['', 'Everyone'], ['1', 'Repeat visitors']] as const

const badge = {
  marginLeft: 6, padding: '1px 6px', borderRadius: 999, fontSize: 10, border: `1px solid ${C.amber}`, color: C.amber,
} as const

function columns(href: (row: VisitorRow) => string): Column<VisitorRow>[] {
  const count = (key: 'visits' | 'views' | 'pages' | 'engaged', label: string, hint: string): Column<VisitorRow> =>
    ({ key, label, hint, numeric: true, render: (r) => r[key].toLocaleString() })
  return [
    {
      key: 'ip', label: 'Visitor', hint: 'Open everything this visitor did',
      render: (r) => (
        <>
          <Link to={href(r)} style={{ color: C.amber, minHeight: 'unset' }}>{visitorName(r)}</Link>
          {r.identified && <span style={badge}>signed in</span>}
        </>
      ),
    },
    count('visits', 'Visits', 'Sessions in the period'),
    count('views', 'Views', 'Page views in the period'),
    count('pages', 'Pages', 'Different pages seen'),
    count('engaged', 'Engaged', 'Views that lasted 15 seconds or passed half the page'),
    { key: 'country', label: 'Country', render: (r) => dimensionText('country', r.country) },
    { key: 'device', label: 'Device', render: (r) => dimensionText('device', r.device) },
    { key: 'browser', label: 'Browser', render: (r) => r.browser || 'Unknown' },
    { key: 'os', label: 'System', render: (r) => r.os || 'Unknown' },
    { key: 'first_seen', label: 'First seen', numeric: true, render: (r) => formatDate(r.first_seen) },
    { key: 'last_seen', label: 'Last seen', numeric: true, render: (r) => formatDate(r.last_seen) },
  ]
}

/**
 * Who saw the pages under the filters of the screen. Give it a key of those
 * filters so that a change starts at the first screen.
 */
export function VisitorsTable({ projectId, params }: { projectId: string; params: PageDetailParams }) {
  const [view, setView] = useState({ repeat: '', sort: 'last_seen', order: 'desc' as SortOrder, limit: 25, offset: 0 })
  const change = (next: Partial<typeof view>) => setView((v) => ({ ...v, offset: 0, ...next }))
  const { data, error, retry } = usePageData(projectId, { ...params, ...view }, getPageVisitors)
  const href = (row: VisitorRow) => withQuery(`/pages/${projectId}/visitor`, { session: row.session_id })

  return (
    <section aria-label="Visitors" style={{ background: C.surface, border: `1px solid ${C.border}`, borderRadius: 12, overflow: 'hidden' }}>
      <div style={{ padding: '0.8rem 0.9rem', display: 'flex', flexWrap: 'wrap', gap: 12, justifyContent: 'space-between', alignItems: 'center' }}>
        <div>
          <h2 style={{ fontSize: 14, fontWeight: 600, color: C.text, margin: 0 }}>Visitors</h2>
          <p style={{ fontSize: 11, color: C.muted, margin: '2px 0 0' }}>
            {data ? `${data.repeat.toLocaleString()} came more than once.` : 'One signed-in user, or one address on one device.'}
          </p>
        </div>
        <Choices label="Which visitors" value={view.repeat} options={WHO} onPick={(repeat) => change({ repeat })} />
      </div>
      {error && (
        <p style={{ fontSize: 13, color: C.muted, margin: 0, padding: '0 0.9rem 0.8rem' }}>
          Could not load the visitors: {error} <button type="button" onClick={retry}>Retry</button>
        </p>
      )}
      {data?.total === 0 && <p style={{ fontSize: 13, color: C.muted, margin: 0, padding: '0 0.9rem 0.8rem' }}>No visitors match.</p>}
      {data && data.total > 0 && (
        <>
          <DataTable
            label="Visitors"
            columns={columns(href)}
            rows={data.visitors}
            rowKey={(r) => r.session_id}
            sort={view.sort}
            order={view.order}
            onSort={(sort, order) => change({ sort, order })}
          />
          <Pager
            total={data.total}
            limit={view.limit}
            offset={view.offset}
            onOffset={(offset) => change({ offset })}
            onLimit={(limit) => change({ limit })}
          />
        </>
      )}
    </section>
  )
}
