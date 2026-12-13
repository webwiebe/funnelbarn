import { useEffect, useRef, useState } from 'react'
import { useParams, useSearchParams } from 'react-router-dom'
import { Flag, Plus } from 'lucide-react'
import Shell from '../components/shell/Shell'
import { api } from '../lib/api'
import type { FeatureFlag } from '../lib/api'
import { useProjects } from '../lib/projects'
import { reportError } from '../lib/bugbarn'
import { C, FlagsTitle } from '../components/flags/shared'
import { FlagFormModal } from '../components/flags/FlagFormModal'
import { FlagList } from '../components/flags/FlagList'
import { FlagDetail } from '../components/flags/FlagDetail'

// Wide screens: both columns stick below the page header and fill the
// viewport, the rows scroll inside the list column and the detail pane stays
// in view whichever flag is picked. Phones: one column, the detail replaces
// the list and Back returns to the same scroll position.
const LAYOUT_CSS = `
  .flags-layout { display: grid; grid-template-columns: minmax(260px, 340px) minmax(0, 1fr); gap: 1.5rem; align-items: start; }
  @media (min-width: 768px) {
    .flags-list, .flags-detail { position: sticky; top: 1rem; max-height: calc(100vh - 2rem); box-sizing: border-box; }
    .flags-list { display: flex; flex-direction: column; min-width: 0; }
    .flags-rows { flex: 1 1 auto; min-height: 0; overflow-y: auto; overscroll-behavior: contain; padding-right: 4px; }
    .flags-detail { overflow-y: auto; }
    .back-btn { display: none !important; }
  }
  @media (max-width: 767px) {
    .flags-layout { grid-template-columns: minmax(0, 1fr); }
    .flags-list.detail-open { display: none; }
    .flags-detail.no-selection { display: none; }
    .back-btn { display: block !important; }
  }
`

const isNarrow = () => typeof window !== 'undefined' && !!window.matchMedia?.('(max-width: 767px)').matches

// useProjectFlags loads a project's flags. flags is null until the first
// response; a failed load sets error instead of reading as an empty project.
function useProjectFlags(projectId: string | undefined) {
  const [flags, setFlags] = useState<FeatureFlag[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    if (!projectId) return
    let cancelled = false
    setFlags(null)
    setError(null)
    api.listFlags(projectId)
      .then((d) => { if (!cancelled) setFlags(d.flags || []) })
      .catch((e) => {
        reportError(e instanceof Error ? e : new Error(String(e)), { source: 'Flags' })
        if (!cancelled) setError(e instanceof Error ? e.message : String(e))
      })
    return () => { cancelled = true }
  }, [projectId, attempt])

  return { flags, setFlags, error, retry: () => setAttempt((n) => n + 1) }
}

export default function Flags() {
  const { projectId } = useParams<{ projectId?: string }>()
  const { projects } = useProjects()
  const [searchParams, setSearchParams] = useSearchParams()
  const { flags, setFlags, error, retry } = useProjectFlags(projectId)
  const [showCreate, setShowCreate] = useState(false)
  const listScroll = useRef(0)

  const selectedKey = searchParams.get('flag')
  const selected = flags?.find((f) => f.flag_key === selectedKey) ?? null

  const select = (f: FeatureFlag) => {
    listScroll.current = window.scrollY
    setSearchParams({ flag: f.flag_key }, { replace: true })
    if (isNarrow()) window.scrollTo(0, 0)
  }
  const clearSelection = () => {
    setSearchParams({}, { replace: true })
    if (isNarrow()) requestAnimationFrame(() => window.scrollTo(0, listScroll.current))
  }

  if (!projectId) {
    return (
      <Shell>
        <div style={{ color: C.muted, padding: '2rem', textAlign: 'center' }}>Select a project to manage flags.</div>
      </Shell>
    )
  }

  const projectName = projects.find((p) => p.id === projectId)?.name

  return (
    <Shell projectId={projectId} projectName={projectName}>
      <style>{LAYOUT_CSS}</style>

      {showCreate && (
        <FlagFormModal projectId={projectId} onClose={() => setShowCreate(false)}
          onSaved={(f) => { setFlags((prev) => [f, ...(prev ?? [])]); setShowCreate(false); select(f) }} />
      )}

      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, marginBottom: '1.25rem' }}>
        <FlagsTitle projectId={projectId} active="flags" />
        <button onClick={() => setShowCreate(true)} style={{
          display: 'flex', alignItems: 'center', gap: 6, flexShrink: 0,
          background: C.amber, border: 'none', borderRadius: 8,
          color: '#0f1117', padding: '0.6rem 1.1rem', cursor: 'pointer', fontSize: 14, fontWeight: 700,
        }}>
          <Plus size={16} /> Create flag
        </button>
      </div>

      <div className="flags-layout">
        <div className={`flags-list${selected ? ' detail-open' : ''}`}>
          <FlagList flags={flags} error={error} onRetry={retry} selectedId={selected?.id ?? null}
            onSelect={select} onCreate={() => setShowCreate(true)} />
        </div>

        <div className={`flags-detail${!selected ? ' no-selection' : ''}`} style={{
          background: C.surface, border: `1px solid ${C.border}`, borderRadius: 12,
          padding: '1.5rem', minHeight: 300,
        }}>
          <button className="back-btn" onClick={clearSelection} style={{
            display: 'none', background: 'none', border: 'none', color: C.amber,
            cursor: 'pointer', fontSize: 14, fontWeight: 600, padding: '0 0 1rem 0',
          }}>
            ← Back
          </button>
          {!selected ? (
            <div style={{ display: 'flex', flexDirection: 'column', alignItems: 'center', justifyContent: 'center', height: 300, color: C.muted, gap: 8 }}>
              <Flag size={40} opacity={0.3} />
              <div>Select a flag to view results</div>
            </div>
          ) : (
            <FlagDetail flag={selected} projectId={projectId}
              onUpdated={(f) => { setFlags((prev) => prev?.map((x) => x.id === f.id ? f : x) ?? prev); setSearchParams({ flag: f.flag_key }, { replace: true }) }}
              onDeleted={() => { setFlags((prev) => prev?.filter((x) => x.id !== selected.id) ?? prev); clearSelection() }}
            />
          )}
        </div>
      </div>
    </Shell>
  )
}
