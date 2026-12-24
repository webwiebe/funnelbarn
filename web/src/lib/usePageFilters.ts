import { useCallback } from 'react'
import { useSearchParams } from 'react-router-dom'
import type { SortOrder } from '../components/ui/DataTable'

export interface PageFilters {
  range: string
  device: string
  q: string
  sort: string
  order: SortOrder
  limit: number
  offset: number
}

const DEFAULTS: PageFilters = { range: '30d', device: '', q: '', sort: 'views', order: 'desc', limit: 50, offset: 0 }

function numberOr(raw: string | null, fallback: number): number {
  const n = Number(raw)
  return Number.isInteger(n) && n > 0 ? n : fallback
}

function read(params: URLSearchParams): PageFilters {
  return {
    range: params.get('range') ?? DEFAULTS.range,
    device: params.get('device') ?? DEFAULTS.device,
    q: params.get('q') ?? DEFAULTS.q,
    sort: params.get('sort') ?? DEFAULTS.sort,
    order: params.get('order') === 'asc' ? 'asc' : DEFAULTS.order,
    limit: numberOr(params.get('limit'), DEFAULTS.limit),
    offset: numberOr(params.get('offset'), DEFAULTS.offset),
  }
}

// usePageFilters keeps the filters of the page screens in the address, so a
// view can be shared and survives a reload. Any change but a move to another
// screen starts again at the first row.
export function usePageFilters() {
  const [params, setParams] = useSearchParams()
  const filters = read(params)

  const setFilters = useCallback((change: Partial<PageFilters>) => {
    setParams((current) => {
      const next = { ...read(current), offset: 0, ...change }
      const out = new URLSearchParams()
      for (const [key, value] of Object.entries(next)) {
        if (value !== DEFAULTS[key as keyof PageFilters]) out.set(key, String(value))
      }
      return out
    }, { replace: true })
  }, [setParams])

  return { filters, setFilters }
}
