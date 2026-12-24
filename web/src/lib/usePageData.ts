import { useCallback, useEffect, useState } from 'react'
import { reportError } from './bugbarn'

// usePageData loads what a page screen shows. The previous answer stays in data
// while the next one loads, and a late answer to an older request is dropped.
// load must be a stable function; params must survive JSON.
export function usePageData<P, T>(
  projectId: string | undefined,
  params: P,
  load: (projectId: string, params: P) => Promise<T>,
) {
  const [data, setData] = useState<T | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [attempt, setAttempt] = useState(0)
  const key = JSON.stringify(params)

  useEffect(() => {
    if (!projectId) return
    let cancelled = false
    setLoading(true)
    setError(null)
    load(projectId, JSON.parse(key) as P)
      .then((d) => { if (!cancelled) setData(d) })
      .catch((e: unknown) => {
        if (cancelled) return
        reportError(e, { source: 'Pages.load' })
        setData(null)
        setError(e instanceof Error ? e.message : String(e))
      })
      .finally(() => { if (!cancelled) setLoading(false) })
    return () => { cancelled = true }
  }, [projectId, key, load, attempt])

  const retry = useCallback(() => setAttempt((n) => n + 1), [])
  return { data, loading, error, retry }
}
