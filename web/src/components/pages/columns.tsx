import { ExternalLink } from 'lucide-react'
import { Link } from 'react-router-dom'
import { C } from '../../lib/theme'
import type { PageRow } from '../../lib/api.pages'
import type { Column } from '../ui/DataTable'
import { percent, splitPage } from './format'

// A rate is only worth pointing at once enough people are behind it.
const ENOUGH = 10

function PageName({ page, href }: { page: string; href: string }) {
  const { host, path } = splitPage(page)
  return (
    <div style={{ display: 'flex', alignItems: 'center', gap: 8, maxWidth: 360 }}>
      <div style={{ minWidth: 0 }}>
        <Link to={href} title={page} style={{ display: 'block', color: C.text, fontWeight: 600, overflow: 'hidden', textOverflow: 'ellipsis', minHeight: 'unset' }}>{path}</Link>
        <div style={{ fontSize: 11, color: C.muted, overflow: 'hidden', textOverflow: 'ellipsis' }}>{host}</div>
      </div>
      <a href={`https://${page}`} target="_blank" rel="noopener noreferrer" aria-label={`Open ${page}`} style={{ color: C.muted, display: 'inline-flex', minHeight: 'unset' }}>
        <ExternalLink size={13} />
      </a>
    </div>
  )
}

function Bar({ value, max }: { value: number; max: number }) {
  return (
    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'flex-end', gap: 8 }}>
      <div aria-hidden style={{ width: 80, height: 6, borderRadius: 3, background: C.border, overflow: 'hidden' }}>
        <div style={{ width: `${max ? (value / max) * 100 : 0}%`, height: '100%', background: C.amber }} />
      </div>
      <span style={{ minWidth: 40 }}>{value.toLocaleString()}</span>
    </div>
  )
}

function Rate({ rate, warn }: { rate: number | null; warn: boolean }) {
  return <span style={{ color: warn ? C.error : undefined, fontWeight: warn ? 600 : undefined }}>{percent(rate)}</span>
}

function count(key: 'visits' | 'returning_visits' | 'entries', label: string, hint: string): Column<PageRow> {
  return { key, label, hint, numeric: true, render: (r) => r[key].toLocaleString() }
}

// pageColumns builds the list's columns. maxViews scales the bars and href is
// the address of a page's own screen.
export function pageColumns(maxViews: number, href: (page: string) => string): Column<PageRow>[] {
  return [
    { key: 'page', label: 'Page', render: (r) => <PageName page={r.page} href={href(r.page)} /> },
    { key: 'views', label: 'Views', hint: 'Page views', numeric: true, render: (r) => <Bar value={r.views} max={maxViews} /> },
    count('visits', 'Visits', 'Sessions that saw the page, counted per day'),
    count('returning_visits', 'Returning', 'Visits by someone seen before'),
    count('entries', 'Entries', 'Sessions that started on this page'),
    {
      key: 'engagement_rate', label: 'Engaged', hint: 'Views that lasted 15 seconds or passed half the page', numeric: true,
      render: (r) => <Rate rate={r.engagement_rate} warn={r.views >= ENOUGH && (r.engagement_rate ?? 1) <= 0.2} />,
    },
    {
      key: 'bounce_rate', label: 'Bounce', hint: 'Visitors who landed here, saw nothing else and did not engage', numeric: true,
      render: (r) => <Rate rate={r.bounce_rate} warn={r.entries >= ENOUGH && (r.bounce_rate ?? 0) >= 0.7} />,
    },
    {
      key: 'exit_rate', label: 'Exit', hint: 'Views after which the visitor left the site', numeric: true,
      render: (r) => <Rate rate={r.exit_rate} warn={r.views >= ENOUGH && (r.exit_rate ?? 0) >= 0.7} />,
    },
  ]
}
