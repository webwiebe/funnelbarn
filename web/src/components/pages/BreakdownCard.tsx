import { useState, type ReactNode } from 'react'
import { ArrowUpRight } from 'lucide-react'
import { Link } from 'react-router-dom'
import { C } from '../../lib/theme'
import type { ValueCounts } from '../../lib/api.pages'
import { DataTable, type Column, type SortOrder } from '../ui/DataTable'
import { Pager } from '../ui/Pager'
import { valueLabel, type Dimension } from './dimensions'
import { percent, splitPage } from './format'

// Cards sit side by side, so they start short.
const SIZES = [10, 25, 50, 100]

type SortKey = 'value' | 'views' | 'visits' | 'engagement_rate' | 'exit_rate'

// Rows without a rate sort last in both directions.
function sortRows(rows: ValueCounts[], key: SortKey, order: SortOrder): ValueCounts[] {
  const sign = order === 'asc' ? 1 : -1
  return [...rows].sort((a, b) => {
    const x = a[key]
    const y = b[key]
    if (x === y) return 0
    if (x === null) return 1
    if (y === null) return -1
    return x < y ? -sign : sign
  })
}

interface CardProps {
  dimension: Dimension
  rows: ValueCounts[]
  onFilter: (value: string) => void
  /** The address of a page's own screen. */
  pageHref: (page: string) => string
}

function Value({ dimension, row, share, onFilter, pageHref }: Omit<CardProps, 'rows'> & { row: ValueCounts; share: number }) {
  const label = dimension.isPage && row.value ? splitPage(row.value).path : valueLabel(dimension, row.value)
  return (
    <div style={{ display: 'flex', alignItems: 'center', gap: 6, maxWidth: 260 }}>
      <button
        type="button"
        title={`Show only: ${row.value || dimension.empty}`}
        onClick={() => onFilter(row.value)}
        style={{
          flex: 1, minWidth: 0, textAlign: 'left', border: 'none', cursor: 'pointer', minHeight: 'unset',
          padding: '3px 6px', borderRadius: 4, fontSize: 13, color: row.value ? C.text : C.muted,
          overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
          // The fill behind the name is this value's share of the largest.
          background: `linear-gradient(90deg, rgba(245,158,11,0.16) ${share}%, transparent ${share}%)`,
        }}
      >
        {label}
      </button>
      {dimension.isPage && row.value && (
        <Link to={pageHref(row.value)} aria-label={`View ${row.value}`} style={{ color: C.muted, display: 'inline-flex', minHeight: 'unset' }}>
          <ArrowUpRight size={14} />
        </Link>
      )}
    </div>
  )
}

function columns(props: Omit<CardProps, 'rows'>, maxViews: number): Column<ValueCounts>[] {
  const number = (key: 'views' | 'visits', label: string): Column<ValueCounts> =>
    ({ key, label, numeric: true, render: (r) => r[key].toLocaleString() })
  const rate = (key: 'engagement_rate' | 'exit_rate', label: string): Column<ValueCounts> =>
    ({ key, label, numeric: true, render: (r): ReactNode => percent(r[key]) })
  return [
    {
      key: 'value', label: 'Value',
      render: (r) => <Value {...props} row={r} share={maxViews ? (r.views / maxViews) * 100 : 0} />,
    },
    number('views', 'Views'),
    number('visits', 'Visits'),
    rate('engagement_rate', 'Engaged'),
    rate('exit_rate', 'Exit'),
  ]
}

/** One breakdown of a page: sortable, paged, and every row is a filter. */
export function BreakdownCard({ rows, ...props }: CardProps) {
  const [sort, setSort] = useState<{ key: SortKey; order: SortOrder }>({ key: 'views', order: 'desc' })
  const [limit, setLimit] = useState(SIZES[0])
  const [offset, setOffset] = useState(0)
  // A filter can shrink the list to less than where we were.
  const from = offset < rows.length ? offset : 0
  const shown = sortRows(rows, sort.key, sort.order).slice(from, from + limit)
  const maxViews = Math.max(0, ...rows.map((r) => r.views))
  const title = props.dimension.title

  return (
    <section aria-label={title} style={{ background: C.surface, border: `1px solid ${C.border}`, borderRadius: 12, overflow: 'hidden', minWidth: 0 }}>
      <h2 style={{ fontSize: 14, fontWeight: 600, color: C.text, margin: 0, padding: '0.8rem 0.9rem 0.2rem' }}>{title}</h2>
      <DataTable
        label={title}
        columns={columns(props, maxViews)}
        rows={shown}
        rowKey={(r) => r.value}
        sort={sort.key}
        order={sort.order}
        onSort={(key, order) => { setSort({ key: key as SortKey, order }); setOffset(0) }}
      />
      {rows.length > SIZES[0] && (
        <Pager
          sizes={SIZES}
          total={rows.length}
          limit={limit}
          offset={from}
          onOffset={setOffset}
          onLimit={(n) => { setLimit(n); setOffset(0) }}
        />
      )}
    </section>
  )
}
