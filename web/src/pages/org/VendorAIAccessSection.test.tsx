// Pins the client's AI switches for one vendor: each one saves at once, with
// the other two as they are, and editing needs MCP or the assistant on.
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { VendorAIAccessSection } from './VendorAIAccessSection'
import { vendorOrg } from './people/vendor-test-fixtures'

const setVendorAIAccess = vi.fn()
vi.mock('../../api', async () => {
  const actual = await vi.importActual<typeof import('../../api')>('../../api')
  return { ...actual, setVendorAIAccess: (id: number, access: unknown) => setVendorAIAccess(id, access) }
})
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

const ORG = vendorOrg({ ai_access: { mcp: true, assistant: false, edits: true } })

function renderSection(ai_access = ORG.ai_access) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(<QueryClientProvider client={qc}><VendorAIAccessSection org={{ ...ORG, ai_access }} /></QueryClientProvider>)
}

// The switch is a <span>, which toBeDisabled() cannot judge.
const locked = (id: string) => screen.getByTestId(id).getAttribute('aria-disabled') === 'true'

beforeEach(() => {
  // The server answers with what it stored, which is what was sent.
  setVendorAIAccess.mockReset().mockImplementation((_id: number, access: unknown) => Promise.resolve(access))
})

describe('VendorAIAccessSection', () => {
  it('shows each switch in its stored state, by name', () => {
    renderSection()
    expect(screen.getByTestId('vendor-ai-mcp')).toBeChecked()
    expect(screen.getByTestId('vendor-ai-assistant')).not.toBeChecked()
    expect(screen.getByTestId('vendor-ai-edits')).toBeChecked()
    expect(screen.getByRole('switch', { name: 'Editing segments using AI' })).toBeChecked()
  })

  it('saves one switch with the other two unchanged', async () => {
    renderSection()
    await userEvent.click(screen.getByTestId('vendor-ai-edits'))
    await waitFor(() => expect(setVendorAIAccess).toHaveBeenCalledWith(4, { mcp: true, assistant: false, edits: false }))
  })

  it('switching off the last AI channel switches editing off too, and locks it', async () => {
    renderSection({ mcp: false, assistant: true, edits: true })
    expect(locked('vendor-ai-edits')).toBe(false)
    await userEvent.click(screen.getByTestId('vendor-ai-assistant'))
    await waitFor(() => expect(setVendorAIAccess).toHaveBeenCalledWith(4, { mcp: false, assistant: false, edits: false }))
    await waitFor(() => expect(locked('vendor-ai-mcp')).toBe(false))
    expect(screen.getByTestId('vendor-ai-edits')).not.toBeChecked()
    expect(locked('vendor-ai-edits')).toBe(true)
  })

  it('shows editing off and locked when both channels are off, whatever is stored', () => {
    renderSection({ mcp: false, assistant: false, edits: true })
    expect(screen.getByTestId('vendor-ai-edits')).not.toBeChecked()
    expect(locked('vendor-ai-edits')).toBe(true)
  })

  it('builds the next save on the last one, before the list refetches', async () => {
    renderSection()
    await userEvent.click(screen.getByTestId('vendor-ai-edits'))
    await waitFor(() => expect(locked('vendor-ai-mcp')).toBe(false))
    expect(screen.getByTestId('vendor-ai-edits')).not.toBeChecked()
    // Built on the stale row, this would send edits: true.
    await userEvent.click(screen.getByTestId('vendor-ai-assistant'))
    await waitFor(() => expect(setVendorAIAccess).toHaveBeenLastCalledWith(4, { mcp: true, assistant: true, edits: false }))
  })
})
