import { describe, it, expect, vi, afterEach } from 'vitest'
import { getPageDetail, getPageVisitors, getVisitor, listPages } from './api.pages'

afterEach(() => {
  vi.restoreAllMocks()
})

describe('listPages', () => {
  it('asks for one screen of pages and leaves empty filters out', async () => {
    const body = { pages: [], total: 0, totals: {}, limit: 50, offset: 0 }
    const fetch = vi.fn().mockResolvedValue({
      status: 200,
      ok: true,
      text: () => Promise.resolve(JSON.stringify(body)),
      json: () => Promise.resolve(body),
      headers: new Headers(),
    })
    globalThis.fetch = fetch

    const result = await listPages('p1', {
      range: '7d', environment: 'production', device: '', q: 'docs', sort: 'views', order: 'desc', limit: 50, offset: 0,
    })

    const url = new URL(fetch.mock.calls[0][0] as string, 'http://x')
    expect(url.pathname).toBe('/api/v1/projects/p1/pages')
    expect(url.search).toBe('?range=7d&environment=production&q=docs&sort=views&order=desc&limit=50')
    expect(result).toEqual(body)
  })
})

describe('getPageDetail', () => {
  it('sends every filter as its own parameter', async () => {
    const body = { page: 'site.test/' }
    const fetch = vi.fn().mockResolvedValue({
      status: 200,
      ok: true,
      text: () => Promise.resolve(JSON.stringify(body)),
      json: () => Promise.resolve(body),
      headers: new Headers(),
    })
    globalThis.fetch = fetch

    await getPageDetail('p1', { page: 'site.test/', range: '7d', environment: '', filters: { source: '(none)', device: 'mobile' } })

    const url = new URL(fetch.mock.calls[0][0] as string, 'http://x')
    expect(url.pathname).toBe('/api/v1/projects/p1/pages/detail')
    expect(Object.fromEntries(url.searchParams)).toEqual({ page: 'site.test/', range: '7d', source: '(none)', device: 'mobile' })
  })
})

describe('visitors', () => {
  function answer(body: unknown) {
    const fetch = vi.fn().mockResolvedValue({
      status: 200,
      ok: true,
      text: () => Promise.resolve(JSON.stringify(body)),
      json: () => Promise.resolve(body),
      headers: new Headers(),
    })
    globalThis.fetch = fetch
    return () => new URL(fetch.mock.calls[0][0] as string, 'http://x')
  }

  it('lists them under the filters of the screen', async () => {
    const url = answer({ visitors: [] })
    await getPageVisitors('p1', {
      page: '', range: '7d', environment: '', filters: { device: 'mobile' },
      repeat: '1', sort: 'visits', order: 'desc', limit: 25, offset: 0,
    })
    expect(url().pathname).toBe('/api/v1/projects/p1/pages/visitors')
    expect(url().search).toBe('?range=7d&repeat=1&sort=visits&order=desc&limit=25&device=mobile')
  })

  it('asks for one by a session, never by an address', async () => {
    const url = answer({ sessions: [] })
    await getVisitor('p1', { session: 's1', environment: 'production', limit: 10, offset: 10 })
    expect(url().pathname).toBe('/api/v1/projects/p1/pages/visitor')
    expect(url().search).toBe('?session=s1&environment=production&limit=10&offset=10')
  })
})
