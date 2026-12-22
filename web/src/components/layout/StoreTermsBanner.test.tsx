import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import userEvent from '@testing-library/user-event'
import type { Paper, StoreTermsStatus } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { StoreTermsBanner } from './StoreTermsBanner'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

const getMe = vi.fn()
const getStoreTermsStatus = vi.fn()
const acceptChangedPapers = vi.fn()
vi.mock('@/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api')>()),
  getMe: () => getMe(),
  getStoreTermsStatus: () => getStoreTermsStatus(),
  acceptChangedPapers: (p: Paper[]) => acceptChangedPapers(p),
}))

const terms: Paper = { id: 'store-terms', name: 'OpenLoc Integration Store Terms', url: 'https://store.example.com/terms', version: '2027-01-05', accept: true }
const status = (changed: Paper[]): StoreTermsStatus => ({ accepted: true, sign_in_required: false, trial_waiting: false, papers: [], changed })
const me = (role: string, extra = {}) => ({ id: 1, email: 'a@acme.test', name: 'A', needs_org_selection: false, tenant_id: 3, role, ...extra })

function renderBanner() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  return { qc, ...render(<QueryClientProvider client={qc}><StoreTermsBanner /></QueryClientProvider>) }
}

describe('StoreTermsBanner', () => {
  beforeEach(() => {
    getMe.mockReset()
    getStoreTermsStatus.mockReset()
    acceptChangedPapers.mockReset()
  })

  it('shows an owner the newer Store Terms, linked, and Accept sends the version it showed', async () => {
    getMe.mockResolvedValue(me('owner'))
    getStoreTermsStatus.mockResolvedValueOnce(status([terms])).mockResolvedValue(status([]))
    acceptChangedPapers.mockResolvedValue(status([]))
    const user = userEvent.setup()
    renderBanner()

    const banner = await screen.findByTestId('store-terms-banner')
    expect(banner).toHaveTextContent('A new version of the OpenLoc Integration Store Terms(opens in a new tab) is in force. Accept it for your organization.')
    expect(screen.getByRole('link', { name: /OpenLoc Integration Store Terms/ })).toHaveAttribute('href', terms.url)
    await user.click(screen.getByRole('button', { name: 'Accept' }))
    await waitFor(() => expect(acceptChangedPapers).toHaveBeenCalledWith([terms]))
    await waitFor(() => expect(screen.queryByTestId('store-terms-banner')).toBeNull())
  })

  it('shows nothing when nothing changed', async () => {
    getMe.mockResolvedValue(me('admin'))
    getStoreTermsStatus.mockResolvedValue(status([]))
    renderBanner()
    await waitFor(() => expect(getStoreTermsStatus).toHaveBeenCalled())
    expect(screen.queryByTestId('store-terms-banner')).toBeNull()
  })

  it('shows a member, or an operator signed in as an owner, nothing and asks nothing', async () => {
    for (const who of [me('project_manager'), me('linguist'), me('owner', { impersonating: true })]) {
      getMe.mockResolvedValue(who)
      getStoreTermsStatus.mockResolvedValue(status([terms]))
      const view = renderBanner()
      // Only once `me` is in does the banner decide; before that it shows nothing for anyone.
      await waitFor(() => expect(view.qc.getQueryData(queryKeys.auth.me)).toBeDefined())
      expect(screen.queryByTestId('store-terms-banner')).toBeNull()
      view.unmount()
    }
    expect(getStoreTermsStatus).not.toHaveBeenCalled()
  })
})
