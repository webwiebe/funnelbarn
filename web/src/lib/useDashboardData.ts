import { useEffect, useState } from 'react'
import { api } from './api'
import type { DashboardData } from './api'
import { reportError } from './bugbarn'

// useDashboardData loads the overview for the project, range and environment.
// Each effect run has its own cancelled flag, so a response that arrives after
// the inputs changed neither replaces newer data nor ends the newer request's
// loading state.
export function useDashboardData(projectId: string | undefined, range: string, environment: string) {
  const [data, setData] = useState<DashboardData | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!projectId) return
    let cancelled = false
    setLoading(true)
    setError(null)
    api.getDashboard(projectId, range, environment)
      .then((d) => { if (!cancelled) setData(d) })
      .catch((e: unknown) => {
        if (cancelled) return
        reportError(e, { source: 'Dashboard.getDashboard' })
        setError(String(e))
      })
      .finally(() => { if (!cancelled) setLoading(false) })
    return () => { cancelled = true }
  }, [projectId, range, environment])

  return { data, loading, error }
}
