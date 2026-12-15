// The Get started strip on every page but its own: the open step, or the
// step whose trip brought the person here, with the control to use marked.
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, useLocation, useNavigate } from 'react-router-dom'
import type { GetStartedStatus } from '@/api/get-started'

vi.mock('@/api', () => ({ getMe: () => Promise.resolve({ id: 1, role: 'owner', tenant_kind: 'customer' }) }))
const api = vi.hoisted(() => ({
  getGetStarted: vi.fn(),
  skipGetStartedStep: vi.fn(),
  skipGetStartedMCP: vi.fn(),
  setGetStartedHidden: vi.fn(),
}))
vi.mock('@/api/get-started', () => api)
const guide = vi.hoisted(() => ({ runGuide: vi.fn(), stopGuide: vi.fn() }))
vi.mock('@/lib/guide', () => guide)

import { GetStartedStrip } from './GetStartedStrip'
import { currentTrip, endTrip, startTrip } from '@/lib/get-started'
import { queryKeys } from '@/lib/query-keys'

function Where() {
  const loc = useLocation()
  return <p data-testid="where">{loc.pathname + loc.search}</p>
}

function GoToIntegrations() {
  const navigate = useNavigate()
  return <button onClick={() => navigate('/integrations')}>go</button>
}

function renderAt(url: string) {
  // No refetch on focus by default, as in the app (lib/query-client.ts).
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } } })
  const view = render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[url]}>
        <GetStartedStrip />
        <Where />
        <GoToIntegrations />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return { ...view, qc }
}

const ownServer: GetStartedStatus = {
  audience: 'admin', hidden: false, mcp_connected: false, assistant_ready: true, trial_ai_credit: false, has_project: false,
  steps: [
    { id: 'ai', state: 'done', detail: 'claude' },
    { id: 'store', state: 'todo' },
    { id: 'integrations', state: 'todo' },
  ],
}

beforeEach(() => {
  vi.clearAllMocks()
  endTrip()
  api.getGetStarted.mockResolvedValue(ownServer)
})

