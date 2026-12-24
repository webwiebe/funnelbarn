import type { ReactNode } from 'react'
import { describe, it, expect, vi, beforeAll, beforeEach, afterEach } from 'vitest'
import { render, screen, waitFor, cleanup, fireEvent, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import Pages from './Pages'
import type { PageListing, PageRow } from '../lib/api.pages'

// The page chrome has its own tests.
vi.mock('../components/shell/Shell', () => ({
  default: ({ children }: { children: ReactNode }) => <div>{children}</div>,
}))

vi.mock('../lib/projects', () => ({
  useProjects: () => ({ selectedEnvironment: 'production' }),
}))

const mockPages = vi.hoisted(() => ({ listPages: vi.fn(), getPageOverview: vi.fn() }))
// The chart draws from its own measured size, which jsdom has none of.
vi.mock('../components/pages/TrendChart', () => ({
  TrendChart: ({ series }: { series: unknown[] }) => <div>{series.length} days</div>,
}))
vi.mock('../lib/api.pages', () => mockPages)
vi.mock('../lib/bugbarn', () => ({ reportError: vi.fn() }))

function row(page: string, over: Partial<PageRow> = {}): PageRow {
  return {
    page, views: 40, visits: 30, returning_visits: 4, entries: 20, exits: 8, engaged: 10, bounces: 5,
    engagement_rate: 0.25, exit_rate: 0.2, bounce_rate: 0.25, ...over,
  }
}

function listing(pages: PageRow[], total = pages.length): PageListing {
  return { pages, total, totals: row('all'), limit: 50, offset: 0 }
}

const two = () => listing([
  row('site.test/'),
  row('site.test/pricing', { views: 10, bounce_rate: 0.9, entries: 12, engagement_rate: 0.1, exit_rate: null }),
], 120)

function Address() {
  return <output data-testid="address">{useLocation().search}</output>
}

function renderPage(url = '/pages/p1') {
  return render(
    <MemoryRouter initialEntries={[url]}>
      <Routes>
        <Route path="/pages/:projectId" element={<><Pages /><Address /></>} />
      </Routes>
    </MemoryRouter>,
  )
}

const overview = () => ({
  series: [{ day: '2026-03-01', ...row('') }],
  busiest: [row('site.test/', { views: 40 })],
  bouncing: [row('site.test/pricing', { bounce_rate: 0.9 })],
  unengaging: [],
})

const lastParams = () => mockPages.listPages.mock.lastCall?.[1]
const address = () => screen.getByTestId('address').textContent

// A loaded CI host needs more than the default for a screen with this much on it.
describe('Pages', { timeout: 20_000 }, () => {
  // The first render in a worker pays for compiling React and the page tree.
  beforeAll(() => {
    mockPages.listPages.mockResolvedValue(two())
    mockPages.getPageOverview.mockResolvedValue(overview())
    renderPage()
    cleanup()
  }, 30_000)

  beforeEach(() => {
    mockPages.listPages.mockReset()
    mockPages.listPages.mockResolvedValue(two())
    mockPages.getPageOverview.mockReset()
    mockPages.getPageOverview.mockResolvedValue(overview())
  })
  afterEach(cleanup)

  it('lists each page with its numbers for the selected environment', async () => {
    renderPage()
    const table = await screen.findByRole('table', { name: 'Pages' })
    expect(within(table).getByText('/pricing')).toBeTruthy()
    expect(within(table).getByText('90%')).toBeTruthy()
    expect(within(table).getByText('–')).toBeTruthy()
    expect(within(table).getByRole('link', { name: 'Open site.test/pricing' }).getAttribute('href')).toBe('https://site.test/pricing')
    expect(within(table).getByRole('link', { name: '/pricing' }).getAttribute('href')).toBe('/pages/p1/view?page=site.test%2Fpricing')
    expect(screen.getByText('1–50 of 120')).toBeTruthy()
    expect(mockPages.listPages).toHaveBeenCalledWith('p1', {
      range: '30d', environment: 'production', device: '', q: '', sort: 'views', order: 'desc', limit: 50, offset: 0,
    })
  })

  it('shows which pages to look at, under the same filters', async () => {
    renderPage('/pages/p1?device=mobile&sort=page')
    const losing = await screen.findByRole('region', { name: 'Losing visitors' })
    expect(within(losing).getByRole('link').getAttribute('href')).toBe('/pages/p1/view?page=site.test%2Fpricing&device=mobile')
    expect(within(losing).getByText('90%')).toBeTruthy()
    expect(within(screen.getByRole('region', { name: 'Busiest pages' })).getByText('40')).toBeTruthy()
    expect(within(screen.getByRole('region', { name: 'Least engaging' })).getByText('Not enough traffic to say yet.')).toBeTruthy()
    expect(mockPages.getPageOverview).toHaveBeenCalledWith('p1', { range: '30d', device: 'mobile', q: '', environment: 'production' })
  })

  it('sorts on a column, and the other way round on a second click', async () => {
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'Bounce' }))
    await waitFor(() => expect(lastParams()).toMatchObject({ sort: 'bounce_rate', order: 'desc' }))
    fireEvent.click(screen.getByRole('button', { name: 'Bounce' }))
    await waitFor(() => expect(lastParams()).toMatchObject({ sort: 'bounce_rate', order: 'asc' }))
    expect(screen.getByRole('columnheader', { name: 'Bounce' }).getAttribute('aria-sort')).toBe('ascending')

    // Text starts at A, and the first column is one click away from Z.
    fireEvent.click(screen.getByRole('button', { name: 'Page' }))
    await waitFor(() => expect(lastParams()).toMatchObject({ sort: 'page', order: 'asc' }))
  })

  it('moves between screens, and starts again when a filter changes', async () => {
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'Next' }))
    await waitFor(() => expect(lastParams()).toMatchObject({ offset: 50 }))
    expect(address()).toBe('?offset=50')
    fireEvent.click(screen.getByRole('button', { name: 'Prev' }))
    await waitFor(() => expect(lastParams()).toMatchObject({ offset: 0 }))

    fireEvent.click(screen.getByRole('button', { name: 'Next' }))
    fireEvent.change(await screen.findByLabelText('Rows'), { target: { value: '250' } })
    await waitFor(() => expect(lastParams()).toMatchObject({ limit: 250, offset: 0 }))

    fireEvent.click(screen.getByRole('button', { name: 'Mobile' }))
    fireEvent.click(screen.getByRole('button', { name: '7d' }))
    await waitFor(() => expect(lastParams()).toMatchObject({ device: 'mobile', range: '7d' }))
    expect(address()).toContain('device=mobile')
  })

  it('searches once the typing pauses, and clears', async () => {
    renderPage()
    const box = await screen.findByLabelText('Search pages')
    fireEvent.change(box, { target: { value: 'pric' } })
    await waitFor(() => expect(lastParams()).toMatchObject({ q: 'pric' }))
    fireEvent.click(screen.getByRole('button', { name: 'Clear search' }))
    await waitFor(() => expect(lastParams()).toMatchObject({ q: '' }))
  })

  it('takes its filters from the address', async () => {
    renderPage('/pages/p1?range=24h&sort=exit_rate&order=asc&limit=25&offset=25&q=docs&device=tablet')
    await screen.findByRole('table')
    expect(lastParams()).toMatchObject({ range: '24h', sort: 'exit_rate', order: 'asc', limit: 25, offset: 25, q: 'docs', device: 'tablet' })
  })

  it('offers to clear filters that match nothing', async () => {
    mockPages.listPages.mockResolvedValue(listing([]))
    renderPage('/pages/p1?q=nothing')
    fireEvent.click(await screen.findByRole('button', { name: 'Clear filters' }))
    await waitFor(() => expect(lastParams()).toMatchObject({ q: '' }))
    expect(await screen.findByText('No page views in this period.')).toBeTruthy()
  })

  it('says why loading failed and tries again', async () => {
    mockPages.listPages.mockRejectedValueOnce(new Error('HTTP 500'))
    renderPage()
    expect(await screen.findByText(/Could not load the pages: HTTP 500/)).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByRole('table')).toBeTruthy()
  })
})
