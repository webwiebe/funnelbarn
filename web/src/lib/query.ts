export type QueryValue = string | number | boolean | readonly string[] | null | undefined

// withQuery appends a query string to a path. Empty values (undefined, null,
// '', 0, false and an empty array) are dropped, an array is joined with commas,
// and the '?' is added only when something is left. Keys keep the order given.
export function withQuery(path: string, params: Record<string, QueryValue> = {}): string {
  const qs = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (!value) continue
    if (typeof value === 'object') {
      if (value.length) qs.set(key, value.join(','))
    } else {
      qs.set(key, String(value))
    }
  }
  const q = qs.toString()
  return q ? `${path}?${q}` : path
}
