import type { ReactNode } from 'react'
import { describe, it, expect, vi, beforeAll, beforeEach, afterEach } from 'vitest'
import { render, screen, waitFor, cleanup, fireEvent, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import PageDetail from './PageDetail'
import type { PageCounts, PageDetailData, ValueCounts } from '../lib/api.pages'

vi.mock('../components/shell/Shell', () => ({
  default: ({ children }: { children: ReactNode }) => <div>{children}</div>,
}))
vi.mock('../lib/projects', () => ({
  useProjects: () => ({ selectedEnvironment: 'production' }),
}))
// The chart draws from its own measured size, which jsdom has none of.
vi.mock('../components/pages/TrendChart', () => ({
  TrendChart: ({ series }: { series: unknown[] }) => <div>{series.length} days</div>,
}))
const mockGet = vi.hoisted(() => vi.fn())
const mockRecordings = vi.hoisted(() => vi.fn())
// The visitor table has its own tests.
vi.mock('../components/pages/VisitorsTable', () => ({
  VisitorsTable: ({ params }: { params: { page: string } }) => <div>visitors of {params.page}</div>,
}))
vi.mock('../lib/api.pages', () => ({ getPageDetail: mockGet, getPageRecordings: mockRecordings, NO_VALUE: '(none)' }))
vi.mock('../lib/analytics', () => ({ trackEvent: vi.fn() }))
// The player has its own tests.
vi.mock('../components/sessions/SessionReplay', () => ({
  SessionReplay: ({ recording, onClose }: { recording: { id: string }; onClose: () => void }) => (
    <button type="button" onClick={onClose}>playing {recording.id}</button>
  ),
}))
vi.mock('../lib/bugbarn', () => ({ reportError: vi.fn() }))

function counts(views: number, over: Partial<PageCounts> = {}): PageCounts {
  return {
    views, visits: views, returning_visits: 1, entries: views, exits: 1, engaged: 1, bounces: 0,
    engagement_rate: 0.5, exit_rate: 0.25, bounce_rate: 0.1, ...over,
  }
}

const value = (v: string, views: number, over: Partial<PageCounts> = {}): ValueCounts => ({ value: v, ...counts(views, over) })

function detail(over: Partial<PageDetailData> = {}): PageDetailData {
  return {
    page: 'site.test/pricing',
    totals: counts(120),
    timing: { ttfb_ms: 80, fcp_ms: null, lcp_ms: 2400, samples: 4 },
    activity: { samples: 0, visible_ms: null, clicks_per_view: null, scroll_samples: 0, scroll_reach: [0, 0, 0, 0] },
    actions: { click_out: [], form_start: [], form_submit: [] },
    series: [{ day: '2026-03-01', ...counts(120) }],
    breakdowns: {
      source: [value('', 90), value('google.com', 30, { exit_rate: null })],
      next: [value('', 100), value('site.test/signup', 20)],
      country: [value('NL', 120)],
      browser: Array.from({ length: 12 }, (_, i) => value(`browser ${String(i).padStart(2, '0')}`, 100 - i)),
    },
    ...over,
  }
}

function recorded(total: number) {
  const recordings = Array.from({ length: Math.min(total, 10) }, (_, i) => ({
    id: `rec${i}`, session_id: `s${i}`, device_type: i ? 'mobile' : 'desktop', duration_ms: 65_000,
    started_at: '2026-03-01T10:00:00Z',
  }))
  return { recordings, total, limit: 10, offset: 0 }
}

function Address() {
  return <output data-testid="address">{useLocation().search}</output>
}

function renderDetail(query = '?page=site.test%2Fpricing') {
  return render(
    <MemoryRouter initialEntries={[`/pages/p1/view${query}`]}>
      <Routes>
        <Route path="/pages/:projectId/view" element={<><PageDetail /><Address /></>} />
      </Routes>
    </MemoryRouter>,
  )
}

const lastParams = () => mockGet.mock.lastCall?.[1]
// Role queries walk the whole screen, which holds a table per breakdown, so
// cards are found by their label and rows by their markup.
const card = (name: string) => screen.findByLabelText(name, { selector: 'section' })
const names = (region: HTMLElement) => Array.from(region.querySelectorAll('tbody tr td:first-child'), (cell) => cell.textContent)

// Every render draws all the breakdowns; a loaded CI host needs the room.
describe('PageDetail', { timeout: 20_000 }, () => {
  beforeAll(() => {
    mockGet.mockResolvedValue(detail())
    mockRecordings.mockResolvedValue(recorded(0))
    renderDetail()
    cleanup()
  }, 30_000)

  beforeEach(() => {
    mockGet.mockReset()
    mockGet.mockResolvedValue(detail())
    mockRecordings.mockReset()
    mockRecordings.mockResolvedValue(recorded(0))
  })
  afterEach(cleanup)

  it('shows the page, its totals and what each breakdown is made of', async () => {
    renderDetail()
    expect(await screen.findByText('/pricing', { selector: 'h1' })).toBeTruthy()
    expect(names(await card('Sources'))).toEqual(['Direct or unknown', 'google.com'])
    expect(names(await card('Countries'))).toEqual(['Netherlands'])
    expect(screen.getByText('2.4 s')).toBeTruthy()
    expect(screen.getByText('80 ms')).toBeTruthy()
    expect(screen.getByText('1 days')).toBeTruthy()
    expect(mockGet).toHaveBeenCalledWith('p1', { page: 'site.test/pricing', range: '30d', environment: 'production', filters: {} })
  })

  it('filters on a clicked value and removes the filter again', async () => {
    renderDetail()
    fireEvent.click(within(await card('Sources')).getByRole('button', { name: 'Direct or unknown' }))
    await waitFor(() => expect(lastParams().filters).toEqual({ source: '(none)' }))
    fireEvent.click(within(await card('Countries')).getByRole('button', { name: 'Netherlands' }))
    await waitFor(() => expect(lastParams().filters).toEqual({ source: '(none)', country: 'NL' }))
    expect(screen.getByLabelText('Remove filter Sources').textContent).toContain('Direct or unknown')

    fireEvent.click(screen.getByLabelText('Remove filter Sources'))
    await waitFor(() => expect(lastParams().filters).toEqual({ country: 'NL' }))
    fireEvent.click(screen.getByText('Clear all'))
    await waitFor(() => expect(lastParams().filters).toEqual({}))
  })

  it('takes period and filters from the address and keeps the page when clearing', async () => {
    renderDetail('?page=site.test%2Fpricing&range=7d&device=mobile')
    await screen.findByLabelText('Remove filter Devices')
    expect(lastParams()).toMatchObject({ range: '7d', filters: { device: 'mobile' } })
    fireEvent.click(screen.getByText('Clear all'))
    await waitFor(() => expect(screen.getByTestId('address').textContent).toBe('?page=site.test%2Fpricing&range=7d'))
    fireEvent.click(screen.getByText('30d'))
    await waitFor(() => expect(screen.getByTestId('address').textContent).toBe('?page=site.test%2Fpricing'))
  })

  it('sorts and pages a breakdown on its own', async () => {
    renderDetail()
    const browsers = await card('Browsers')
    expect(names(browsers)).toHaveLength(10)
    fireEvent.click(within(browsers).getByRole('button', { name: 'Next' }))
    expect(names(browsers)).toEqual(['browser 10', 'browser 11'])
    fireEvent.click(within(browsers).getByRole('button', { name: 'Value' }))
    expect(names(browsers)[0]).toBe('browser 00')
    fireEvent.change(within(browsers).getByLabelText('Rows'), { target: { value: '25' } })
    expect(names(browsers)).toHaveLength(12)

    // A value without a rate stays last in both directions.
    const sources = await card('Sources')
    fireEvent.click(within(sources).getByRole('button', { name: 'Exit' }))
    expect(names(sources)).toEqual(['Direct or unknown', 'google.com'])
    fireEvent.click(within(sources).getByRole('button', { name: 'Exit' }))
    expect(names(sources)).toEqual(['Direct or unknown', 'google.com'])
    fireEvent.click(within(sources).getByRole('button', { name: 'Views' }))
    fireEvent.click(within(sources).getByRole('button', { name: 'Views' }))
    expect(names(sources)).toEqual(['google.com', 'Direct or unknown'])
  })

  it('plays the recordings that match the filters', async () => {
    mockRecordings.mockResolvedValue(recorded(12))
    renderDetail('?page=site.test%2Fpricing&device=mobile')
    const list = await screen.findByLabelText('Recordings', { selector: 'section' })
    await waitFor(() => expect(list.querySelectorAll('li')).toHaveLength(10))
    expect(mockRecordings).toHaveBeenLastCalledWith('p1', {
      page: 'site.test/pricing', range: '30d', environment: 'production', filters: { device: 'mobile' }, limit: 10, offset: 0,
    })
    fireEvent.click(within(list).getByText('Next'))
    await waitFor(() => expect(mockRecordings.mock.lastCall?.[1]).toMatchObject({ offset: 10 }))

    await waitFor(() => expect(list.querySelectorAll('li')).toHaveLength(10))
    fireEvent.click(list.querySelector('li button')!)
    fireEvent.click(screen.getByText('playing rec0'))
    expect(screen.queryByText('playing rec0')).toBeNull()
  })

  it('says when nothing was recorded, and when the list failed', async () => {
    renderDetail()
    expect(await screen.findByText('No recordings match.')).toBeTruthy()
    cleanup()

    mockRecordings.mockRejectedValueOnce(new Error('HTTP 503'))
    renderDetail()
    expect(await screen.findByText(/Could not load the recordings: HTTP 503/)).toBeTruthy()
    fireEvent.click(screen.getByText('Retry'))
    expect(await screen.findByText('No recordings match.')).toBeTruthy()
  })

  it('links to the pages visitors went on to', async () => {
    renderDetail('?page=site.test%2Fpricing&range=7d')
    const next = await card('Went next')
    expect(names(next)).toEqual(['Left the site', '/signup'])
    expect(within(next).getByRole('link', { name: 'View site.test/signup' }).getAttribute('href'))
      .toBe('/pages/p1/view?page=site.test%2Fsignup&range=7d')
    expect(screen.getByText('All pages', { exact: false }).getAttribute('href')).toBe('/pages/p1?range=7d')
  })

  it('shows how far visitors scrolled, where they clicked out and which forms they used', async () => {
    mockGet.mockResolvedValue(detail({
      activity: { samples: 8, visible_ms: 75_000, clicks_per_view: 2.25, scroll_samples: 8, scroll_reach: [8, 4, 2, 0] },
      actions: {
        click_out: [{ value: 'jobs.test/apply', count: 5, views: 3 }, { value: 'mailto', count: 1, views: 1 }],
        form_start: [{ value: 'signup', count: 6, views: 6 }],
        form_submit: [{ value: 'signup', count: 2, views: 2 }, { value: 'search', count: 1, views: 1 }],
      },
    }))
    renderDetail()

    const depth = await screen.findByRole('region', { name: 'Scroll depth' })
    expect(within(depth).getAllByRole('listitem').map((li) => li.textContent))
      .toEqual(['A quarter100%', 'Half50%', 'Three quarters25%', 'The end0%'])
    expect(screen.getByText('1 min 15 s')).toBeTruthy()
    expect(screen.getByText('2.3')).toBeTruthy()

    const rows = (title: string) => within(screen.getByRole('region', { name: title }))
      .getAllByRole('row').slice(1).map((r) => r.textContent)
    expect(rows('Clicked out to')).toEqual(['jobs.test/apply53', 'mailto11'])
    expect(rows('Forms')).toEqual(['signup62', 'search01'])
    fireEvent.click(within(screen.getByRole('region', { name: 'Forms' })).getByText('Sent on'))
    fireEvent.click(within(screen.getByRole('region', { name: 'Forms' })).getByText('Sent on'))
    expect(rows('Forms')).toEqual(['search01', 'signup62'])
  })

  it('says when no view has reported activity yet', async () => {
    mockGet.mockResolvedValue(detail())
    renderDetail()
    expect(await screen.findByText(/No scroll, time on page or click data/)).toBeTruthy()
  })

  it('says when the filters leave nothing, and why loading failed', async () => {
    mockGet.mockResolvedValue(detail({ totals: counts(0) }))
    renderDetail()
    expect(await screen.findByText(/No views of this page match/)).toBeTruthy()
    cleanup()

    mockGet.mockRejectedValueOnce(new Error('HTTP 500'))
    renderDetail()
    expect(await screen.findByText(/Could not load this page: HTTP 500/)).toBeTruthy()
    fireEvent.click(screen.getByText('Try again'))
    expect(await screen.findByText(/No views of this page match/)).toBeTruthy()
  })
})
