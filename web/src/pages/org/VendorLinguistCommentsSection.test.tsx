// Pins the client's switch for one vendor's linguists: it shows what is
// stored and saves each change at once.
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { VendorLinguistCommentsSection } from './VendorLinguistCommentsSection'
import { vendorOrg } from './people/vendor-test-fixtures'

const setVendorLinguistComments = vi.fn()
vi.mock('../../api', async () => {
  const actual = await vi.importActual<typeof import('../../api')>('../../api')
  return { ...actual, setVendorLinguistComments: (id: number, allowed: boolean) => setVendorLinguistComments(id, allowed) }
})
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

function renderSection(linguist_comments: boolean) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(<QueryClientProvider client={qc}><VendorLinguistCommentsSection org={vendorOrg({ linguist_comments })} /></QueryClientProvider>)
}

beforeEach(() => {
  // The server answers with what it stored, which is what was sent.
  setVendorLinguistComments.mockReset().mockImplementation((_id: number, allowed: boolean) => Promise.resolve(allowed))
})

describe('VendorLinguistCommentsSection', () => {
  it('shows the stored state, by name, and says what off means', () => {
    renderSection(true)
    expect(screen.getByRole('switch', { name: 'Comments from linguists' })).toBeChecked()
    expect(screen.getByText(/When off, only its admins and project managers can\./)).toBeInTheDocument()
  })

  it('switching it on saves at once and stays on', async () => {
    renderSection(false)
    await userEvent.click(screen.getByTestId('vendor-linguist-comments'))
    await waitFor(() => expect(setVendorLinguistComments).toHaveBeenCalledWith(4, true))
    await waitFor(() => expect(screen.getByTestId('vendor-linguist-comments').getAttribute('aria-disabled')).not.toBe('true'))
    expect(screen.getByTestId('vendor-linguist-comments')).toBeChecked()
  })

  it('a failed save goes back to the stored state', async () => {
    setVendorLinguistComments.mockReset().mockRejectedValue(new Error('nope'))
    renderSection(false)
    await userEvent.click(screen.getByTestId('vendor-linguist-comments'))
    await waitFor(() => expect(setVendorLinguistComments).toHaveBeenCalledWith(4, true))
    await waitFor(() => expect(screen.getByTestId('vendor-linguist-comments')).not.toBeChecked())
  })
})
