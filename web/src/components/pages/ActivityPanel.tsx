import { useState } from 'react'
import { C } from '../../lib/theme'
import type { ActionCount, PageActivityData, PageDetailData } from '../../lib/api.pages'
import { DataTable, type Column, type SortOrder } from '../ui/DataTable'
import { Pager } from '../ui/Pager'
import { percent } from './format'
import { Tile } from './PageStats'
import { seconds } from './visitorText'

const SIZES = [10, 25, 50, 100]
const DEPTHS = ['A quarter', 'Half', 'Three quarters', 'The end']

const card = { background: C.surface, border: `1px solid ${C.border}`, borderRadius: 12, overflow: 'hidden', minWidth: 0 } as const
const heading = { fontSize: 14, fontWeight: 600, color: C.text, margin: 0, padding: '0.8rem 0.9rem 0.2rem' } as const

/** How far down the page the views got. */
function ScrollReach({ activity }: { activity: PageActivityData }) {
  return (
    <section aria-label="Scroll depth" style={card}>
      <h2 style={heading}>Scroll depth</h2>
      <ul style={{ listStyle: 'none', margin: 0, padding: '0.4rem 0.9rem 0.9rem', display: 'flex', flexDirection: 'column', gap: 8 }}>
        {DEPTHS.map((label, i) => {
          const share = activity.scroll_reach[i] / activity.scroll_samples
          return (
            <li key={label} style={{ display: 'flex', alignItems: 'center', gap: 10, fontSize: 13, color: C.text }}>
              <span style={{ width: 110, color: C.muted }}>{label}</span>
              <span aria-hidden style={{ flex: 1, height: 10, borderRadius: 5, background: C.border, overflow: 'hidden' }}>
                <span style={{ display: 'block', width: `${share * 100}%`, height: '100%', background: C.amber }} />
              </span>
              <span style={{ minWidth: 40, textAlign: 'right', fontVariantNumeric: 'tabular-nums' }}>{percent(share)}</span>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

/** A sortable, paged table of things done on the page. */
function ActionTable<T>({ title, rows, columns, rowKey, firstSort }: {
  title: string
  rows: T[]
  columns: (Column<T> & { value: (row: T) => string | number })[]
  rowKey: (row: T) => string
  firstSort: string
}) {
  const [sort, setSort] = useState<{ key: string; order: SortOrder }>({ key: firstSort, order: 'desc' })
  const [limit, setLimit] = useState(SIZES[0])
  const [offset, setOffset] = useState(0)
  const from = offset < rows.length ? offset : 0
  const value = columns.find((c) => c.key === sort.key)!.value
  const sign = sort.order === 'asc' ? 1 : -1
  const sorted = [...rows].sort((a, b) => (value(a) === value(b) ? 0 : value(a) < value(b) ? -sign : sign))

  return (
    <section aria-label={title} style={card}>
      <h2 style={heading}>{title}</h2>
      <DataTable
        label={title}
        columns={columns}
        rows={sorted.slice(from, from + limit)}
        rowKey={rowKey}
        sort={sort.key}
        order={sort.order}
        onSort={(key, order) => { setSort({ key, order }); setOffset(0) }}
      />
      {rows.length > SIZES[0] && (
        <Pager sizes={SIZES} total={rows.length} limit={limit} offset={from} onOffset={setOffset}
          onLimit={(n) => { setLimit(n); setOffset(0) }} />
      )}
    </section>
  )
}

const name = <T,>(key: string, label: string, of: (row: T) => string) => ({
  key, label, value: of,
  render: (row: T) => <span title={of(row)} style={{ display: 'block', maxWidth: 260, overflow: 'hidden', textOverflow: 'ellipsis' }}>{of(row)}</span>,
})

const count = <T,>(key: string, label: string, of: (row: T) => number) => ({
  key, label, value: of, numeric: true, render: (row: T) => of(row).toLocaleString(),
})

interface Form {
  form: string
  started: number
  sent: number
}

/** Starts and submissions of the same form in one row. */
function forms(started: ActionCount[], sent: ActionCount[]): Form[] {
  const rows = new Map<string, Form>()
  const row = (form: string) => {
    let found = rows.get(form)
    if (!found) {
      found = { form, started: 0, sent: 0 }
      rows.set(form, found)
    }
    return found
  }
  for (const a of started) row(a.value).started = a.views
  for (const a of sent) row(a.value).sent = a.views
  return [...rows.values()]
}

const CLICK_COLUMNS = [
  name<ActionCount>('value', 'Destination', (r) => r.value),
  count<ActionCount>('count', 'Clicks', (r) => r.count),
  count<ActionCount>('views', 'Views', (r) => r.views),
]

const FORM_COLUMNS = [
  name<Form>('form', 'Form', (r) => r.form),
  count<Form>('started', 'Started on', (r) => r.started),
  count<Form>('sent', 'Sent on', (r) => r.sent),
]

/** What visitors did on the page. Empty until a view has reported it. */
export function ActivityPanel({ activity, actions }: Pick<PageDetailData, 'activity' | 'actions'>) {
  const formRows = forms(actions.form_start, actions.form_submit)
  if (activity.samples === 0 && actions.click_out.length === 0 && formRows.length === 0) {
    return (
      <p style={{ fontSize: 13, color: C.muted, margin: 0 }}>
        No scroll, time on page or click data for these views yet. Sites report it from version 1.7.0 of the script.
      </p>
    )
  }
  return (
    <>
      {activity.samples > 0 && (
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(140px, 1fr))', gap: 12 }}>
          <Tile label="Time on screen" value={activity.visible_ms === null ? '–' : seconds(activity.visible_ms)} hint="Half of the views had the page visible for longer than this" />
          <Tile label="Clicks per view" value={activity.clicks_per_view === null ? '–' : activity.clicks_per_view.toFixed(1)} hint="Average clicks and taps on a view" />
        </div>
      )}
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(min(420px, 100%), 1fr))', gap: 12, alignItems: 'start' }}>
        {activity.scroll_samples > 0 && <ScrollReach activity={activity} />}
        {actions.click_out.length > 0 && (
          <ActionTable title="Clicked out to" rows={actions.click_out} columns={CLICK_COLUMNS} rowKey={(r) => r.value} firstSort="count" />
        )}
        {formRows.length > 0 && (
          <ActionTable title="Forms" rows={formRows} columns={FORM_COLUMNS} rowKey={(r) => r.form} firstSort="started" />
        )}
      </div>
    </>
  )
}
