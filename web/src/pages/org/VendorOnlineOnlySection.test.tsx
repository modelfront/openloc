// Pins the client's online-only switch for one vendor: it shows what is
// stored and saves each change at once.
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { VendorOnlineOnlySection } from './VendorOnlineOnlySection'
import { vendorOrg } from './people/vendor-test-fixtures'

const setVendorOnlineOnly = vi.fn()
vi.mock('../../api', async () => {
  const actual = await vi.importActual<typeof import('../../api')>('../../api')
  return { ...actual, setVendorOnlineOnly: (id: number, on: boolean) => setVendorOnlineOnly(id, on) }
})
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

function renderSection(online_only: boolean) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(<QueryClientProvider client={qc}><VendorOnlineOnlySection org={vendorOrg({ online_only })} /></QueryClientProvider>)
}

beforeEach(() => {
  // The server answers with what it stored, which is what was sent.
  setVendorOnlineOnly.mockReset().mockImplementation((_id: number, on: boolean) => Promise.resolve(on))
})

describe('VendorOnlineOnlySection', () => {
  it('shows the stored state, by name', () => {
    renderSection(true)
    expect(screen.getByRole('switch', { name: 'Online only' })).toBeChecked()
  })

  it('switching it on saves at once and stays on', async () => {
    renderSection(false)
    await userEvent.click(screen.getByTestId('vendor-online-only'))
    await waitFor(() => expect(setVendorOnlineOnly).toHaveBeenCalledWith(4, true))
    await waitFor(() => expect(screen.getByTestId('vendor-online-only').getAttribute('aria-disabled')).not.toBe('true'))
    expect(screen.getByTestId('vendor-online-only')).toBeChecked()
  })

  it('a failed save goes back to the stored state', async () => {
    setVendorOnlineOnly.mockReset().mockRejectedValue(new Error('nope'))
    renderSection(false)
    await userEvent.click(screen.getByTestId('vendor-online-only'))
    await waitFor(() => expect(setVendorOnlineOnly).toHaveBeenCalledWith(4, true))
    await waitFor(() => expect(screen.getByTestId('vendor-online-only')).not.toBeChecked())
  })
})
