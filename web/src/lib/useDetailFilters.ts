import { useCallback } from 'react'
import { useSearchParams } from 'react-router-dom'

// The page and the period are in the address beside the filters.
const NOT_FILTERS = ['page', 'range']
const DEFAULT_RANGE = '30d'

// useDetailFilters reads the page screen's state from the address, so a view
// can be shared. Every parameter besides the page and the period is a filter.
export function useDetailFilters() {
  const [params, setParams] = useSearchParams()
  const filters: Record<string, string> = {}
  for (const [key, value] of params) {
    if (!NOT_FILTERS.includes(key)) filters[key] = value
  }

  const set = useCallback((key: string, value: string) => {
    setParams((current) => {
      const next = new URLSearchParams(current)
      if (value) next.set(key, value)
      else next.delete(key)
      return next
    })
  }, [setParams])

  const clear = useCallback(() => {
    setParams((current) => {
      const next = new URLSearchParams(current)
      for (const key of Array.from(next.keys())) {
        if (!NOT_FILTERS.includes(key)) next.delete(key)
      }
      return next
    })
  }, [setParams])

  return {
    page: params.get('page') ?? '',
    range: params.get('range') ?? DEFAULT_RANGE,
    filters,
    setFilter: set,
    setRange: useCallback((range: string) => set('range', range === DEFAULT_RANGE ? '' : range), [set]),
    clearFilters: clear,
  }
}
