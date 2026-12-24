import { useState } from 'react'
import { Play } from 'lucide-react'
import { getPageRecordings, type PageDetailParams } from '../../lib/api.pages'
import type { Recording } from '../../lib/api-types'
import { usePageData } from '../../lib/usePageData'
import { trackEvent } from '../../lib/analytics'
import { C } from '../../lib/theme'
import { DeviceIcon, formatDate, formatDuration } from '../sessions/RecordingRows'
import { SessionReplay } from '../sessions/SessionReplay'
import { Pager } from '../ui/Pager'

const SIZES = [10, 25, 50, 100]

function Row({ recording, onPlay }: { recording: Recording; onPlay: () => void }) {
  return (
    <li style={{ borderTop: `1px solid ${C.border}` }}>
      <button
        type="button"
        onClick={onPlay}
        style={{
          display: 'flex', alignItems: 'center', gap: 12, width: '100%', textAlign: 'left',
          background: 'none', border: 'none', color: C.text, cursor: 'pointer', padding: '0.6rem 0.9rem', fontSize: 13,
        }}
      >
        <Play size={14} color={C.amber} aria-hidden />
        <span style={{ flex: 1 }}>{formatDate(recording.started_at)}</span>
        <span style={{ color: C.muted, display: 'inline-flex' }} title={recording.device_type}><DeviceIcon type={recording.device_type} /></span>
        <span style={{ color: C.muted, minWidth: 64, textAlign: 'right', fontVariantNumeric: 'tabular-nums' }}>{formatDuration(recording.duration_ms)}</span>
      </button>
    </li>
  )
}

/**
 * The recordings of sessions that saw the page, newest first, under the
 * filters of the screen. Give it a key of those filters so that a change starts
 * at the first screen.
 */
export function PageRecordings({ projectId, params }: { projectId: string; params: PageDetailParams }) {
  const [limit, setLimit] = useState(SIZES[0])
  const [offset, setOffset] = useState(0)
  const [playing, setPlaying] = useState<Recording | null>(null)
  const { data, error, retry } = usePageData(projectId, { ...params, limit, offset }, getPageRecordings)

  const play = (recording: Recording) => {
    trackEvent('recording_viewed', { recording_id: recording.id, session_id: recording.session_id })
    setPlaying(recording)
  }

  return (
    <section aria-label="Recordings" style={{ background: C.surface, border: `1px solid ${C.border}`, borderRadius: 12, overflow: 'hidden' }}>
      <div style={{ padding: '0.8rem 0.9rem' }}>
        <h2 style={{ fontSize: 14, fontWeight: 600, color: C.text, margin: 0 }}>Recordings</h2>
        <p style={{ fontSize: 11, color: C.muted, margin: '2px 0 0' }}>Sessions that saw this page under these filters, newest first.</p>
      </div>
      {error && (
        <p style={{ fontSize: 13, color: C.muted, margin: 0, padding: '0 0.9rem 0.8rem' }}>
          Could not load the recordings: {error} <button type="button" onClick={retry}>Retry</button>
        </p>
      )}
      {data?.total === 0 && <p style={{ fontSize: 13, color: C.muted, margin: 0, padding: '0 0.9rem 0.8rem' }}>No recordings match.</p>}
      {data && data.total > 0 && (
        <>
          <ul style={{ listStyle: 'none', margin: 0, padding: 0 }}>
            {data.recordings.map((r) => <Row key={r.id} recording={r} onPlay={() => play(r)} />)}
          </ul>
          {data.total > SIZES[0] && (
            <Pager
              sizes={SIZES}
              total={data.total}
              limit={limit}
              offset={offset}
              onOffset={setOffset}
              onLimit={(n) => { setLimit(n); setOffset(0) }}
            />
          )}
        </>
      )}
      {playing && <SessionReplay projectId={projectId} recording={playing} onClose={() => setPlaying(null)} />}
    </section>
  )
}
