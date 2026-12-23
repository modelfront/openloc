// The Start strip on every page but its own: the open step, or the
// step whose trip brought the person here, with the control to use marked.
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, useLocation, useNavigate } from 'react-router-dom'
import type { GetStartedStatus } from '@/api/get-started'

const getMe = vi.hoisted(() => vi.fn())
vi.mock('@/api', () => ({ getMe }))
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
  audience: 'admin', hidden: false, mcp_connected: false, assistant_ready: true, trial_ai_credit: false, translation_ready: false, translation_skipped: true, ai_review: true, has_project: false,
  steps: [
    { id: 'ai', state: 'done', detail: 'claude' },
    { id: 'store', state: 'todo' },
    { id: 'integrations', state: 'todo' },
  ],
}

beforeEach(() => {
  vi.clearAllMocks()
  endTrip()
  getMe.mockResolvedValue({ id: 1, role: 'owner', tenant_kind: 'customer' })
  api.getGetStarted.mockResolvedValue(ownServer)
})

describe('GetStartedStrip', () => {
  it('names the step, marks the Store connect button, and goes back to setup', async () => {
    startTrip('store')
    renderAt('/integrations-store')
    expect(await screen.findByTestId('get-started-strip')).toHaveTextContent('Want to start using OpenLoc for real? Your next step: connect to the Store')
    await waitFor(() => expect(guide.runGuide).toHaveBeenCalledTimes(1))
    expect(guide.runGuide.mock.calls[0][0]).toEqual([expect.objectContaining({ anchor: 'store.connect' })])

    await userEvent.click(screen.getByRole('button', { name: 'Start' }))
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/start$/)
    expect(currentTrip()).toBeNull()
    expect(screen.queryByTestId('get-started-strip')).toBeNull()
  })

  it('keeps the trip for the translation key until translation is decided, and ends the one for the assistant key', async () => {
    const undecided = { ...ownServer, translation_skipped: false }
    api.getGetStarted.mockResolvedValue(undecided)
    startTrip('ai-key')
    const { unmount } = renderAt('/integrations?type=assistant')
    expect(await screen.findByTestId('get-started-strip')).toHaveTextContent('Your next step: set up AI')
    expect(currentTrip()).toBeNull()
    unmount()

    startTrip('translation-key')
    const { qc } = renderAt('/integrations?type=qe')
    await waitFor(() => expect(guide.runGuide).toHaveBeenCalledTimes(1))
    expect(currentTrip()).toBe('translation-key')
    qc.setQueryData(queryKeys.getStarted, { ...undecided, translation_provider: 'claude' })
    await waitFor(() => expect(screen.getByTestId('get-started-strip')).toHaveTextContent('Your next step: connect to the Store'))
    expect(currentTrip()).toBeNull()
  })

  it('shows nothing in a test organization, and still marks the control of a trip', async () => {
    getMe.mockResolvedValue({ id: 1, role: 'owner', tenant_kind: 'customer', test_of: 1 })
    startTrip('store')
    renderAt('/integrations-store')
    await waitFor(() => expect(guide.runGuide).toHaveBeenCalledTimes(1))
    expect(screen.queryByTestId('get-started-strip')).toBeNull()
  })

  it('marks the button that adds a member for the invite step', async () => {
    api.getGetStarted.mockResolvedValue({ ...ownServer, has_project: true, steps: [{ id: 'project', state: 'done' }, { id: 'invite', state: 'todo' }] })
    startTrip('invite')
    renderAt('/org/people/team')
    expect(await screen.findByTestId('get-started-strip')).toHaveTextContent('Your next step: invite your team members')
    await waitFor(() => expect(guide.runGuide).toHaveBeenCalledTimes(1))
    expect(guide.runGuide.mock.calls[0][0]).toEqual([expect.objectContaining({ anchor: 'org.invite' })])
  })

  it('marks the integrations list, where Add and the keys are, for the install step', async () => {
    startTrip('integrations')
    renderAt('/integrations')
    expect(await screen.findByTestId('get-started-strip')).toHaveTextContent('Your next step: install integrations')
    await waitFor(() => expect(guide.runGuide).toHaveBeenCalledTimes(1))
    expect(guide.runGuide.mock.calls[0][0]).toEqual([expect.objectContaining({ anchor: 'integrations.list' })])
  })

  it('has no Done on the MCP trip, and leaves once the person comes back with an AI tool connected', async () => {
    api.getGetStarted.mockResolvedValue({ ...ownServer, audience: 'manager', steps: [{ id: 'mcp', state: 'todo' }] })
    startTrip('mcp')
    renderAt('/mcp-settings')
    const strip = await screen.findByTestId('get-started-strip')
    expect(strip).toHaveTextContent('Your next step: connect MCP')
    expect(within(strip).getAllByRole('button').map(b => b.textContent)).toEqual(['Start'])
    api.getGetStarted.mockResolvedValue({ ...ownServer, audience: 'manager', mcp_connected: true, steps: [{ id: 'mcp', state: 'done' }] })
    window.dispatchEvent(new Event('focus'))
    await waitFor(() => expect(screen.queryByTestId('get-started-strip')).toBeNull())
    expect(currentTrip()).toBeNull()
  })

  it('asks again when the person comes back to the Start page, for the card there', async () => {
    const { qc } = renderAt('/start')
    await waitFor(() => expect(qc.getQueryData(queryKeys.getStarted)).toMatchObject({ mcp_connected: false }))
    api.getGetStarted.mockResolvedValue({ ...ownServer, mcp_connected: true })
    window.dispatchEvent(new Event('focus'))
    await waitFor(() => expect(qc.getQueryData(queryKeys.getStarted)).toMatchObject({ mcp_connected: true }))
  })

  it('ends an admin’s MCP trip once connected, and names the step that is left', async () => {
    api.getGetStarted.mockResolvedValue({ ...ownServer, mcp_connected: true, steps: [{ id: 'ai', state: 'done', detail: 'claude' }, { id: 'mcp', state: 'done' }, { id: 'integrations', state: 'todo' }] })
    startTrip('mcp')
    renderAt('/mcp-settings')
    expect(await screen.findByTestId('get-started-strip')).toHaveTextContent('Your next step: install integrations')
    expect(currentTrip()).toBeNull()
    expect(guide.runGuide).not.toHaveBeenCalled()
  })

  it('shows the open step on any page without a trip, and goes back to setup', async () => {
    renderAt('/projects')
    expect(await screen.findByTestId('get-started-strip')).toHaveTextContent('Want to start using OpenLoc for real? Your next step: connect to the Store')
    expect(screen.queryByText('Done')).toBeNull()
    expect(guide.runGuide).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole('button', { name: 'Start' }))
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/start$/)
  })

  it('stays for a person who hid the page, and has no Hide of its own', async () => {
    api.getGetStarted.mockResolvedValue({ ...ownServer, hidden: true })
    renderAt('/projects')
    expect(await screen.findByTestId('get-started-strip')).toHaveTextContent('Your next step: connect to the Store')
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
    expect(await screen.findByTestId('get-started-strip')).toHaveTextContent('Your next step: connect to the Store')
    api.getGetStarted.mockResolvedValue({ ...ownServer, steps: [ownServer.steps[0], { id: 'store', state: 'done' }, ...ownServer.steps.slice(2)] })
    await userEvent.click(screen.getByText('go'))
    await waitFor(() => expect(screen.getByTestId('get-started-strip')).toHaveTextContent('Your next step: install integrations'))
  })

  it('ends a trip whose step is done, and names the open step on the next page', async () => {
    api.getGetStarted.mockResolvedValue({ ...ownServer, steps: [ownServer.steps[0], { id: 'store', state: 'done' }, ...ownServer.steps.slice(2)] })
    startTrip('store')
    renderAt('/projects')
    expect(await screen.findByTestId('get-started-strip')).toHaveTextContent('Your next step: install integrations')
    expect(currentTrip()).toBeNull()
  })

  it('ends the trip on the Start page and shows nothing there', async () => {
    startTrip('integrations')
    renderAt('/start')
    await waitFor(() => expect(currentTrip()).toBeNull())
    expect(screen.queryByTestId('get-started-strip')).toBeNull()
    expect(guide.runGuide).not.toHaveBeenCalled()
  })
})
