// The Start card shows the steps the server gives, one open at a time,
// done steps with a tick and their words, and each step's own buttons.
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, useLocation } from 'react-router-dom'
import type { GetStartedStatus } from '@/api/get-started'

const getMe = vi.fn()
vi.mock('@/api', () => ({ getMe: () => getMe(), ApiError: class ApiError extends Error {} }))
const api = vi.hoisted(() => ({
  getGetStarted: vi.fn(),
  skipGetStartedStep: vi.fn(),
  skipGetStartedMCP: vi.fn(),
  setGetStartedHidden: vi.fn(),
  prepareFirstProject: vi.fn(),
}))
vi.mock('@/api/get-started', () => api)
const setTrialAICredit = vi.hoisted(() => vi.fn())
vi.mock('@/api/trial-ai-credit', async importOriginal => ({ ...(await importOriginal<object>()), setTrialAICredit }))
const openChatWithPrompt = vi.hoisted(() => vi.fn())
vi.mock('@/lib/chat-bus', () => ({ openChatWithPrompt }))

import { GetStartedCard } from './GetStartedCard'
import { useGetStarted } from '@/hooks/useGetStarted'
import { currentTrip, endTrip, hasGuide } from '@/lib/get-started'
import { queryKeys } from '@/lib/query-keys'

function Card() {
  const { data } = useGetStarted()
  return hasGuide(data) ? <GetStartedCard status={data} /> : null
}

function Where() {
  const loc = useLocation()
  return <p data-testid="where">{loc.pathname + loc.search}</p>
}

