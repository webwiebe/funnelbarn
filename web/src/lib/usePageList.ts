import { useCallback, useEffect, useState } from 'react'
import { listPages, type PageListing, type PageListParams } from './api.pages'
import { reportError } from './bugbarn'

// usePageList loads one screen of the page list. The previous screen stays in
// data while the next one loads, and a late answer to an older request is
// dropped.
export function usePageList(projectId: string | undefined, params: PageListParams) {
  const [data, setData] = useState<PageListing | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [attempt, setAttempt] = useState(0)
  const { range, environment, device, q, sort, order, limit, offset } = params

  useEffect(() => {
    if (!projectId) return
    let cancelled = false
    setLoading(true)
    setError(null)
    listPages(projectId, { range, environment, device, q, sort, order, limit, offset })
      .then((d) => { if (!cancelled) setData(d) })
      .catch((e: unknown) => {
        if (cancelled) return
        reportError(e, { source: 'Pages.listPages' })
        setData(null)
        setError(e instanceof Error ? e.message : String(e))
      })
      .finally(() => { if (!cancelled) setLoading(false) })
    return () => { cancelled = true }
  }, [projectId, range, environment, device, q, sort, order, limit, offset, attempt])

  const retry = useCallback(() => setAttempt((n) => n + 1), [])
  return { data, loading, error, retry }
}
