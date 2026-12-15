// The Get started card shows the steps the server gives, one open at a time,
// done steps with a tick and their words, and each step's own buttons.
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, useLocation } from 'react-router-dom'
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
const setTrialAICredit = vi.hoisted(() => vi.fn())
vi.mock('@/api/trial-ai-credit', async importOriginal => ({ ...(await importOriginal<object>()), setTrialAICredit }))
const openChatWithPrompt = vi.hoisted(() => vi.fn())
vi.mock('@/lib/chat-bus', () => ({ openChatWithPrompt }))

import { GetStartedCard } from './GetStartedCard'
import { currentTrip, endTrip } from '@/lib/get-started'
import { queryKeys } from '@/lib/query-keys'

function Where() {
  const loc = useLocation()
  return <p data-testid="where">{loc.pathname + loc.search}</p>
}

function renderCard() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const view = render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={['/get-started']}>
        <GetStartedCard />
        <Where />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return { ...view, qc }
}

const admin = (over: Partial<GetStartedStatus> = {}): GetStartedStatus => ({
  audience: 'admin',
  hidden: false,
  mcp_connected: false,
  assistant_ready: false,
  trial_ai_credit: false,
  has_project: false,
  steps: [
    { id: 'ai', state: 'todo' },
    { id: 'store', state: 'todo' },
    { id: 'integrations', state: 'todo' },
  ],
  ...over,
})

beforeEach(() => {
  vi.clearAllMocks()
  getMe.mockResolvedValue({ id: 1, role: 'owner', tenant_kind: 'customer' })
  endTrip()
})

