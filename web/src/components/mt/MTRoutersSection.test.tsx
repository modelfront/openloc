import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { MTRoutersSection } from './MTRoutersSection'
import { queryKeys } from '@/lib/query-keys'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

const listAIPrompts = vi.fn()
vi.mock('../../api', () => ({
  listMTRouters: () => Promise.resolve([]),
  listMTEngines: () => Promise.resolve([]),
  listAIEngines: () => Promise.resolve([
    { id: 5, name: 'MT (Claude Haiku 5.5)', purpose: 'mt', unusable: '', rows: [{ token_id: 9, system_prompt_id: 3, model: 'claude-haiku-5-5' }] },
  ]),
  listAIPrompts: () => listAIPrompts(),
  listAIVendors: () => Promise.resolve([{ provider: 'claude', connected: true, models: [], tokens: [{ id: 9, name: 'Default' }] }]),
  listLanguages: () => Promise.resolve([]),
  createMTRouter: vi.fn(),
  updateMTRouter: vi.fn(),
  deleteMTRouter: vi.fn(),
}))

beforeEach(() => vi.clearAllMocks())

// The engine picker names an LLM engine plainly and lets its chip carry the
// vendor and model, so the chip must appear even when the prompt list arrives
// after the engine list.
describe('MTRoutersSection — engine picker', () => {
  it('shows the LLM engine chip once a late prompt list arrives', async () => {
    let resolvePrompts: (v: unknown) => void = () => {}
    listAIPrompts.mockReturnValue(new Promise(r => { resolvePrompts = r }))
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter><MTRoutersSection canWrite /></MemoryRouter>
      </QueryClientProvider>,
    )
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: /New MT router/ }))
    // Let the engine list land before the prompts do.
    await waitFor(() => expect(qc.getQueryState(queryKeys.aiEngines.all)?.status).toBe('success'))
    resolvePrompts([{ id: 3, name: 'Default', purpose: 'mt' }])
    await user.click(screen.getByLabelText('Engine'))
    const option = await screen.findByRole('option', { name: /MT \(Claude Haiku 5\.5\)/ })
    expect(option).not.toHaveTextContent('(AI)')
    await waitFor(() => expect(within(option).getByTestId('ai-engine-chips')).toBeInTheDocument())

    const open = vi.spyOn(window, 'open').mockReturnValue({} as Window)
    await user.click(screen.getByText('New engine'))
    expect(open).toHaveBeenCalledWith('/mt/engines', '_blank')
    open.mockRestore()
  })
})
