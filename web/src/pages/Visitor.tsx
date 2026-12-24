import { useState, type ReactNode } from 'react'
import { ArrowLeft } from 'lucide-react'
import { Link, useParams, useSearchParams } from 'react-router-dom'
import Shell from '../components/shell/Shell'
import { Tile } from '../components/pages/PageStats'
import { VisitCard } from '../components/pages/VisitCard'
import { dimensionText, visitorName } from '../components/pages/visitorText'
import { formatDate } from '../components/sessions/RecordingRows'
import { SessionReplay } from '../components/sessions/SessionReplay'
import { Pager } from '../components/ui/Pager'
import { getVisitor, type VisitorData } from '../lib/api.pages'
import type { Recording } from '../lib/api-types'
import { trackEvent } from '../lib/analytics'
import { useProjects } from '../lib/projects'
import { usePageData } from '../lib/usePageData'
import { C } from '../lib/theme'

const SIZES = [10, 25, 50, 100]

function Notice({ children }: { children: ReactNode }) {
  return <div style={{ color: C.muted, textAlign: 'center', padding: '3rem 1rem', fontSize: 14 }}>{children}</div>
}

function About({ visitor }: { visitor: VisitorData }) {
  const about = [
    dimensionText('country', visitor.country),
    dimensionText('device', visitor.device),
    `${visitor.browser || 'Unknown browser'} on ${visitor.os || 'an unknown system'}`,
    visitor.connection && `${dimensionText('connection', visitor.connection)} network`,
    visitor.identified && 'signed in on the site',
  ].filter(Boolean)
  return (
    <>
      <div>
        <h1 style={{ fontSize: 22, fontWeight: 700, color: C.text, margin: 0, overflowWrap: 'anywhere' }}>{visitorName(visitor)}</h1>
        <p style={{ fontSize: 13, color: C.muted, margin: '4px 0 0' }}>{about.join(' · ')}</p>
      </div>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(150px, 1fr))', gap: 12 }}>
        <Tile label="Visits" value={visitor.visits.toLocaleString()} hint="Every visit on record" />
        <Tile label="Views" value={visitor.views.toLocaleString()} hint="Page views across those visits" />
        <Tile label="Different pages" value={visitor.pages.toLocaleString()} hint="Pages seen at least once" />
        <Tile label="First seen" value={formatDate(visitor.first_seen)} hint="The oldest visit on record" />
        <Tile label="Last seen" value={formatDate(visitor.last_seen)} hint="The latest view" />
      </div>
    </>
  )
}

export default function Visitor() {
  const { projectId = '' } = useParams<{ projectId: string }>()
  const session = useSearchParams()[0].get('session') ?? ''
  const { selectedEnvironment } = useProjects()
  const [screen, setScreen] = useState({ limit: SIZES[0], offset: 0 })
  const [playing, setPlaying] = useState<Recording | null>(null)
  const { data, error, retry } = usePageData(projectId, { session, environment: selectedEnvironment, ...screen }, getVisitor)

  const play = (recording: Recording) => {
    trackEvent('recording_viewed', { recording_id: recording.id, session_id: recording.session_id })
    setPlaying(recording)
  }

  return (
    <Shell projectId={projectId}>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
        <Link to={`/pages/${projectId}/visitors`} style={{ display: 'inline-flex', alignItems: 'center', gap: 4, color: C.muted, fontSize: 13, minHeight: 'unset' }}>
          <ArrowLeft size={14} aria-hidden /> All visitors
        </Link>
        {error && (
          <Notice>
            Could not load this visitor: {error}
            <div><button type="button" onClick={retry}>Try again</button></div>
          </Notice>
        )}
        {!data && !error && <Notice>Loading visitor…</Notice>}
        {data && (
          <>
            <About visitor={data} />
            {data.truncated && <p style={{ fontSize: 12, color: C.muted, margin: 0 }}>These visits have more events than are listed. Show fewer visits at a time.</p>}
            {data.sessions.map((v) => <VisitCard key={v.session_id} projectId={projectId} visit={v} onPlay={play} />)}
            {data.visits > SIZES[0] && (
              <Pager
                sizes={SIZES}
                total={data.visits}
                limit={screen.limit}
                offset={screen.offset}
                onOffset={(offset) => setScreen((s) => ({ ...s, offset }))}
                onLimit={(limit) => setScreen({ limit, offset: 0 })}
              />
            )}
          </>
        )}
      </div>
      {playing && <SessionReplay projectId={projectId} recording={playing} onClose={() => setPlaying(null)} />}
    </Shell>
  )
}
