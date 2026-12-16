// The Start page opens for everyone who has the guide, finished or not,
// and "/" lands an owner or admin on it while the guide shows; everyone else
// goes to Projects.
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import type { GetStartedStatus } from '@/api/get-started'

const getMe = vi.fn()
vi.mock('@/api', () => ({ getMe: () => getMe() }))
const api = vi.hoisted(() => ({
  getGetStarted: vi.fn(),
  skipGetStartedStep: vi.fn(),
  skipGetStartedMCP: vi.fn(),
  setGetStartedHidden: vi.fn(),
}))
vi.mock('@/api/get-started', () => api)

import GetStartedPage, { HomeRedirect } from './GetStartedPage'

function renderAt(url: string) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[url]}>
        <Routes>
          <Route path="/" element={<HomeRedirect />} />
          <Route path="/start" element={<GetStartedPage />} />
          <Route path="/projects" element={<p>Projects page</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const status = (over: Partial<GetStartedStatus> = {}): GetStartedStatus => ({
  audience: 'manager', hidden: false, mcp_connected: false, assistant_ready: false, trial_ai_credit: false, has_project: false,
  steps: [{ id: 'mcp', state: 'todo' }],
  ...over,
})
const allDone = status({ steps: [{ id: 'mcp', state: 'done' }] })

beforeEach(() => {
  vi.clearAllMocks()
  getMe.mockResolvedValue({ id: 1, role: 'project_manager', tenant_kind: 'customer' })
})

describe('GetStartedPage', () => {
  it('shows the card while a step is left, also to a person who hid it', async () => {
    api.getGetStarted.mockResolvedValue(status({ hidden: true }))
    renderAt('/start')
    expect(await screen.findByRole('heading', { name: 'Start' })).toBeInTheDocument()
    expect(screen.getByTestId('get-started')).toBeInTheDocument()
  })

  it.each([
    ['a project manager', allDone],
    ['an admin whose organization has a project', status({ audience: 'admin', assistant_ready: true, has_project: true, steps: [{ id: 'ai', state: 'done', detail: 'gemini' }, { id: 'integrations', state: 'skipped' }] })],
  ])('shows the finished steps to %s instead of leaving for Projects', async (_, s) => {
    api.getGetStarted.mockResolvedValue(s)
    renderAt('/start')
    expect(await screen.findByTestId('get-started')).toBeInTheDocument()
    for (const st of s.steps) expect(screen.getByTestId(`get-started-step-${st.id}`)).toHaveAttribute('data-state', st.state)
    expect(screen.queryByText('Projects page')).toBeNull()
  })

  it('shows how to start the first project once every step is done and the assistant works', async () => {
    api.getGetStarted.mockResolvedValue({ ...allDone, audience: 'admin', assistant_ready: true })
    renderAt('/start')
    expect(await screen.findByTestId('get-started-done')).toBeInTheDocument()
  })

  it('sends a person outside the audience to Projects without asking', async () => {
    getMe.mockResolvedValue({ id: 1, role: 'owner', tenant_kind: 'vendor' })
    renderAt('/start')
    expect(await screen.findByText('Projects page')).toBeInTheDocument()
    expect(api.getGetStarted).not.toHaveBeenCalled()
  })
})

describe('HomeRedirect', () => {
  it('lands an owner or admin on Start while the guide shows', async () => {
    api.getGetStarted.mockResolvedValue(status({ audience: 'admin' }))
    renderAt('/')
    expect(await screen.findByTestId('get-started')).toBeInTheDocument()
  })

  it.each([
    ['the person hid it', status({ audience: 'admin', hidden: true })],
    ['every step is done and the organization has a project', { ...allDone, audience: 'admin' as const, assistant_ready: true, has_project: true }],
    ['the person is a project manager', status()],
  ])('lands on Projects when %s', async (_, s) => {
    api.getGetStarted.mockResolvedValue(s)
    renderAt('/')
    expect(await screen.findByText('Projects page')).toBeInTheDocument()
  })

  it('lands an owner or admin on Start for the first project', async () => {
    api.getGetStarted.mockResolvedValue({ ...allDone, audience: 'admin', assistant_ready: true })
    renderAt('/')
    expect(await screen.findByTestId('get-started-done')).toBeInTheDocument()
  })

  it('waits for the status before it lands anywhere', async () => {
    let answer: (s: GetStartedStatus) => void = () => {}
    api.getGetStarted.mockReturnValue(new Promise(r => { answer = r }))
    renderAt('/')
    await vi.waitFor(() => expect(api.getGetStarted).toHaveBeenCalled())
    expect(screen.queryByText('Projects page')).toBeNull()
    answer(status({ audience: 'admin' }))
    expect(await screen.findByTestId('get-started')).toBeInTheDocument()
  })
})
