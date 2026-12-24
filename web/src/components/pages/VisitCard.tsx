import { Play } from 'lucide-react'
import { Link } from 'react-router-dom'
import type { Step, Visit } from '../../lib/api.pages'
import type { Recording } from '../../lib/api-types'
import { withQuery } from '../../lib/query'
import { C } from '../../lib/theme'
import { DeviceIcon, formatDate, formatDuration } from '../sessions/RecordingRows'

const time = (iso: string) => new Date(iso).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit', second: '2-digit' })

const play = {
  display: 'inline-flex', alignItems: 'center', gap: 6, background: 'none', border: `1px solid ${C.border}`,
  borderRadius: 6, color: C.text, padding: '0.3rem 0.6rem', fontSize: 12, cursor: 'pointer', minHeight: 'unset',
} as const

function propertyText(properties: unknown): string {
  if (!properties || typeof properties !== 'object') return ''
  return Object.entries(properties)
    .map(([key, value]) => `${key}: ${typeof value === 'object' ? JSON.stringify(value) : String(value)}`)
    .join(' · ')
}

function StepRow({ step, pageHref }: { step: Step; pageHref: (page: string) => string }) {
  const properties = propertyText(step.properties)
  const view = step.name === 'page_view'
  return (
    <li style={{ display: 'flex', gap: 12, padding: '0.3rem 0', alignItems: 'baseline' }}>
      <span style={{ color: C.muted, fontSize: 11, minWidth: 64, fontVariantNumeric: 'tabular-nums' }}>{time(step.at)}</span>
      <span style={{ minWidth: 0, overflowWrap: 'anywhere' }}>
        <span style={{ color: view ? C.text : C.amber, fontWeight: view ? 400 : 600 }}>{view ? 'Viewed' : step.name}</span>{' '}
        {step.page && <Link to={pageHref(step.page)} style={{ color: C.muted, minHeight: 'unset' }}>{step.page}</Link>}
        {properties && <span style={{ display: 'block', color: C.muted, fontSize: 11 }}>{properties}</span>}
      </span>
    </li>
  )
}

/** One visit: where it came from, what was done in it and what can be watched. */
export function VisitCard({ projectId, visit, onPlay }: {
  projectId: string
  visit: Visit
  onPlay: (recording: Recording) => void
}) {
  const pageHref = (page: string) => withQuery(`/pages/${projectId}/view`, { page })
  return (
    <section aria-label={`Visit of ${formatDate(visit.started)}`} style={{ background: C.surface, border: `1px solid ${C.border}`, borderRadius: 12, padding: '0.8rem 0.9rem', fontSize: 13, color: C.text }}>
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, justifyContent: 'space-between', alignItems: 'center' }}>
        <div>
          <h2 style={{ fontSize: 14, fontWeight: 600, margin: 0 }}>{formatDate(visit.started)}</h2>
          <p style={{ fontSize: 11, color: C.muted, margin: '2px 0 0' }}>
            From {visit.source || 'a direct or unknown source'}
            {visit.campaign && `, campaign ${visit.campaign}`}
          </p>
        </div>
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
          {visit.recordings.map((r) => (
            <button key={r.id} type="button" style={play} aria-label={`Watch the recording of ${formatDate(r.started_at)}`} onClick={() => onPlay(r)}>
              <Play size={12} color={C.amber} aria-hidden />
              <DeviceIcon type={r.device_type} />
              {formatDuration(r.duration_ms)}
            </button>
          ))}
        </div>
      </div>
      <ol style={{ listStyle: 'none', margin: '8px 0 0', padding: 0, borderTop: `1px solid ${C.border}` }}>
        {visit.steps.map((s, i) => <StepRow key={i} step={s} pageHref={pageHref} />)}
      </ol>
    </section>
  )
}
