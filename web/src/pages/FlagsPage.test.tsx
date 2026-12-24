import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import Flags from './Flags'
import type { FeatureFlag } from '../lib/api'

const mockApi = vi.hoisted(() => ({
  listFlags: vi.fn(),
  getFlagAnalysis: vi.fn(),
  getEnvironments: vi.fn().mockResolvedValue({ environments: [] }),
}))
vi.mock('../lib/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../lib/api')>()
  return { ...actual, api: mockApi }
})
vi.mock('../lib/bugbarn', () => ({ reportError: vi.fn() }))
vi.mock('../lib/projects', () => ({
  useProjects: () => ({ projects: [{ id: 'p1', name: 'My Site', slug: 'my-site', status: 'active' }] }),
}))
vi.mock('../components/shell/Shell', () => ({
  default: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
}))

function makeFlag(key: string, name: string): FeatureFlag {
  return {
    id: key, project_id: 'p1', flag_key: key, name, flag_type: 'boolean',
    variants: '{"on":true,"off":false}', default_variant: 'off', split: '{"on":0,"off":100}',
    conversion_event: '', targeting_rules: '[]', status: 'active', created_at: '',
  } as FeatureFlag
}

function page(path: string) {
  return (
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/flags" element={<Flags />} />
        <Route path="/flags/:projectId" element={<Flags />} />
      </Routes>
    </MemoryRouter>
  )
}

describe('Flags page', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mockApi.listFlags.mockResolvedValue({ flags: [makeFlag('new-checkout', 'New checkout'), makeFlag('dark-mode', 'Dark mode')] })
    mockApi.getFlagAnalysis.mockResolvedValue({ flag: makeFlag('new-checkout', 'New checkout'), results: [] })
  })

  it('asks for a project when none is selected', () => {
    render(page('/flags'))
    expect(screen.getByText('Select a project to manage flags.')).toBeInTheDocument()
    expect(mockApi.listFlags).not.toHaveBeenCalled()
  })

  it('lists the project flags and waits for a selection', async () => {
    render(page('/flags/p1'))
    expect(await screen.findByText('New checkout')).toBeInTheDocument()
    expect(screen.getByText('Dark mode')).toBeInTheDocument()
    expect(screen.getByText('Select a flag to view results')).toBeInTheDocument()
    expect(mockApi.listFlags).toHaveBeenCalledWith('p1')
  })

  it('shows the detail of the flag named in the URL', async () => {
    render(page('/flags/p1?flag=new-checkout'))
    await screen.findByText('Dark mode')
    // The list can render before the flag from the URL is selected.
    await waitFor(() => expect(mockApi.getFlagAnalysis).toHaveBeenCalled())
    expect(screen.queryByText('Select a flag to view results')).not.toBeInTheDocument()
  })

  it('shows a failed load as an error and not as an empty project', async () => {
    mockApi.listFlags.mockRejectedValue(new Error('boom'))
    render(page('/flags/p1'))
    expect(await screen.findByText(/boom/)).toBeInTheDocument()
  })
})