describe('GetStartedStrip', () => {
  it('names the step, marks the Store connect button, and goes back to setup', async () => {
    startTrip('store')
    renderAt('/integrations-store')
    expect(await screen.findByTestId('get-started-strip')).toHaveTextContent('Get started · Step 2 of 3: connect to the Store')
    await waitFor(() => expect(guide.runGuide).toHaveBeenCalledTimes(1))
    expect(guide.runGuide.mock.calls[0][0]).toEqual([expect.objectContaining({ anchor: 'store.connect' })])

    await userEvent.click(screen.getByText('Back to setup'))
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/get-started$/)
    expect(currentTrip()).toBeNull()
    expect(screen.queryByTestId('get-started-strip')).toBeNull()
  })

  it('marks the integrations list, where Add and the keys are, for the install step', async () => {
    startTrip('integrations')
    renderAt('/integrations')
    expect(await screen.findByTestId('get-started-strip')).toHaveTextContent('Step 3 of 3: install integrations')
    await waitFor(() => expect(guide.runGuide).toHaveBeenCalledTimes(1))
    expect(guide.runGuide.mock.calls[0][0]).toEqual([expect.objectContaining({ anchor: 'integrations.list' })])
  })

  it('has no Done on the MCP trip, and leaves once the person comes back with an AI tool connected', async () => {
    api.getGetStarted.mockResolvedValue({ ...ownServer, audience: 'manager', steps: [{ id: 'mcp', state: 'todo' }] })
    startTrip('mcp')
    renderAt('/mcp-settings')
    const strip = await screen.findByTestId('get-started-strip')
    expect(strip).toHaveTextContent('Step 1 of 1: connect MCP')
    expect(within(strip).getAllByRole('button').map(b => b.textContent)).toEqual(['Back to setup'])
    api.getGetStarted.mockResolvedValue({ ...ownServer, audience: 'manager', mcp_connected: true, steps: [{ id: 'mcp', state: 'done' }] })
    window.dispatchEvent(new Event('focus'))
    await waitFor(() => expect(screen.queryByTestId('get-started-strip')).toBeNull())
    expect(currentTrip()).toBeNull()
  })

  it('asks again when the person comes back to the Get started page, for the card there', async () => {
    const { qc } = renderAt('/get-started')
    await waitFor(() => expect(qc.getQueryData(queryKeys.getStarted)).toMatchObject({ mcp_connected: false }))
    api.getGetStarted.mockResolvedValue({ ...ownServer, mcp_connected: true })
    window.dispatchEvent(new Event('focus'))
    await waitFor(() => expect(qc.getQueryData(queryKeys.getStarted)).toMatchObject({ mcp_connected: true }))
  })

  it('ends an admin’s MCP trip once connected, with the AI step still to do', async () => {
    api.getGetStarted.mockResolvedValue({ ...ownServer, mcp_connected: true, steps: [{ id: 'ai', state: 'todo' }] })
    startTrip('mcp')
    renderAt('/mcp-settings')
    expect(await screen.findByTestId('get-started-strip')).toHaveTextContent('Step 1 of 1: set up the AI assistant')
    expect(currentTrip()).toBeNull()
    expect(guide.runGuide).not.toHaveBeenCalled()
  })

  it('shows the open step on any page without a trip, and goes back to setup', async () => {
    renderAt('/projects')
    expect(await screen.findByTestId('get-started-strip')).toHaveTextContent('Get started · Step 2 of 3: connect to the Store')
    expect(screen.queryByText('Done')).toBeNull()
    expect(guide.runGuide).not.toHaveBeenCalled()
    await userEvent.click(screen.getByText('Back to setup'))
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/get-started$/)
  })

  it('stays for a person who hid the page, and has no Hide of its own', async () => {
    api.getGetStarted.mockResolvedValue({ ...ownServer, hidden: true })
    renderAt('/projects')
    expect(await screen.findByTestId('get-started-strip')).toHaveTextContent('Step 2 of 3: connect to the Store')
    expect(screen.queryByText('Hide')).toBeNull()
  })

  it('shows nothing once every step is done', async () => {
    api.getGetStarted.mockResolvedValueOnce({ ...ownServer, steps: ownServer.steps.map(st => ({ ...st, state: 'done' as const })) })
    const done = renderAt('/projects')
    await waitFor(() => expect(done.qc.getQueryState(queryKeys.getStarted)?.status).toBe('success'))
    expect(screen.queryByTestId('get-started-strip')).toBeNull()
  })

  it('asks again on a new page, so a step done there ticks', async () => {
    renderAt('/projects')
    expect(await screen.findByTestId('get-started-strip')).toHaveTextContent('Step 2 of 3')
    api.getGetStarted.mockResolvedValue({ ...ownServer, steps: [ownServer.steps[0], { id: 'store', state: 'done' }, ...ownServer.steps.slice(2)] })
    await userEvent.click(screen.getByText('go'))
    await waitFor(() => expect(screen.getByTestId('get-started-strip')).toHaveTextContent('Step 3 of 3: install integrations'))
  })

  it('ends a trip whose step is done, and names the open step on the next page', async () => {
    api.getGetStarted.mockResolvedValue({ ...ownServer, steps: [ownServer.steps[0], { id: 'store', state: 'done' }, ...ownServer.steps.slice(2)] })
    startTrip('store')
    renderAt('/projects')
    expect(await screen.findByTestId('get-started-strip')).toHaveTextContent('Step 3 of 3: install integrations')
    expect(currentTrip()).toBeNull()
  })

  it('ends the trip on the Get started page and shows nothing there', async () => {
    startTrip('integrations')
    renderAt('/get-started')
    await waitFor(() => expect(currentTrip()).toBeNull())
    expect(screen.queryByTestId('get-started-strip')).toBeNull()
    expect(guide.runGuide).not.toHaveBeenCalled()
  })
})
