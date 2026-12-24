// percent renders a fraction, or a dash when there was nothing to divide by.
export function percent(rate: number | null): string {
  return rate === null ? '–' : `${Math.round(rate * 100)}%`
}

// splitPage separates the host of a page key from its path. A key is always a
// host followed by a path that starts at the first slash.
export function splitPage(page: string): { host: string; path: string } {
  const slash = page.indexOf('/')
  return { host: page.slice(0, slash), path: page.slice(slash) }
}
