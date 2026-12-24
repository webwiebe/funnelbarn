import type { ReactNode } from 'react'
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, waitFor, cleanup, fireEvent, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import Visitors from './Visitors'
import Visitor from './Visitor'
import type { VisitorData, VisitorRow, VisitorsData } from '../lib/api.pages'

vi.mock('../components/shell/Shell', () => ({
  default: ({ children }: { children: ReactNode }) => <div>{children}</div>,
}))
vi.mock('../lib/projects', () => ({
  useProjects: () => ({ selectedEnvironment: 'production' }),
}))
const mockList = vi.hoisted(() => vi.fn())
const mockOne = vi.hoisted(() => vi.fn())
vi.mock('../lib/api.pages', () => ({ getPageVisitors: mockList, getVisitor: mockOne }))
vi.mock('../lib/analytics', () => ({ trackEvent: vi.fn() }))
// The player has its own tests.
vi.mock('../components/sessions/SessionReplay', () => ({
  SessionReplay: ({ recording, onClose }: { recording: { id: string }; onClose: () => void }) => (
    <button type="button" onClick={onClose}>playing {recording.id}</button>
  ),
}))
vi.mock('../lib/bugbarn', () => ({ reportError: vi.fn() }))

function row(over: Partial<VisitorRow> = {}): VisitorRow {
  return {
    session_id: 's1', ip: '203.0.113.5', country: 'NL', device: 'desktop', browser: 'Firefox', os: 'Linux',
    connection: 'residential', identified: false, visits: 3, views: 7, pages: 2, engaged: 1,
    first_seen: '2026-03-01T10:00:00Z', last_seen: '2026-03-02T10:00:00Z', ...over,
  }
}

const listing = (over: Partial<VisitorsData> = {}): VisitorsData => ({
  visitors: [row(), row({ session_id: 's2', ip: '', browser: '', os: '', identified: true })],
  total: 60, repeat: 4, limit: 25, offset: 0, ...over,
})

function visitor(over: Partial<VisitorData> = {}): VisitorData {
  return {
    ...row(),
    visits: 12, truncated: true, limit: 10, offset: 0,
    sessions: [{
      session_id: 's1', started: '2026-03-02T10:00:00Z', source: 'news.example', campaign: 'spring', views: 1,
      recordings: [{ id: 'rec1', session_id: 's1', device_type: 'desktop', duration_ms: 65_000, started_at: '2026-03-02T10:00:00Z' }] as never,
      steps: [
        { name: 'page_view', page: 'site.test/pricing', at: '2026-03-02T10:00:00Z' },
        { name: 'signup_click', page: 'site.test/pricing', at: '2026-03-02T10:00:05Z', properties: { plan: 'pro', seats: [2] } },
      ],
    }],
    ...over,
  }
}

function renderAt(path: string) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/pages/:projectId/visitors" element={<Visitors />} />
        <Route path="/pages/:projectId/visitor" element={<Visitor />} />
      </Routes>
    </MemoryRouter>,
  )
}

const asked = () => mockList.mock.lastCall?.[1]

beforeEach(() => {
  mockList.mockResolvedValue(listing())
  mockOne.mockResolvedValue(visitor())
})

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

describe('Visitors', { timeout: 20_000 }, () => {
  it('lists who came, and opens them without an address in the link', async () => {
    renderAt('/pages/p1/visitors')
    const link = await screen.findByText('203.0.113.5')
    expect(link.getAttribute('href')).toBe('/pages/p1/visitor?session=s1')
    expect(screen.getByText('Unknown address').getAttribute('href')).toBe('/pages/p1/visitor?session=s2')
    expect(screen.getByText('signed in')).toBeTruthy()
    expect(screen.getByText('4 came more than once.')).toBeTruthy()
    expect(asked()).toMatchObject({ page: '', range: '30d', environment: 'production', sort: 'last_seen', order: 'desc' })
  })

  it('keeps repeat visitors, sorts and pages', async () => {
    renderAt('/pages/p1/visitors')
    await screen.findByText('203.0.113.5')

    fireEvent.click(screen.getByText('Next'))
    await waitFor(() => expect(asked()).toMatchObject({ offset: 25 }))
    fireEvent.click(screen.getByText('Repeat visitors'))
    await waitFor(() => expect(asked()).toMatchObject({ repeat: '1', offset: 0 }))
    fireEvent.click(screen.getByText('Visits'))
    await waitFor(() => expect(asked()).toMatchObject({ sort: 'visits', order: 'desc' }))
    fireEvent.change(screen.getByRole('combobox'), { target: { value: '100' } })
    await waitFor(() => expect(asked()).toMatchObject({ limit: 100 }))
    fireEvent.click(screen.getByText('7d'))
    await waitFor(() => expect(asked()).toMatchObject({ range: '7d' }))
  })

  it('says when nobody matches, and why loading failed', async () => {
    mockList.mockRejectedValueOnce(new Error('HTTP 503'))
    mockList.mockResolvedValue(listing({ visitors: [], total: 0 }))
    renderAt('/pages/p1/visitors')
    expect(await screen.findByText(/Could not load the visitors: HTTP 503/)).toBeTruthy()
    fireEvent.click(screen.getByText('Retry'))
    expect(await screen.findByText('No visitors match.')).toBeTruthy()
  })
})

describe('Visitor', { timeout: 20_000 }, () => {
  it('shows what the visitor did and plays a recording', async () => {
    renderAt('/pages/p1/visitor?session=s1')
    expect(await screen.findByRole('heading', { name: '203.0.113.5' })).toBeTruthy()
    expect(screen.getByText(/Netherlands · Desktop · Firefox on Linux · Residential network/)).toBeTruthy()
    expect(screen.getByText(/From news.example, campaign spring/)).toBeTruthy()
    expect(screen.getByText('signup_click')).toBeTruthy()
    expect(screen.getByText('plan: pro · seats: [2]')).toBeTruthy()
    const steps = screen.getByRole('list')
    expect(within(steps).getAllByRole('link')[0].getAttribute('href')).toBe('/pages/p1/view?page=site.test%2Fpricing')
    expect(screen.getByText(/more events than are listed/)).toBeTruthy()

    fireEvent.click(screen.getByRole('button', { name: /Watch the recording/ }))
    fireEvent.click(screen.getByText('playing rec1'))
    expect(screen.queryByText('playing rec1')).toBeNull()

    fireEvent.click(screen.getByText('Next'))
    await waitFor(() => expect(mockOne.mock.lastCall?.[1]).toMatchObject({ session: 's1', offset: 10 }))
    fireEvent.change(screen.getByRole('combobox'), { target: { value: '50' } })
    await waitFor(() => expect(mockOne.mock.lastCall?.[1]).toMatchObject({ limit: 50, offset: 0 }))
  })

  it('names a visit nothing is known about, and reports a failure', async () => {
    mockOne.mockRejectedValueOnce(new Error('visitor not found'))
    mockOne.mockResolvedValue(visitor({
      ip: '', browser: '', os: '', connection: '', identified: true, visits: 1, truncated: false, sessions: [],
    }))
    renderAt('/pages/p1/visitor?session=gone')
    expect(await screen.findByText(/Could not load this visitor: visitor not found/)).toBeTruthy()
    fireEvent.click(screen.getByText('Try again'))
    expect(await screen.findByRole('heading', { name: 'Unknown address' })).toBeTruthy()
    expect(screen.getByText(/Unknown browser on an unknown system · signed in on the site/)).toBeTruthy()
  })
})
