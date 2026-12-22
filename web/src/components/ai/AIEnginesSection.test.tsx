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
vi.mock('../../api', () => ({
  listAIEngines: () => listAIEngines(),
  listAIPrompts: () => listAIPrompts(),
  listAIVendors: () => listAIVendors(),
  createAIEngine: vi.fn(), updateAIEngine: (...a: unknown[]) => updateAIEngine(...a), deleteAIEngine: vi.fn(),
}))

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
    expect(await within(row).findByText('Trial AI credit')).toBeInTheDocument()
    expect(row).not.toHaveTextContent('trial-ai-credit')
  })

  it('stays on the credit when it is renamed: the save names no key', async () => {
    updateAIEngine.mockResolvedValue(onCredit)
    renderSection('qe_ape')
    await userEvent.click(await screen.findByTestId('ai-engine-3'))
    expect(await screen.findByTestId('ai-engine-row-0-token')).toHaveTextContent('Trial AI credit')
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
