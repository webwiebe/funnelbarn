import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderHook, act, waitFor } from '@testing-library/react'
import { useDashboardData } from './useDashboardData'
import type { DashboardData } from './api'

const mockApi = vi.hoisted(() => ({ getDashboard: vi.fn() }))
const report = vi.hoisted(() => ({ reportError: vi.fn() }))

vi.mock('./api', () => ({ api: mockApi }))
vi.mock('./bugbarn', () => report)

function deferred<T>() {
  let resolve!: (v: T) => void
  let reject!: (e: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}

const dash = (n: number) => ({ total_events: n }) as unknown as DashboardData

describe('useDashboardData', () => {
  beforeEach(() => { vi.clearAllMocks() })

  it('keeps the newer response when an older one arrives last', async () => {
    const first = deferred<DashboardData>()
    const second = deferred<DashboardData>()
    mockApi.getDashboard.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise)

    const { result, rerender } = renderHook(({ range }) => useDashboardData('p1', range, ''), { initialProps: { range: '7d' } })
    rerender({ range: '30d' })

    await act(async () => { second.resolve(dash(30)) })
    await waitFor(() => expect(result.current.data).toEqual(dash(30)))
    expect(result.current.loading).toBe(false)

    await act(async () => { first.resolve(dash(7)) })
    expect(result.current.data).toEqual(dash(30))
  })

  it('does not end the newer request loading state when an older one settles', async () => {
    const first = deferred<DashboardData>()
    const second = deferred<DashboardData>()
    mockApi.getDashboard.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise)

    const { result, rerender } = renderHook(({ range }) => useDashboardData('p1', range, ''), { initialProps: { range: '7d' } })
    rerender({ range: '30d' })
    await act(async () => { first.resolve(dash(7)) })

    expect(result.current.loading).toBe(true)
    expect(result.current.data).toBeNull()
  })

  it('ignores an older failure and reports a current one', async () => {
    const first = deferred<DashboardData>()
    const second = deferred<DashboardData>()
    mockApi.getDashboard.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise)

    const { result, rerender } = renderHook(({ range }) => useDashboardData('p1', range, ''), { initialProps: { range: '7d' } })
    rerender({ range: '30d' })
    await act(async () => { first.reject(new Error('old')) })
    expect(result.current.error).toBeNull()
    expect(report.reportError).not.toHaveBeenCalled()

    await act(async () => { second.reject(new Error('current')) })
    await waitFor(() => expect(result.current.error).toContain('current'))
    expect(report.reportError).toHaveBeenCalledTimes(1)
    expect(result.current.loading).toBe(false)
  })

  it('loads nothing without a project', () => {
    renderHook(() => useDashboardData(undefined, '7d', ''))
    expect(mockApi.getDashboard).not.toHaveBeenCalled()
  })
})