describe('GetStartedCard', () => {
  it('opens the AI step first, with an own key and MCP, no Skip, and no trial where none is offered', async () => {
    api.getGetStarted.mockResolvedValue(admin())
    renderCard()
    const card = await screen.findByTestId('get-started')
    expect(within(card).getByTestId('get-started-progress')).toHaveTextContent('Step 1 of 3')
    expect(screen.getByTestId('get-started-own-key')).toHaveTextContent('Claude, OpenAI, Gemini, Azure or Langdock.')
    expect(screen.queryByTestId('get-started-trial')).toBeNull()
    expect(screen.getByTestId('get-started-mcp')).toBeInTheDocument()
    expect(screen.queryByTestId('get-started-skip-ai')).toBeNull()
    // Only the open step shows its buttons.
    expect(screen.queryByTestId('get-started-store-connect')).toBeNull()

    await userEvent.click(screen.getByTestId('get-started-add-key'))
    expect(screen.getByTestId('where')).toHaveTextContent('/integrations?type=assistant')
    expect(currentTrip()).toBe('ai-key')
  })

  it('offers only Set up MCP while nothing is connected, and no way to say it is', async () => {
    api.getGetStarted.mockResolvedValue(admin())
    renderCard()
    const row = within(await screen.findByTestId('get-started-mcp'))
    expect(row.queryByText('Connected')).toBeNull()
    expect(row.getAllByRole('button').map(b => b.textContent)).toEqual(['Set up MCP'])
  })

  it('keeps the AI step open with MCP connected: only a key or the credit finishes it', async () => {
    api.getGetStarted.mockResolvedValue(admin({ mcp_connected: true }))
    renderCard()
    expect(await screen.findByTestId('get-started-ai-needed')).toHaveTextContent('The next steps open once the assistant has a key or the trial AI credit.')
    expect(within(screen.getByTestId('get-started-mcp')).getByText('Connected')).toBeInTheDocument()
    expect(screen.getByTestId('get-started-progress')).toHaveTextContent('Step 1 of 3')
    expect(screen.getByTestId('get-started-add-key')).toBeInTheDocument()
  })

  it('shows the trial AI credit only where the server offers it', async () => {
    api.getGetStarted.mockResolvedValue(admin({ trial_ai_credit: true }))
    renderCard()
    const trial = await screen.findByTestId('get-started-trial')
    expect(trial).toHaveTextContent('Use the US$10 trial AI credit')
    expect(trial).toHaveTextContent('Trial only')
  })

  it('turns the trial AI credit on, and names a limit other than US$10', async () => {
    api.getGetStarted.mockResolvedValue(admin({ trial_ai_credit: true, trial_ai_credit_cents: 2000 }))
    setTrialAICredit.mockResolvedValue({ offered: true, on: true, limit_cents: 2000, spent_cents: 0 })
    renderCard()
    const trial = await screen.findByTestId('get-started-trial')
    expect(trial).toHaveTextContent('Use the US$20 trial AI credit')
    api.getGetStarted.mockResolvedValue(admin({ trial_ai_credit: true, trial_ai_credit_cents: 2000, assistant_ready: true, steps: [
      { id: 'ai', state: 'done', detail: 'trial_ai_credit' }, { id: 'store', state: 'todo' }, { id: 'integrations', state: 'todo' },
    ] }))
    await userEvent.click(within(trial).getByTestId('get-started-trial-on'))
    expect(setTrialAICredit).toHaveBeenCalledWith(true, expect.anything())
    await waitFor(() => expect(screen.getByTestId('get-started-step-ai')).toHaveTextContent('Set up the AI assistant · Trial AI credit'))
  })

  it('shows a done step with its words and opens the next one; Skip there is remembered by the server', async () => {
    api.getGetStarted.mockResolvedValue(admin({ steps: [
      { id: 'ai', state: 'done', detail: 'claude' }, { id: 'store', state: 'todo' }, { id: 'integrations', state: 'todo' },
    ] }))
    api.skipGetStartedStep.mockResolvedValue(admin({ steps: [
      { id: 'ai', state: 'done', detail: 'claude' }, { id: 'store', state: 'skipped' }, { id: 'integrations', state: 'todo' },
    ] }))
    renderCard()
    expect(await screen.findByTestId('get-started-step-ai')).toHaveTextContent('Set up the AI assistant · Your Claude key')
    expect(screen.getByTestId('get-started-step-store')).toHaveTextContent('If you skip, integrations from the Store do not work until you connect.')
    await userEvent.click(screen.getByTestId('get-started-skip-store'))
    expect(api.skipGetStartedStep).toHaveBeenCalledWith('store', expect.anything())
    expect(await screen.findByTestId('get-started-open-integrations')).toBeInTheDocument()
    expect(screen.getByTestId('get-started-step-store')).toHaveTextContent('Connect to the Store · Skipped')
  })

  it('says how to start the first project once every step is finished, and asking puts the guide away', async () => {
    const done = { assistant_ready: true, steps: [{ id: 'ai' as const, state: 'done' as const, detail: 'claude' }, { id: 'integrations' as const, state: 'skipped' as const }] }
    api.getGetStarted.mockResolvedValue(admin(done))
    api.setGetStartedHidden.mockResolvedValue(admin({ ...done, hidden: true }))
    renderCard()
    expect(await screen.findByTestId('get-started-progress')).toHaveTextContent('Done')
    expect(screen.getByTestId('get-started-prompt')).toHaveTextContent('What do I need to create my first project?')
    expect(screen.queryByTestId('get-started-hide')).toBeNull()
    await userEvent.click(screen.getByTestId('get-started-ask'))
    expect(openChatWithPrompt).toHaveBeenCalledWith('What do I need to create my first project?')
    expect(api.setGetStartedHidden).toHaveBeenCalledWith(true, expect.anything())
    await waitFor(() => expect(screen.queryByTestId('get-started')).toBeNull())
  })

  it.each([
    ['the organization has a project', { has_project: true }],
    ['the assistant does not work', { assistant_ready: false }],
    ['the person put the guide away', { hidden: true }],
  ])('is not there with every step finished when %s', async (_, over) => {
    api.getGetStarted.mockResolvedValue(admin({ assistant_ready: true, steps: [{ id: 'ai', state: 'done', detail: 'claude' }, { id: 'integrations', state: 'done' }], ...over }))
    const { qc } = renderCard()
    await waitFor(() => expect(qc.getQueryState(queryKeys.getStarted)?.status).toBe('success'))
    expect(screen.queryByTestId('get-started')).toBeNull()
  })

  it('gives a project manager Connect MCP with a skip, and says the assistant waits for an admin', async () => {
    getMe.mockResolvedValue({ id: 1, role: 'project_manager', tenant_kind: 'customer' })
    api.getGetStarted.mockResolvedValue({ ...admin(), audience: 'manager', steps: [{ id: 'mcp', state: 'todo' }] })
    api.skipGetStartedMCP.mockResolvedValue({ ...admin(), audience: 'manager', steps: [{ id: 'mcp', state: 'skipped' }] })
    renderCard()
    expect(await screen.findByTestId('get-started-progress')).toHaveTextContent('Step 1 of 1')
    expect(screen.getByTestId('get-started-waiting')).toHaveTextContent('The AI assistant waits for an admin to add an AI key.')
    expect(screen.queryByTestId('get-started-own-key')).toBeNull()
    await userEvent.click(screen.getByTestId('get-started-skip-mcp'))
    await waitFor(() => expect(screen.queryByTestId('get-started')).toBeNull())
  })

  it('goes to Projects on Hide', async () => {
    api.getGetStarted.mockResolvedValue(admin())
    api.setGetStartedHidden.mockResolvedValue(admin({ hidden: true }))
    renderCard()
    await userEvent.click(await screen.findByTestId('get-started-hide'))
    expect(api.setGetStartedHidden).toHaveBeenCalledWith(true, expect.anything())
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent(/^\/projects$/))
  })

  it.each([
    ['a linguist', { id: 1, role: 'linguist', tenant_kind: 'customer' }],
    ['a customer', { id: 1, role: 'customer', tenant_kind: 'customer' }],
    ['a vendor organization', { id: 1, role: 'owner', tenant_kind: 'vendor' }],
    ['the demo', { id: 1, role: 'owner', tenant_kind: 'demo', demo: true }],
  ])('asks nothing for %s', async (_, me) => {
    getMe.mockResolvedValue(me)
    const { qc } = renderCard()
    await waitFor(() => expect(qc.getQueryState(queryKeys.auth.me)?.status).toBe('success'))
    expect(api.getGetStarted).not.toHaveBeenCalled()
    expect(screen.queryByTestId('get-started')).toBeNull()
  })
})
