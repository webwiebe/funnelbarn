import { ArrowLeft } from 'lucide-react'
import { Link, useParams } from 'react-router-dom'
import Shell from '../components/shell/Shell'
import { Choices, RANGES } from '../components/pages/PageFilterBar'
import { VisitorsTable } from '../components/pages/VisitorsTable'
import { useProjects } from '../lib/projects'
import { useDetailFilters } from '../lib/useDetailFilters'
import { C } from '../lib/theme'

/** Everyone who saw any page of the project. */
export default function Visitors() {
  const { projectId = '' } = useParams<{ projectId: string }>()
  const { selectedEnvironment } = useProjects()
  const { range, filters, setRange } = useDetailFilters()
  const params = { page: '', range, environment: selectedEnvironment, filters }

  return (
    <Shell projectId={projectId}>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
        <div>
          <Link to={`/pages/${projectId}`} style={{ display: 'inline-flex', alignItems: 'center', gap: 4, color: C.muted, fontSize: 13, minHeight: 'unset' }}>
            <ArrowLeft size={14} aria-hidden /> All pages
          </Link>
          <h1 style={{ fontSize: 22, fontWeight: 700, color: C.text, margin: '6px 0 0' }}>Visitors</h1>
        </div>
        <Choices label="Period" value={range} options={RANGES} onPick={setRange} />
        <VisitorsTable key={JSON.stringify(params)} projectId={projectId} params={params} />
      </div>
    </Shell>
  )
}
