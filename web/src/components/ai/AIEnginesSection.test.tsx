import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { AIEnginesSection } from './AIEnginesSection'
import type { EnginePurpose } from '../../api'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

const listAIEngines = vi.fn()
const listAIPrompts = vi.fn()
const listAIVendors = vi.fn()
const updateAIEngine = vi.fn()
const createAIEngine = vi.fn()
const getTrialAICredit = vi.fn()
vi.mock('@/api/trial-ai-credit', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api/trial-ai-credit')>()),
  getTrialAICredit: () => getTrialAICredit(),
}))
vi.mock('../../api', () => ({
  listAIEngines: () => listAIEngines(),
  listAIPrompts: () => listAIPrompts(),
  listAIVendors: () => listAIVendors(),
  createAIEngine: (...a: unknown[]) => createAIEngine(...a), updateAIEngine: (...a: unknown[]) => updateAIEngine(...a), deleteAIEngine: vi.fn(),
}))

const credit = (translation: object = {}) => {
  const budget = { offered: true, limit_cents: 1000, on: false, spent_cents: 0 }
  return { offered: true, assistant: { ...budget, on: true }, translation: { ...budget, on: true, ...translation } }
}

const engine = (purpose: EnginePurpose) => ({
  id: 3, tenant_id: 1, name: 'Tuned', purpose,
  created_at: '2026-01-01', updated_at: '2026-01-01',
  rows: [{
    id: 1, source_lang: '*', target_langs: ['*'], system_prompt_id: 5,
    token_id: 1, model: 'gpt-4o', settings: {},
  }],
})

function renderSection(purpose: EnginePurpose) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter><AIEnginesSection canWrite purpose={purpose} title="Engines" layout="static" /></MemoryRouter>
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  vi.clearAllMocks()
  listAIPrompts.mockResolvedValue([])
  listAIVendors.mockResolvedValue([])
  getTrialAICredit.mockResolvedValue(credit({ offered: false }))
})

