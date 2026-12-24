import type { CSSProperties, ReactNode } from 'react'
import { ArrowDown, ArrowUp } from 'lucide-react'
import { C } from '../../lib/theme'

export type SortOrder = 'asc' | 'desc'

export interface Column<T> {
  key: string
  label: string
  /** Explains the column; shown when the header is hovered or focused. */
  hint?: string
  /** Numbers align right and sort from high to low first. */
  numeric?: boolean
  render: (row: T) => ReactNode
}

interface DataTableProps<T> {
  label: string
  columns: Column<T>[]
  rows: T[]
  rowKey: (row: T) => string
  sort: string
  order: SortOrder
  onSort: (key: string, order: SortOrder) => void
}

const cell: CSSProperties = { padding: '0.6rem 0.9rem', borderBottom: `1px solid ${C.border}`, whiteSpace: 'nowrap' }

// The first column stays in view while the rest scrolls sideways on a phone.
const TABLE_CSS = `
.data-table th:first-child, .data-table td:first-child { position: sticky; left: 0; background: ${C.surface}; z-index: 1; }
.data-table tbody tr:hover td { background: #21252f; }
`

function nextOrder<T>(column: Column<T>, sort: string, order: SortOrder): SortOrder {
  if (column.key === sort) return order === 'desc' ? 'asc' : 'desc'
  return column.numeric ? 'desc' : 'asc'
}

function HeaderCell<T>({ column, sort, order, onSort }: { column: Column<T> } & Pick<DataTableProps<T>, 'sort' | 'order' | 'onSort'>) {
  const active = column.key === sort
  const Arrow = order === 'asc' ? ArrowUp : ArrowDown
  return (
    <th
      scope="col"
      aria-sort={active ? (order === 'asc' ? 'ascending' : 'descending') : 'none'}
      style={{ ...cell, padding: 0, textAlign: column.numeric ? 'right' : 'left' }}
    >
      <button
        type="button"
        title={column.hint}
        onClick={() => onSort(column.key, nextOrder(column, sort, order))}
        style={{
          display: 'inline-flex', alignItems: 'center', gap: 4,
          flexDirection: column.numeric ? 'row-reverse' : 'row',
          background: 'none', border: 'none', cursor: 'pointer', minHeight: 'unset',
          padding: '0.7rem 0.9rem', fontSize: 12, fontWeight: 600,
          color: active ? C.amber : C.muted,
        }}
      >
        {column.label}
        <Arrow size={12} style={{ visibility: active ? 'visible' : 'hidden' }} aria-hidden />
      </button>
    </th>
  )
}

/** A table that sorts on every column. The caller owns the sorting. */
export function DataTable<T>({ label, columns, rows, rowKey, sort, order, onSort }: DataTableProps<T>) {
  return (
    <div style={{ overflowX: 'auto' }}>
      <style>{TABLE_CSS}</style>
      <table className="data-table" aria-label={label} style={{ width: '100%', borderCollapse: 'separate', borderSpacing: 0, fontSize: 13 }}>
        <thead>
          <tr>
            {columns.map((c) => <HeaderCell key={c.key} column={c} sort={sort} order={order} onSort={onSort} />)}
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={rowKey(row)}>
              {columns.map((c) => (
                <td key={c.key} style={{ ...cell, textAlign: c.numeric ? 'right' : 'left', color: C.text, fontVariantNumeric: 'tabular-nums' }}>
                  {c.render(row)}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
