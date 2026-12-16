import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import userEvent from '@testing-library/user-event'
import type { AppStoreStatus } from '@/api'
import { StoreAccessBanner } from './StoreAccessBanner'

const getAppStoreStatus = vi.fn()
vi.mock('@/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api')>()),
  getAppStoreStatus: () => getAppStoreStatus(),
}))

const status: AppStoreStatus = {
  connected: true, managed: false, store_url: 'https://store.example.com', state: 'active',
  line: "This server's Store access is active.", notice: 'The license notice.', warn: false,
  shared: false,
}

function renderBanner() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <StoreAccessBanner />
        <Routes>
          <Route path="/integrations-store" element={<p>The store page</p>} />
          <Route path="*" element={null} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('StoreAccessBanner', () => {
  beforeEach(() => { getAppStoreStatus.mockReset() })

  it('shows nothing while the status needs no warning', async () => {
    getAppStoreStatus.mockResolvedValue(status)
    renderBanner()
    await waitFor(() => expect(getAppStoreStatus).toHaveBeenCalled())
    // Let the answer land before checking that nothing rendered.
    await new Promise(r => setTimeout(r, 0))
    expect(screen.queryByTestId('session-banner')).not.toBeInTheDocument()
  })

  it('shows the state line and a link that opens the Store page', async () => {
    getAppStoreStatus.mockResolvedValue({
      ...status, state: 'expired', warn: true,
      line: 'The trial or the license of this server ended. A license is needed.',
    })
    renderBanner()
    const banner = await screen.findByTestId('session-banner')
    expect(banner).toHaveTextContent('The trial or the license of this server ended. A license is needed.')
    // A route link: the click moves inside the app, with no page load.
    await userEvent.setup().click(screen.getByRole('link', { name: 'OpenLoc Integration Store' }))
    expect(await screen.findByText('The store page')).toBeInTheDocument()
  })
})