// A failed load must say so: "No AI engines yet" for a server error reads as
// "your engines are gone".
describe('AIEnginesSection when loading fails', () => {
  it.each([
    ['qe_ape' as const, 'AI engines', 'No AI engines yet.'],
    ['mt' as const, 'LLM translation engines', 'No LLM translation engines yet.'],
  ])('a %s list shows the error with a Retry, not its empty state', async (purpose, what, emptyText) => {
    listAIEngines.mockRejectedValueOnce(new Error('server unavailable')).mockResolvedValue([engine(purpose)])
    renderSection(purpose)

    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent(`Couldn't load the ${what}: server unavailable`)
    expect(screen.queryByText(emptyText)).not.toBeInTheDocument()
    await userEvent.click(within(alert).getByRole('button', { name: 'Retry' }))
    expect(await screen.findByTestId('ai-engine-3')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  // Prompt and provider names only label the engine rows, so the list still
  // shows without them.
  it('still lists the engines when the prompt and provider names fail to load', async () => {
    listAIEngines.mockResolvedValue([engine('qe_ape')])
    listAIPrompts.mockRejectedValue(new Error('server unavailable'))
    listAIVendors.mockRejectedValue(new Error('server unavailable'))
    renderSection('qe_ape')

    expect(await screen.findByTestId('ai-engine-3')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})

describe('an engine on the trial AI credit', () => {
  const onCredit = {
    ...engine('qe_ape'),
    rows: [{ id: 1, source_lang: '*', target_langs: ['*'], system_prompt_id: 5, token_id: null, model: 'trial-ai-credit', settings: {}, trial_credit: true }],
  }
  beforeEach(() => {
    listAIEngines.mockResolvedValue([onCredit])
    listAIPrompts.mockResolvedValue([{ id: 5, name: 'Reviewer', is_default: true, output_status: true, output_postedit: true, output_score: true }])
  })

  it('is named after the credit in the list, never by its stored model', async () => {
    renderSection('qe_ape')
    const row = await screen.findByTestId('ai-engine-3')
    expect(await within(row).findByText('Claude · trial AI credit')).toBeInTheDocument()
    expect(row).not.toHaveTextContent('trial-ai-credit')
    expect(within(row).getByTestId('integration-icon-claude')).toBeInTheDocument()
  })

  it('stays on the credit when it is renamed: the save names no key', async () => {
    updateAIEngine.mockResolvedValue(onCredit)
    renderSection('qe_ape')
    await userEvent.click(await screen.findByTestId('ai-engine-3'))
    expect(await screen.findByTestId('ai-engine-row-0-token')).toHaveTextContent('Claude · trial AI credit')
    expect(screen.queryByTestId('ai-engine-row-0-model')).toBeNull()
    await userEvent.type(screen.getByTestId('ai-engine-name'), ' 2')
    await userEvent.click(screen.getByTestId('ai-engine-submit'))
    await vi.waitFor(() => expect(updateAIEngine).toHaveBeenCalledTimes(1))
    expect(updateAIEngine.mock.calls[0]).toEqual([3, expect.objectContaining({ name: 'Tuned 2', rows: [expect.objectContaining({ token_id: null, model: '' })] })])
  })

  it('an engine whose key is gone still asks for one', async () => {
    listAIEngines.mockResolvedValue([{ ...onCredit, rows: [{ ...onCredit.rows[0], model: 'gpt-4o', trial_credit: false }] }])
    renderSection('qe_ape')
    await userEvent.click(await screen.findByTestId('ai-engine-3'))
    await userEvent.type(await screen.findByTestId('ai-engine-name'), ' 2')
    await userEvent.click(screen.getByTestId('ai-engine-submit'))
    expect(await screen.findByText('Select a key')).toBeInTheDocument()
    expect(updateAIEngine).not.toHaveBeenCalled()
  })
})

describe('a new engine and the trial AI credit', () => {
  const claude = { provider: 'claude', connected: true, connections: [], models: [{ id: 'sonnet', label: 'Sonnet' }], tokens: [{ id: 9, name: 'Main', purpose: 'engine' }] }
  beforeEach(() => {
    listAIEngines.mockResolvedValue([])
    listAIPrompts.mockResolvedValue([{ id: 7, name: 'Default', is_default: true, output_status: false, output_postedit: true, output_score: false, out_text: true, purpose: 'mt' }])
    createAIEngine.mockResolvedValue(engine('mt'))
  })
  // Without the icons, which draw a letter until their image loads.
  const optionTexts = async () => (await screen.findAllByRole('option')).map(r => {
    const row = r.cloneNode(true) as HTMLElement
    row.querySelectorAll('[aria-hidden="true"]').forEach(icon => icon.remove())
    return row.textContent
  })
  const openForm = async () => {
    renderSection('mt')
    await userEvent.click(await screen.findByTestId('ai-engine-add'))
    return screen.findByTestId('ai-engine-row-0-token')
  }

  it('starts on the credit when it is on and there is no key', async () => {
    getTrialAICredit.mockResolvedValue(credit())
    const provider = await openForm()
    await vi.waitFor(() => expect(provider).toHaveTextContent('Claude · trial AI credit'))
    expect(screen.queryByTestId('ai-engine-row-0-model')).toBeNull()
    await userEvent.click(screen.getByTestId('ai-engine-submit'))
    await vi.waitFor(() => expect(createAIEngine).toHaveBeenCalledTimes(1))
    expect(createAIEngine.mock.calls[0][0]).toEqual(expect.objectContaining({
      rows: [expect.objectContaining({ token_id: null, trial_credit: true, model: '', system_prompt_id: 7 })],
    }))
  })

  it.each([
    ['off', credit({ on: false })],
    ['used up', credit({ spent_cents: 1000 })],
    ['no longer offered', credit({ offered: false })],
  ])('does not offer a credit that is %s, only a way to add a key', async (_, c) => {
    getTrialAICredit.mockResolvedValue(c)
    const provider = await openForm()
    await userEvent.click(provider)
    expect(await screen.findByText('Add a key')).toBeInTheDocument()
    expect(screen.queryByText('Claude · trial AI credit')).toBeNull()
  })

  it('lists each provider without a key with Add a key, which opens its page in a new tab', async () => {
    const keyless = (provider: string, display_name: string, more = {}) => ({ provider, display_name, connected: false, connections: [], models: [], tokens: [], ...more })
    getTrialAICredit.mockResolvedValue(credit())
    listAIVendors.mockResolvedValue([
      keyless('claude', 'Claude'), keyless('openai', 'OpenAI'), keyless('deepl', 'DeepL'),
      keyless('ext:own', 'Own model', { extension: { id: 'own', capabilities: ['ai_engine'] } }),
      keyless('ext:off', 'Stopped model', { extension: { id: 'off', capabilities: ['ai_engine'], stopped: 'No Store access' } }),
    ])
    const openTab = vi.spyOn(window, 'open').mockReturnValue(window)
    const provider = await openForm()
    await userEvent.click(provider)
    const rows = await optionTexts()
    // Only the engine providers, once each: no general row while no provider has a key.
    expect(rows).toEqual(['Claude · trial AI credit', 'ClaudeAdd a key', 'OpenAIAdd a key', 'Own modelAdd a key'])
    await userEvent.click(screen.getByTestId('ai-engine-row-0-token-action-new-key-openai'))
    expect(openTab).toHaveBeenLastCalledWith('/integrations/openai', '_blank')
    await userEvent.click(provider)
    await userEvent.click(await screen.findByTestId('ai-engine-row-0-token-action-new-key-own'))
    expect(openTab).toHaveBeenLastCalledWith('/integrations/own', '_blank')
    openTab.mockRestore()
  })

  it('keeps a way to add another key beside the providers without one', async () => {
    listAIVendors.mockResolvedValue([claude, { provider: 'openai', display_name: 'OpenAI', connected: false, connections: [], models: [], tokens: [] }])
    await userEvent.click(await openForm())
    expect(await optionTexts()).toEqual(['Add another key', 'Claude · Main', 'OpenAIAdd a key'])
  })

  it('takes the key, not the credit, when there is one', async () => {
    getTrialAICredit.mockResolvedValue(credit())
    listAIVendors.mockResolvedValue([claude])
    const provider = await openForm()
    await vi.waitFor(() => expect(provider).toHaveTextContent('Main'))
    await userEvent.click(provider)
    expect(await screen.findByText('Add a key')).toBeInTheDocument()
    expect(screen.queryByText('Claude · trial AI credit')).toBeNull()
  })
})