function renderCard() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const view = render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={['/start']}>
        <Card />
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
  trial_ai_credit: false, translation_ready: false, ai_review: true,
  has_project: false,
  steps: [
    { id: 'ai', state: 'todo' },
    { id: 'mcp', state: 'todo' },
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
  it('opens the AI step first, with an own key, no Skip, and no trial where none is offered', async () => {
    api.getGetStarted.mockResolvedValue(admin())
    renderCard()
    const card = await screen.findByTestId('get-started')
    expect(within(card).getByRole('heading', { name: 'Step 1 of 4' })).toBeInTheDocument()
    expect(screen.getByTestId('get-started-own-key')).toHaveTextContent('Claude, OpenAI, Gemini, Azure or Langdock.')
    expect(screen.queryByTestId('get-started-trial-assistant')).toBeNull()
    expect(screen.queryByTestId('get-started-trial-translation')).toBeNull()
    expect(screen.queryByTestId('get-started-mcp-setup')).toBeNull()
    expect(screen.getByTestId('get-started-step-mcp')).toHaveTextContent('Connect MCP · Optional')
    expect(screen.queryByTestId('get-started-skip-ai')).toBeNull()
    // Only the open step shows its buttons.
    expect(screen.queryByTestId('get-started-store-connect')).toBeNull()

    await userEvent.click(screen.getByTestId('get-started-add-key'))
    expect(screen.getByTestId('where')).toHaveTextContent('/integrations?type=assistant')
    expect(currentTrip()).toBe('ai-key')
  })

  it('opens Connect MCP second, with its icon, a skip that opens the next step, and no way to say it is connected', async () => {
    const at = (mcp: 'todo' | 'skipped') => admin({ translation_skipped: true, assistant_ready: true, steps: [
      { id: 'ai', state: 'done', detail: 'claude' }, { id: 'mcp', state: mcp }, { id: 'integrations', state: 'todo' },
    ] })
    api.getGetStarted.mockResolvedValue(at('todo'))
    api.skipGetStartedMCP.mockResolvedValue(at('skipped'))
    renderCard()
    const step = await screen.findByTestId('get-started-step-mcp')
    const row = within(step)
    expect(step).toHaveTextContent('You can also use OpenLoc from your own AI tools outside of OpenLoc.')
    expect(row.queryByText('Connected')).toBeNull()
    expect(row.getAllByRole('button').map(b => b.textContent)).toEqual(['Set up MCP', 'Skip for now'])
    expect(row.getByTestId('get-started-mcp-setup').querySelector('[data-icon="inline-start"] svg')).not.toBeNull()
    await userEvent.click(row.getByTestId('get-started-skip-mcp'))
    expect(await screen.findByTestId('get-started-open-integrations')).toBeInTheDocument()
    expect(screen.getByTestId('get-started-step-mcp')).toHaveTextContent('Connect MCP · Skipped')
  })

  it('keeps the AI step open with MCP connected: only a key or the credit finishes it', async () => {
    api.getGetStarted.mockResolvedValue(admin({ mcp_connected: true, steps: [{ id: 'ai', state: 'todo' }, { id: 'mcp', state: 'done' }, { id: 'integrations', state: 'todo' }] }))
    renderCard()
    expect(await screen.findByTestId('get-started-add-key')).toHaveClass('bg-primary')
    expect(screen.queryByTestId('get-started-ai-needed')).toBeNull()
    expect(screen.getByTestId('get-started-step-mcp')).toHaveTextContent('Connect MCPDone')
    expect(screen.getByTestId('get-started-add-key')).toBeInTheDocument()
  })

  it.each([
    ['assistant', 'get-started-own-key', 'get-started-add-key', 'Get $10 free credit', 'For the AI assistant in the chat here. AI translation has a free credit of its own.'],
    ['translation', 'get-started-translation-key', 'get-started-add-translation-key', 'Get $10 free credit for translation',
      'For AI translation in your projects: AI translates and checks your files. The AI assistant has a free credit of its own.'],
  ] as const)('offers the %s its own trial AI credit where the server offers it', async (use, option, add, title, what) => {
    api.getGetStarted.mockResolvedValue(admin({ trial_ai_credit: true, trial_ai_credit_cents: 1000, trial_ai_credit_translation_cents: 1000 }))
    renderCard()
    const trial = await screen.findByTestId(`get-started-trial-${use}`)
    expect(trial).toHaveTextContent('No key? $10 free credit')
    expect(screen.getByTestId(option)).toContainElement(trial)
    expect(screen.getByTestId(add).compareDocumentPosition(trial) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(screen.queryByTestId('get-started-trial-dialog')).toBeNull()
    await userEvent.click(within(trial).getByRole('button', { name: '$10 free credit' }))
    const dialog = within(await screen.findByTestId('get-started-trial-dialog'))
    expect(dialog.getByRole('heading', { name: title })).toBeInTheDocument()
    expect(dialog.getByText(/^We’re gifting you a free credit/)).toBeInTheDocument()
    expect(dialog.getByTestId('get-started-trial-for')).toHaveTextContent(what)
    expect(dialog.getByRole('button', { name: 'Accept' })).toBeEnabled()
    expect(dialog.queryByRole('switch')).toBeNull()
  })

  it.each([
    ['in the EU', { trial_ai_credit_area: 'eu', trial_ai_credit_privacy_url: 'https://store.example.com/hosted-privacy' },
      'Uses Amazon Bedrock to access Claude models running on Amazon Web Services in the European Union.',
      'No data leaves Amazon Web Services or the EU. No data is sent to Anthropic. No data is used for training.', 'https://store.example.com/hosted-privacy'],
    ['in the US', { trial_ai_credit_area: 'us' },
      'Uses Amazon Bedrock to access Claude models running on Amazon Web Services in the United States.',
      'No data leaves Amazon Web Services or the US. No data is sent to Anthropic. No data is used for training.', null],
    ['in another region', {},
      'Uses Amazon Bedrock to access Claude models running on Amazon Web Services.',
      'No data leaves Amazon Web Services. No data is sent to Anthropic. No data is used for training.', null],
  ] as [string, Partial<GetStartedStatus>, string, string, string | null][])('says where the credit runs %s, with the privacy policy the Store gives', async (_, over, runs, stays, privacy) => {
    api.getGetStarted.mockResolvedValue(admin({ trial_ai_credit: true, trial_ai_credit_cents: 1000, trial_ai_credit_translation_cents: 1000, ...over }))
    renderCard()
    await userEvent.click(within(await screen.findByTestId('get-started-trial-assistant')).getByRole('button', { name: '$10 free credit' }))
    const dialog = await screen.findByTestId('get-started-trial-dialog')
    // A link out says "(opens in a new tab)" to screen readers only.
    expect([...dialog.querySelectorAll('li')].map(li => li.textContent?.replace(' (opens in a new tab)', ''))).toEqual([
      'For the AI assistant in the chat here. AI translation has a free credit of its own.', runs, stays, 'Provided as-is, and may be turned off at any time.'])
    expect(within(dialog).getByRole('link', { name: /Amazon Bedrock/ })).toHaveAttribute('href', 'https://aws.amazon.com/bedrock/')
    expect(within(dialog).queryByRole('link', { name: /OpenLoc Privacy Policy/ })?.getAttribute('href') ?? null).toBe(privacy)
  })

  it('turns the assistant\'s trial AI credit on, which leaves the step open for translation, and names a limit other than US$10', async () => {
    api.getGetStarted.mockResolvedValue(admin({ trial_ai_credit: true, trial_ai_credit_cents: 2000, trial_ai_credit_translation_cents: 2000 }))
    setTrialAICredit.mockResolvedValue({ offered: true, assistant: { offered: true, limit_cents: 2000, on: true, spent_cents: 0 }, translation: { offered: true, limit_cents: 2000, on: false, spent_cents: 0 } })
    renderCard()
    const trial = await screen.findByTestId('get-started-trial-assistant')
    expect(trial).toHaveTextContent('No key? $20 free credit')
    api.getGetStarted.mockResolvedValue(admin({ trial_ai_credit: true, trial_ai_credit_cents: 2000, trial_ai_credit_translation_cents: 2000, trial_ai_credit_assistant_on: true, assistant_ready: true, steps: [
      { id: 'ai', state: 'done', detail: 'trial_ai_credit' }, { id: 'store', state: 'todo' }, { id: 'integrations', state: 'todo' },
    ] }))
    await userEvent.click(within(trial).getByRole('button'))
    await userEvent.click(await screen.findByTestId('get-started-trial-accept'))
    expect(setTrialAICredit).toHaveBeenCalledWith({ use: 'assistant', on: true }, expect.anything())
    await waitFor(() => expect(screen.queryByTestId('get-started-trial-dialog')).toBeNull())
    await waitFor(() => expect(screen.getByTestId('get-started-trial-assistant')).toHaveTextContent('You added $20 free credit. Manage'))
    // Translation is neither set up nor skipped: the step stays the one to do, with its own credit and skip.
    expect(screen.getByTestId('get-started-step-ai')).toHaveAttribute('data-state', 'todo')
    expect(screen.queryByTestId('get-started-store-connect')).toBeNull()
    expect(screen.getByTestId('get-started-trial-translation')).toHaveTextContent('No key? $20 free credit')
    expect(screen.getByTestId('get-started-skip-translation')).toBeInTheDocument()
  })

  it('turns the translation credit on alone: the assistant\'s stays off, and so does the step', async () => {
    api.getGetStarted.mockResolvedValue(admin({ trial_ai_credit: true, trial_ai_credit_cents: 1000, trial_ai_credit_translation_cents: 1000 }))
    setTrialAICredit.mockResolvedValue({ offered: true, assistant: { offered: true, limit_cents: 1000, on: false, spent_cents: 0 }, translation: { offered: true, limit_cents: 1000, on: true, spent_cents: 0 } })
    renderCard()
    await userEvent.click(within(await screen.findByTestId('get-started-trial-translation')).getByRole('button'))
    expect(await screen.findByTestId('get-started-trial-dialog')).toHaveAttribute('data-use', 'translation')
    // The server's answer after Accept: translation on, the step still to do.
    api.getGetStarted.mockResolvedValue(admin({ trial_ai_credit: true, trial_ai_credit_cents: 1000, trial_ai_credit_translation_cents: 1000, trial_ai_credit_translation_on: true, translation_ready: true }))
    await userEvent.click(screen.getByTestId('get-started-trial-accept'))
    expect(setTrialAICredit).toHaveBeenCalledWith({ use: 'translation', on: true }, expect.anything())
    await waitFor(() => expect(screen.queryByTestId('get-started-trial-dialog')).toBeNull())
    await waitFor(() => expect(screen.getByTestId('get-started-trial-translation')).toHaveTextContent('You added $10 free credit. Manage'))
    expect(screen.getByTestId('get-started-step-ai')).toHaveAttribute('data-state', 'todo')
    expect(screen.getByTestId('get-started-trial-assistant')).toHaveTextContent('No key? $10 free credit')
    expect(screen.getByTestId('get-started-add-key')).toHaveClass('bg-primary')
  })

  it('names each credit\'s own limit, and offers no translation credit the Store gives none', async () => {
    api.getGetStarted.mockResolvedValue(admin({ trial_ai_credit: true, trial_ai_credit_cents: 1000, trial_ai_credit_translation_cents: 2500 }))
    const { unmount } = renderCard()
    expect(await screen.findByTestId('get-started-trial-assistant')).toHaveTextContent('No key? $10 free credit')
    expect(screen.getByTestId('get-started-trial-translation')).toHaveTextContent('No key? $25 free credit')
    await userEvent.click(within(screen.getByTestId('get-started-trial-translation')).getByRole('button'))
    expect(await screen.findByRole('heading', { name: 'Get $25 free credit for translation' })).toBeInTheDocument()
    unmount()

    api.getGetStarted.mockResolvedValue(admin({ trial_ai_credit: true, trial_ai_credit_cents: 1000 }))
    renderCard()
    expect(await screen.findByTestId('get-started-trial-assistant')).toHaveTextContent('No key? $10 free credit')
    expect(screen.queryByTestId('get-started-trial-translation')).toBeNull()
    expect(screen.getByTestId('get-started-skip-translation')).toBeInTheDocument()
  })

  it.each([
    ['assistant', false, 'Your $10 free credit', 'The AI assistant runs on this credit, without a key of your own.'],
    ['translation', false, 'Your $10 free credit for translation', 'AI translates in your projects with this credit, without a key of your own.'],
    ['assistant', true, 'Your $10 free credit', 'This credit is used up. Add your own key to go on.'],
    ['translation', true, 'Your $10 free credit for translation', 'This credit is used up. Add your own key to go on.'],
  ] as const)('says what the %s credit does while it is on, used up: %s', async (use, usedUp, title, line) => {
    // Spent is rounded up to a cent: the server alone knows whether the limit is reached.
    api.getGetStarted.mockResolvedValue(admin({ trial_ai_credit: true, trial_ai_credit_cents: 1000, trial_ai_credit_translation_cents: 1000,
      [`trial_ai_credit_${use}_on`]: true, [`trial_ai_credit_${use}_spent_cents`]: 1000, [`trial_ai_credit_${use}_used_up`]: usedUp }))
    renderCard()
    const credit = await screen.findByTestId(`get-started-trial-${use}`)
    expect(credit).toHaveTextContent(usedUp ? '$10 free credit used up. Manage' : 'You added $10 free credit. Manage')
    await userEvent.click(within(credit).getByRole('button', { name: 'Manage' }))
    const dialog = within(await screen.findByTestId('get-started-trial-dialog'))
    expect(dialog.getByRole('heading', { name: title })).toBeInTheDocument()
    expect(dialog.getByText(line)).toBeInTheDocument()
    expect(dialog.queryByText(/gifting/)).toBeNull()
  })

  it('keeps the credit\'s dialog open when turning it on fails', async () => {
    api.getGetStarted.mockResolvedValue(admin({ trial_ai_credit: true, trial_ai_credit_cents: 1000, trial_ai_credit_translation_cents: 1000 }))
    setTrialAICredit.mockRejectedValue(new Error('failed'))
    renderCard()
    await userEvent.click(within(await screen.findByTestId('get-started-trial-assistant')).getByRole('button'))
    await userEvent.click(await screen.findByTestId('get-started-trial-accept'))
    await waitFor(() => expect(setTrialAICredit).toHaveBeenCalledWith({ use: 'assistant', on: true }, expect.anything()))
    await waitFor(() => expect(screen.getByTestId('get-started-trial-accept')).toBeEnabled())
    // Gone as soon as the dialog closes; its popup stays mounted while it fades out.
    expect(screen.getByTestId('get-started-trial-dialog')).toHaveAttribute('data-open')
  })

  it('says what is left of a credit in its dialog, and closes it with Turn off', async () => {
    api.getGetStarted.mockResolvedValue(admin({ trial_ai_credit: true, trial_ai_credit_cents: 1000, trial_ai_credit_translation_cents: 1000, trial_ai_credit_assistant_on: true, trial_ai_credit_assistant_spent_cents: 640, assistant_ready: true, steps: [
      { id: 'ai', state: 'done', detail: 'trial_ai_credit' }, { id: 'mcp', state: 'todo' },
    ] }))
    renderCard()
    await userEvent.click(within(await screen.findByTestId('get-started-trial-assistant')).getByRole('button', { name: 'Manage' }))
    expect(await screen.findByTestId('get-started-trial-left')).toHaveTextContent('$3.60 of $10 left')
    expect(screen.queryByTestId('get-started-trial-accept')).toBeNull()
    setTrialAICredit.mockResolvedValue({ offered: true, assistant: { offered: true, limit_cents: 1000, on: false, spent_cents: 640 }, translation: { offered: true, limit_cents: 1000, on: false, spent_cents: 0 } })
    await userEvent.click(screen.getByRole('button', { name: 'Turn off' }))
    expect(setTrialAICredit).toHaveBeenCalledWith({ use: 'assistant', on: false }, expect.anything())
    await waitFor(() => expect(screen.queryByTestId('get-started-trial-dialog')).toBeNull())
  })

  it('keeps the trial AI credit on offer beside an own key, until it is on', async () => {
    const withKey = admin({ trial_ai_credit: true, trial_ai_credit_cents: 1000, trial_ai_credit_translation_cents: 1000, assistant_ready: true, steps: [
      { id: 'ai', state: 'done', detail: 'gemini' }, { id: 'store', state: 'todo' }, { id: 'integrations', state: 'todo' },
    ] })
    api.getGetStarted.mockResolvedValue(withKey)
    setTrialAICredit.mockResolvedValue({ offered: true, assistant: { offered: true, limit_cents: 1000, on: false, spent_cents: 0 }, translation: { offered: true, limit_cents: 1000, on: true, spent_cents: 0 } })
    renderCard()
    const step = within(await screen.findByTestId('get-started-step-ai'))
    expect(step.getByTestId('get-started-trial-assistant')).toHaveTextContent(/^\$10 free credit$/)

    api.getGetStarted.mockResolvedValue({ ...withKey, trial_ai_credit_translation_on: true })
    await userEvent.click(within(step.getByTestId('get-started-trial-translation')).getByRole('button'))
    await userEvent.click(await screen.findByTestId('get-started-trial-accept'))
    await waitFor(() => expect(screen.queryByTestId('get-started-trial-dialog')).toBeNull())
    // Nothing is left to choose: the step closes, and says the credit is on inside.
    await waitFor(() => expect(step.queryByTestId('get-started-trial-translation')).toBeNull())
    await userEvent.click(screen.getByTestId('get-started-toggle-ai'))
    expect(step.getByTestId('get-started-trial-translation')).toHaveTextContent('You added $10 free credit. Manage')
    expect(step.getByTestId('get-started-trial-assistant')).toHaveTextContent(/^\$10 free credit$/)
  })

  it('asks for a yes of its own before translation runs on the credit beside the assistant\'s', async () => {
    api.getGetStarted.mockResolvedValue(admin({ trial_ai_credit: true, trial_ai_credit_cents: 1000, trial_ai_credit_translation_cents: 1000, trial_ai_credit_assistant_on: true, assistant_ready: true, steps: [
      { id: 'ai', state: 'done', detail: 'trial_ai_credit' }, { id: 'integrations', state: 'todo' },
    ] }))
    setTrialAICredit.mockResolvedValue({ offered: true, assistant: { offered: true, limit_cents: 1000, on: true, spent_cents: 0 }, translation: { offered: true, limit_cents: 1000, on: true, spent_cents: 0 } })
    renderCard()
    expect(await screen.findByTestId('get-started-trial-assistant')).toHaveTextContent('You added $10 free credit. Manage')
    const trial = screen.getByTestId('get-started-trial-translation')
    expect(trial).toHaveTextContent('No key? $10 free credit')
    await userEvent.click(within(trial).getByRole('button'))
    await userEvent.click(await screen.findByTestId('get-started-trial-accept'))
    expect(setTrialAICredit).toHaveBeenCalledWith({ use: 'translation', on: true }, expect.anything())
  })

  it('says that the provider rejected the assistant key, and keeps its button, before and after the first project', async () => {
    const rejected = { assistant_key_rejected: true, steps: [{ id: 'ai' as const, state: 'todo' as const }, { id: 'mcp' as const, state: 'todo' as const }] }
    const off = 'The AI assistant is off: the provider rejected its key. Check it on Integrations.'
    api.getGetStarted.mockResolvedValue(admin(rejected))
    const { unmount } = renderCard()
    expect(await screen.findByTestId('get-started-ai-notice')).toHaveTextContent(off)
    expect(screen.getByTestId('get-started-own-key')).toHaveTextContent('Manage keys')
    expect(within(screen.getByTestId('get-started-own-key')).queryByText('Done')).toBeNull()
    expect(screen.queryByTestId('get-started-ai-needed')).toBeNull()
    unmount()

    api.getGetStarted.mockResolvedValue(admin({ ...rejected, has_project: true, steps: [{ id: 'ai', state: 'done', detail: 'claude' }, { id: 'invite', state: 'todo' }] }))
    renderCard()
    expect(await screen.findByTestId('get-started-ai-notice')).toHaveTextContent(off)
    await userEvent.click(screen.getByTestId('get-started-add-key'))
    expect(screen.getByTestId('where')).toHaveTextContent('/integrations')
  })

  it('names the credit as what the assistant can run on beside a rejected key', async () => {
    api.getGetStarted.mockResolvedValue(admin({ assistant_ready: true, assistant_key_rejected: true, trial_ai_credit: true, trial_ai_credit_cents: 1000, trial_ai_credit_translation_cents: 1000, trial_ai_credit_assistant_on: true, steps: [
      { id: 'ai', state: 'done', detail: 'trial_ai_credit' }, { id: 'integrations', state: 'todo' },
    ] }))
    renderCard()
    expect(await screen.findByTestId('get-started-ai-notice')).toHaveTextContent('The provider rejected your assistant key. Until you fix it, choose the trial AI credit in the chat.')
  })

  it('says what an Azure key still needs before AI can translate', async () => {
    api.getGetStarted.mockResolvedValue(admin({ assistant_ready: true, translation_provider: 'azure', steps: [
      { id: 'ai', state: 'done', detail: 'azure' }, { id: 'integrations', state: 'todo' },
    ] }))
    renderCard()
    expect(await screen.findByTestId('get-started-ai-notice')).toHaveTextContent('AI cannot translate yet: list a deployment for your Azure key on Integrations.')
  })

  it.each([
    ['a key its provider rejected', { translation_provider: 'claude', translation_key_rejected: true }],
    ['an Azure key with no deployment', { translation_provider: 'azure' }],
    ['a used-up credit', { trial_ai_credit: true, trial_ai_credit_translation_cents: 1000, trial_ai_credit_translation_on: true, trial_ai_credit_translation_used_up: true }],
  ] as [string, Partial<GetStartedStatus>][])('does not tick translation for %s', async (_, over) => {
    api.getGetStarted.mockResolvedValue(admin({ assistant_ready: true, steps: [{ id: 'ai', state: 'done', detail: 'openai' }, { id: 'mcp', state: 'todo' }], ...over }))
    renderCard()
    expect(within(await screen.findByTestId('get-started-translation-key')).queryByText('Done')).toBeNull()
    expect(within(screen.getByTestId('get-started-own-key')).getByText('Done')).toBeInTheDocument()
  })

  it('says that the provider rejected the translation key', async () => {
    api.getGetStarted.mockResolvedValue(admin({ assistant_ready: true, translation_provider: 'claude', translation_key_rejected: true, steps: [
      { id: 'ai', state: 'done', detail: 'openai' }, { id: 'integrations', state: 'todo' },
    ] }))
    renderCard()
    expect(await screen.findByTestId('get-started-ai-notice')).toHaveTextContent('AI cannot translate: the provider rejected your key. Check it on Integrations.')
  })

  it.each([
    ['azure', undefined, 'AI translates on the trial AI credit until your own key takes over. An Azure key needs a deployment, listed on Integrations.'],
    ['claude', true, 'AI translates on the trial AI credit until your own key takes over. The provider rejected your key: check it on Integrations.'],
    ['claude', undefined, 'AI translates on the trial AI credit until your own key takes over.'],
  ])('says that projects still run on the credit beside an own %s key (rejected: %s)', async (translation_provider, translation_key_rejected, text) => {
    api.getGetStarted.mockResolvedValue(admin({
      assistant_ready: true, translation_ready: true, translation_on_credit: true, translation_provider, translation_key_rejected,
      steps: [{ id: 'ai', state: 'done', detail: 'trial_ai_credit' }, { id: 'integrations', state: 'todo' }],
    }))
    renderCard()
    const line = (await screen.findByTestId('get-started-ai-notice')).lastElementChild
    expect(line?.textContent).toBe(text)
  })

  it('closes the step on the assistant\'s credit beside an own translation key', async () => {
    const own = { trial_ai_credit: true, trial_ai_credit_cents: 1000, trial_ai_credit_translation_cents: 1000, translation_ready: true, translation_provider: 'claude' } as const
    api.getGetStarted.mockResolvedValue(admin(own))
    const { unmount } = renderCard()
    const trial = await screen.findByTestId('get-started-trial-assistant')
    expect(trial).toHaveTextContent('No key? $10 free credit')
    expect(screen.getByTestId('get-started-trial-translation')).toHaveTextContent(/^\$10 free credit$/)
    await userEvent.click(within(trial).getByRole('button'))
    expect(within(await screen.findByTestId('get-started-trial-dialog')).getByRole('button', { name: 'Accept' })).toBeEnabled()
    unmount()

    api.getGetStarted.mockResolvedValue(admin({ ...own, trial_ai_credit_assistant_on: true, assistant_ready: true, steps: [
      { id: 'ai', state: 'done', detail: 'trial_ai_credit' }, { id: 'integrations', state: 'todo' },
    ] }))
    renderCard()
    expect(await screen.findByTestId('get-started-step-ai')).toHaveTextContent('Set up AIDone')
    expect(screen.queryByTestId('get-started-trial-assistant')).toBeNull()
  })

  it('shows a done step with its words and opens the next one; Skip there is remembered by the server', async () => {
    api.getGetStarted.mockResolvedValue(admin({ translation_skipped: true, steps: [
      { id: 'ai', state: 'done', detail: 'claude' }, { id: 'store', state: 'todo' }, { id: 'integrations', state: 'todo' },
    ] }))
    api.skipGetStartedStep.mockResolvedValue(admin({ translation_skipped: true, steps: [
      { id: 'ai', state: 'done', detail: 'claude' }, { id: 'store', state: 'skipped' }, { id: 'integrations', state: 'todo' },
    ] }))
    renderCard()
    expect(await screen.findByTestId('get-started-step-ai')).toHaveTextContent('Set up AIDone')
    expect(screen.getByTestId('get-started-step-store')).toHaveTextContent('If you skip, integrations from the Store do not work until you connect.')
    await userEvent.click(screen.getByTestId('get-started-skip-store'))
    expect(api.skipGetStartedStep).toHaveBeenCalledWith('store', expect.anything())
    expect(await screen.findByTestId('get-started-open-integrations')).toBeInTheDocument()
    expect(screen.getByTestId('get-started-step-store')).toHaveTextContent('Connect to the Store · Skipped')
  })

  it('adds a key for translation on its own trip, and ticks it while the assistant still has none', async () => {
    api.getGetStarted.mockResolvedValue(admin({ translation_ready: true, translation_provider: 'claude' }))
    renderCard()
    const option = within(await screen.findByTestId('get-started-translation-key'))
    expect(option.getByText('Done')).toBeInTheDocument()
    expect(within(screen.getByTestId('get-started-own-key')).queryByText('Done')).toBeNull()
    await userEvent.click(option.getByTestId('get-started-add-translation-key'))
    expect(screen.getByTestId('where')).toHaveTextContent('/integrations?type=qe')
    expect(currentTrip()).toBe('translation-key')
  })

  it('skips the key for translation, which closes the finished step', async () => {
    const ai = { assistant_ready: true, steps: [{ id: 'ai' as const, state: 'done' as const, detail: 'claude' }, { id: 'mcp' as const, state: 'todo' as const }] }
    api.getGetStarted.mockResolvedValue(admin(ai))
    api.skipGetStartedStep.mockResolvedValue(admin({ ...ai, translation_skipped: true }))
    renderCard()
    await userEvent.click(await screen.findByTestId('get-started-skip-translation'))
    expect(api.skipGetStartedStep).toHaveBeenCalledWith('translation', expect.anything())
    await waitFor(() => expect(screen.queryByTestId('get-started-translation-key')).toBeNull())
    expect(screen.getByTestId('get-started-step-ai')).toHaveAttribute('data-state', 'done')
  })

  it('keeps Set up AI the step to do until translation is decided, and opens the next step then', async () => {
    const steps: GetStartedStatus['steps'] = [{ id: 'ai', state: 'done', detail: 'claude' }, { id: 'mcp', state: 'todo' }]
    api.getGetStarted.mockResolvedValue(admin({ assistant_ready: true, steps }))
    const { unmount } = renderCard()
    const ai = await screen.findByTestId('get-started-step-ai')
    expect(ai).not.toHaveTextContent('Set up AIDone')
    expect(within(ai).getByText('1')).toHaveClass('bg-primary')
    expect(screen.queryByTestId('get-started-mcp-setup')).toBeNull()
    expect(screen.getByTestId('get-started-add-key')).not.toHaveClass('bg-primary')
    expect(screen.getByTestId('get-started-add-translation-key')).toHaveClass('bg-primary')
    await userEvent.click(screen.getByTestId('get-started-add-translation-key'))
    expect(currentTrip()).toBe('translation-key')
    unmount()

    for (const decided of [{ translation_skipped: true }, { translation_provider: 'claude' }, { trial_ai_credit_translation_on: true },
      { trial_ai_credit_translation_ended: true }]) {
      api.getGetStarted.mockResolvedValue(admin({ assistant_ready: true, steps, ...decided }))
      const view = renderCard()
      expect(await screen.findByTestId('get-started-mcp-setup')).toBeInTheDocument()
      expect(screen.getByTestId('get-started-step-ai')).toHaveTextContent('Set up AIDone')
      view.unmount()
    }
  })

  it('offers no skip for a translation key that is there', async () => {
    api.getGetStarted.mockResolvedValue(admin({ translation_provider: 'azure' }))
    renderCard()
    expect(await screen.findByTestId('get-started-translation-key')).toBeInTheDocument()
    expect(screen.queryByTestId('get-started-skip-translation')).toBeNull()
  })

  it('closes Set up AI once the credit is on, with no skip left on either key', async () => {
    api.getGetStarted.mockResolvedValue(admin({ assistant_ready: true, translation_ready: true, trial_ai_credit: true, trial_ai_credit_cents: 1000, trial_ai_credit_translation_cents: 1000, trial_ai_credit_assistant_on: true, trial_ai_credit_translation_on: true,
      steps: [{ id: 'ai', state: 'done', detail: 'trial_ai_credit' }, { id: 'mcp', state: 'todo' }] }))
    renderCard()
    const toggle = await screen.findByTestId('get-started-toggle-ai')
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    await userEvent.click(toggle)
    expect(screen.getByTestId('get-started-own-key')).toHaveTextContent('Add a keyYou added $10 free credit. Manage')
    expect(screen.getByTestId('get-started-translation-key')).toHaveTextContent('Add a key')
    expect(within(screen.getByTestId('get-started-step-ai')).queryByText('Skip for now')).toBeNull()
  })

  it.each([
    ['no credit is offered', {}, 'Langdock.Add a key'],
    ['the credit is off', { trial_ai_credit: true, trial_ai_credit_cents: 1000, trial_ai_credit_translation_cents: 1000 }, 'Langdock.Add a keyNo key? $10 free credit'],
    ['the key is there', { trial_ai_credit: true, trial_ai_credit_cents: 1000, trial_ai_credit_translation_cents: 1000, assistant_ready: true, steps: [{ id: 'ai' as const, state: 'done' as const, detail: 'claude' }] }, 'Langdock.Manage keys$10 free credit'],
  ])('offers no skip for the assistant key when %s, and the credit after its button', async (_, over, end) => {
    api.getGetStarted.mockResolvedValue(admin(over))
    renderCard()
    const own = await screen.findByTestId('get-started-own-key')
    expect(within(own).queryByText('Skip for now')).toBeNull()
    expect(own.textContent).toMatch(new RegExp(`${end.replace(/[.?$]/g, '\\$&')}$`))
  })

  it('marks only the open step in the primary colour: its number and its button', async () => {
    api.getGetStarted.mockResolvedValue(admin({ translation_skipped: true, steps: [
      { id: 'ai', state: 'done', detail: 'claude' }, { id: 'mcp', state: 'skipped' }, { id: 'project', state: 'todo' }, { id: 'invite', state: 'todo' },
    ] }))
    renderCard()
    await screen.findByTestId('get-started')
    const filled = ['ai', 'mcp', 'project', 'invite'].map((id, i) =>
      within(screen.getByTestId(`get-started-step-${id}`)).getByText(String(i + 1)).classList.contains('bg-primary'))
    expect(filled).toEqual([false, false, true, false])
    expect(screen.getByTestId('get-started').querySelector('.border-primary')).toBeNull()
    await userEvent.click(screen.getByTestId('get-started-toggle-mcp'))
    expect(screen.getByTestId('get-started-mcp-setup')).not.toHaveClass('bg-primary')
    expect(screen.getByTestId('get-started-new-project')).toHaveClass('bg-primary')
  })

  it('offers no second skip of the key for translation while the assistant is still to set up', async () => {
    api.getGetStarted.mockResolvedValue(admin({ translation_skipped: true }))
    renderCard()
    const option = within(await screen.findByTestId('get-started-translation-key'))
    expect(option.getAllByRole('button').map(b => b.textContent)).toEqual(['Add a key'])
    expect(option.getByText('· Skipped')).toBeInTheDocument()
    expect(screen.getByTestId('get-started-step-ai')).toHaveAttribute('data-state', 'todo')
  })

  it.each([[true, 1], [false, 0]])('says why the project step is still open when a project is there: %s', async (has_project, lines) => {
    api.getGetStarted.mockResolvedValue(admin({ translation_skipped: true, assistant_ready: true, has_project, steps: [{ id: 'ai', state: 'done', detail: 'claude' }, { id: 'project', state: 'todo' }] }))
    renderCard()
    expect(await screen.findByTestId('get-started-ask')).toBeInTheDocument()
    expect(screen.getByTestId('get-started-skip-project')).toBeInTheDocument()
    expect(screen.queryAllByTestId('get-started-project-by-hand')).toHaveLength(lines)
  })

  it('drops the Skipped mark of the key for translation once a key is added', async () => {
    api.getGetStarted.mockResolvedValue(admin({ translation_skipped: true, translation_provider: 'claude', translation_ready: true }))
    renderCard()
    const option = within(await screen.findByTestId('get-started-translation-key'))
    expect(option.getByText('Done')).toBeInTheDocument()
    expect(option.queryByText('· Skipped')).toBeNull()
  })

  it('shows "Skip for now" the same way in every step that is still to do, and none in a skipped one', async () => {
    const at = (translation_skipped: boolean) => admin({ translation_skipped, assistant_ready: true, steps: [
      { id: 'ai', state: 'done', detail: 'claude' }, { id: 'mcp', state: 'todo' }, { id: 'project', state: 'todo' }, { id: 'invite', state: 'skipped' },
    ] })
    api.getGetStarted.mockResolvedValue(at(false))
    const { unmount } = renderCard()
    const inAI = await screen.findByTestId('get-started-skip-translation')
    expect(inAI).toHaveTextContent('Skip for now')
    unmount()

    api.getGetStarted.mockResolvedValue(at(true))
    renderCard()
    const inMCP = await screen.findByTestId('get-started-skip-mcp')
    expect(inMCP).toHaveTextContent('Skip for now')
    expect(inMCP.className).toBe(inAI.className)
    await userEvent.click(screen.getByTestId('get-started-toggle-invite'))
    expect(screen.getByTestId('get-started-invite')).toBeInTheDocument()
    expect(screen.queryByTestId('get-started-skip-invite')).toBeNull()
  })

  it('shows every step to a person who only looks, with no button that works', async () => {
    api.getGetStarted.mockResolvedValue(admin({ view_only: true }))
    renderCard()
    await screen.findByTestId('get-started')
    for (const id of ['get-started-add-key', 'get-started-skip-mcp', 'get-started-skip-store', 'get-started-open-integrations']) expect(screen.getByTestId(id)).toBeDisabled()
    await userEvent.click(screen.getByTestId('get-started-skip-store'))
    expect(api.skipGetStartedStep).not.toHaveBeenCalled()
  })

  it.each([
    ['both work', { assistant_ready: true, translation_ready: true, translation_provider: 'claude' }, false],
    ['only the assistant works', { assistant_ready: true }, true],
  ])('says nothing under the AI step when %s, and offers a missing translation key', async (_, over, offersKey) => {
    api.getGetStarted.mockResolvedValue(admin({ steps: [{ id: 'ai', state: 'done', detail: 'claude' }, { id: 'mcp', state: 'todo' }], ...over }))
    renderCard()
    expect(await screen.findByTestId('get-started-step-ai')).toHaveAttribute('data-state', offersKey ? 'todo' : 'done')
    expect(screen.queryByTestId('get-started-ai-notice')).toBeNull()
    expect(screen.queryAllByTestId('get-started-translation-key')).toHaveLength(offersKey ? 1 : 0)
  })

  it('says that the assistant is off once the credit is used up', async () => {
    api.getGetStarted.mockResolvedValue(admin({ steps: [{ id: 'ai', state: 'done', detail: 'trial_ai_credit' }, { id: 'mcp', state: 'todo' }] }))
    renderCard()
    expect((await screen.findByTestId('get-started-ai-notice')).textContent).toBe('The AI assistant is off: it has no working key or credit.')
  })

  const atProject = (over: Partial<GetStartedStatus> = {}) => admin({
    assistant_ready: true,
    translation_skipped: true,
    steps: [{ id: 'ai', state: 'done', detail: 'claude' }, { id: 'project', state: 'todo' }, { id: 'invite', state: 'todo' }],
    ...over,
  })

  it.each([
    ['AI translates', { translation_ready: true }, 'one Hybrid step (QE + APE)'],
    ['AI translates on a server without the AI review step', { translation_ready: true, ai_review: false }, 'AI translates your files, then people translate and review them.'],
    ['people translate', {}, 'add an AI key for translation in Set up AI'],
    ['the translation key cannot run', { translation_provider: 'claude', translation_key_rejected: true }, 'AI cannot translate yet: your key for translation does not work, see Set up AI.'],
  ])('asks the assistant for the first project with the server’s message when %s', async (_, over, how) => {
    api.getGetStarted.mockResolvedValue(atProject(over))
    api.prepareFirstProject.mockResolvedValue({ prompt: 'Create a translation project for me.' })
    api.setGetStartedHidden.mockResolvedValue(atProject({ ...over, hidden: true }))
    renderCard()
    expect(await screen.findByTestId('get-started-project-how')).toHaveTextContent(how)
    expect(screen.getByTestId('get-started-step-project')).toHaveTextContent('switches it to Allow write')
    await userEvent.click(screen.getByTestId('get-started-ask'))
    await waitFor(() => expect(openChatWithPrompt).toHaveBeenCalledWith('Create a translation project for me.', { allowWrites: true }))
    expect(api.setGetStartedHidden).toHaveBeenCalledWith(true, expect.anything())
    // Asking is not creating: the step stays until a project exists.
    expect(screen.getByTestId('get-started-step-project')).toHaveAttribute('data-state', 'todo')
  })

  it('reads the guide again when the first project cannot be prepared: the try may have found a rejected key', async () => {
    api.getGetStarted.mockResolvedValueOnce(atProject({ translation_ready: true, translation_provider: 'claude' }))
      .mockResolvedValue(atProject({ translation_provider: 'claude', translation_key_rejected: true }))
    api.prepareFirstProject.mockRejectedValue(new Error('no model'))
    renderCard()
    await userEvent.click(await screen.findByTestId('get-started-ask'))
    await waitFor(() => expect(screen.getByTestId('get-started-ai-notice')).toHaveTextContent('AI cannot translate: the provider rejected your key.'))
    expect(openChatWithPrompt).not.toHaveBeenCalled()
  })

  it.each([
    ['the assistant is on', {}, 'get-started-ask'],
    ['the assistant is off', { assistant_ready: false }, 'get-started-new-project'],
  ] as [string, Partial<GetStartedStatus>, string][])('lets an admin skip the first project when %s, after its button', async (_, over, button) => {
    api.getGetStarted.mockResolvedValue(atProject(over))
    api.skipGetStartedStep.mockResolvedValue(atProject({ ...over, steps: [{ id: 'ai', state: 'done', detail: 'claude' }, { id: 'project', state: 'skipped' }, { id: 'invite', state: 'todo' }] }))
    renderCard()
    const skip = await screen.findByTestId('get-started-skip-project')
    expect(screen.getByTestId(button).compareDocumentPosition(skip) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    await userEvent.click(skip)
    expect(api.skipGetStartedStep).toHaveBeenCalledWith('project', expect.anything())
    await waitFor(() => expect(screen.getByTestId('get-started-step-project')).toHaveAttribute('data-state', 'skipped'))
  })

  it('offers no second skip on a skipped first project, and still its button, not primary', async () => {
    api.getGetStarted.mockResolvedValue(atProject({ steps: [{ id: 'ai', state: 'done', detail: 'claude' }, { id: 'project', state: 'skipped' }, { id: 'invite', state: 'todo' }] }))
    renderCard()
    await userEvent.click(within(await screen.findByTestId('get-started-step-project')).getByRole('button', { expanded: false }))
    expect(await screen.findByTestId('get-started-ask')).not.toHaveClass('bg-primary')
    expect(screen.queryByTestId('get-started-skip-project')).toBeNull()
  })

  it('opens the New project page while the assistant is off', async () => {
    api.getGetStarted.mockResolvedValue(atProject({ assistant_ready: false }))
    renderCard()
    await userEvent.click(await screen.findByTestId('get-started-new-project'))
    expect(screen.queryByTestId('get-started-ask')).toBeNull()
    expect(screen.getByTestId('where')).toHaveTextContent('/projects/new')
    expect(api.prepareFirstProject).not.toHaveBeenCalled()
  })

  it('takes an admin to the team list to invite, or lets them skip it', async () => {
    const at = (invite: 'todo' | 'skipped') => admin({ has_project: true, steps: [{ id: 'project', state: 'done' }, { id: 'invite', state: invite }] })
    api.getGetStarted.mockResolvedValue(at('todo'))
    api.skipGetStartedStep.mockResolvedValue(at('skipped'))
    renderCard()
    expect(await screen.findByTestId('get-started-step-invite')).toHaveTextContent('Invite your team members · Optional')
    await userEvent.click(screen.getByTestId('get-started-invite'))
    expect(screen.getByTestId('where')).toHaveTextContent('/org/people/team')
    expect(currentTrip()).toBe('invite')
    await userEvent.click(screen.getByTestId('get-started-skip-invite'))
    expect(api.skipGetStartedStep).toHaveBeenCalledWith('invite', expect.anything())
    await waitFor(() => expect(screen.getByTestId('get-started-step-invite')).toHaveTextContent('Invite your team members · Skipped'))
  })

  it('gives a project manager Connect MCP, then the first project with who to ask for AI', async () => {
    getMe.mockResolvedValue({ id: 1, role: 'project_manager', tenant_kind: 'customer' })
    const at = (mcp: 'todo' | 'skipped'): GetStartedStatus => ({ ...admin(), audience: 'manager', steps: [{ id: 'mcp', state: mcp }, { id: 'project', state: 'todo' }] })
    api.getGetStarted.mockResolvedValue(at('todo'))
    api.skipGetStartedMCP.mockResolvedValue(at('skipped'))
    renderCard()
    expect(await screen.findByRole('heading', { name: 'Step 1 of 2' })).toBeInTheDocument()
    expect(screen.queryByTestId('get-started-own-key')).toBeNull()
    await userEvent.click(screen.getByTestId('get-started-skip-mcp'))
    expect(await screen.findByTestId('get-started-waiting')).toHaveTextContent('The AI assistant waits for an admin to add an AI key.')
    expect(screen.getByTestId('get-started-project-how')).toHaveTextContent('ask an admin to add an AI key for translation')
    expect(screen.getByTestId('get-started-new-project')).toBeInTheDocument()
    expect(screen.queryByTestId('get-started-skip-project')).toBeNull()
  })

  it('tells a project manager to have the keys fixed when they are there but do not work', async () => {
    getMe.mockResolvedValue({ id: 1, role: 'project_manager', tenant_kind: 'customer' })
    api.getGetStarted.mockResolvedValue({
      ...admin(), audience: 'manager', assistant_key_rejected: true, translation_provider: 'claude', translation_key_rejected: true,
      steps: [{ id: 'mcp', state: 'done' }, { id: 'project', state: 'todo' }],
    })
    renderCard()
    expect(await screen.findByTestId('get-started-waiting')).toHaveTextContent('The AI assistant waits for an admin to fix its AI key.')
    expect(screen.getByTestId('get-started-project-how')).toHaveTextContent('ask an admin to fix the AI key for translation')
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
