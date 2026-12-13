import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderHook, waitFor } from '@testing-library/react'
import { LAST_PROJECT_ID_KEY, readLastProjectId } from '../../lib/selectedProject'
import { useIambarn, useRememberProject } from './shellHooks'

const mockGetClientConfig = vi.fn()

vi.mock('../../lib/api', () => ({
  api: { getClientConfig: (...args: unknown[]) => mockGetClientConfig(...args) },
}))

let mockWidgetUrl: string | undefined
vi.mock('../../lib/iambarn-widget', () => ({
  useIambarnWidget: (url?: string) => {
    mockWidgetUrl = url
    return url !== undefined
  },
}))

const iambarn = { server_url: 'https://iam.example', client_id: 'c1', widget_url: 'https://iam.example/widget.js' }

beforeEach(() => {
  vi.clearAllMocks()
  mockWidgetUrl = undefined
  window.localStorage.clear()
  document.cookie = 'funnelbarn_auth_method=; path=/; max-age=0'
})

describe('useRememberProject', () => {
  it('stores the active project id', () => {
    renderHook(() => useRememberProject('proj-1'))
    expect(readLastProjectId()).toBe('proj-1')
  })

  it('leaves the stored id alone when there is no project', () => {
    window.localStorage.setItem(LAST_PROJECT_ID_KEY, 'earlier')
    renderHook(() => useRememberProject(undefined))
    expect(readLastProjectId()).toBe('earlier')
  })

  it('follows the project when it changes', () => {
    const { rerender } = renderHook(({ id }) => useRememberProject(id), { initialProps: { id: 'a' } })
    rerender({ id: 'b' })
    expect(readLastProjectId()).toBe('b')
  })
})

describe('useIambarn', () => {
  it('does not fetch without the OIDC cookie', async () => {
    const { result } = renderHook(() => useIambarn())
    await new Promise((r) => setTimeout(r, 0))
    expect(mockGetClientConfig).not.toHaveBeenCalled()
    expect(result.current).toEqual({ cfg: null, ready: false })
  })

  it('returns the config and loads the widget for an OIDC session', async () => {
    document.cookie = 'funnelbarn_auth_method=oidc; path=/'
    mockGetClientConfig.mockResolvedValue({ iambarn })
    const { result } = renderHook(() => useIambarn())
    await waitFor(() => expect(result.current.cfg).toEqual(iambarn))
    expect(mockWidgetUrl).toBe(iambarn.widget_url)
    expect(result.current.ready).toBe(true)
  })

  it('keeps the config empty when client-config carries no iambarn block', async () => {
    document.cookie = 'funnelbarn_auth_method=oidc; path=/'
    mockGetClientConfig.mockResolvedValue({})
    const { result } = renderHook(() => useIambarn())
    await waitFor(() => expect(mockGetClientConfig).toHaveBeenCalled())
    expect(result.current.cfg).toBeNull()
  })

  it('swallows a failed config fetch', async () => {
    document.cookie = 'funnelbarn_auth_method=oidc; path=/'
    mockGetClientConfig.mockRejectedValue(new Error('boom'))
    const { result } = renderHook(() => useIambarn())
    await waitFor(() => expect(mockGetClientConfig).toHaveBeenCalled())
    await new Promise((r) => setTimeout(r, 0))
    expect(result.current.cfg).toBeNull()
  })

  it('ignores a config that resolves after unmount', async () => {
    document.cookie = 'funnelbarn_auth_method=oidc; path=/'
    let resolve!: (v: unknown) => void
    mockGetClientConfig.mockReturnValue(new Promise((r) => { resolve = r }))
    const { result, unmount } = renderHook(() => useIambarn())
    unmount()
    resolve({ iambarn })
    await new Promise((r) => setTimeout(r, 0))
    expect(result.current.cfg).toBeNull()
  })
})
