import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { ApiError, type StoreTermsStatus } from '../api'
import { TEST_PAPERS } from '../test/fixtures/papers'

const getMe = vi.fn()
const getStoreTermsStatus = vi.fn()
const acceptStoreTerms = vi.fn()
const TERMS_URL = 'https://store.example.com/terms'
vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api')
  return {
    ...actual, getMe: () => getMe(), getStoreTermsStatus: () => getStoreTermsStatus(), acceptStoreTerms: (s: unknown) => acceptStoreTerms(s),
    getAuthConfig: async () => ({ google_enabled: false, dev_login_enabled: false, store_terms: { id: 'store-terms', name: 'OpenLoc Integration Store Terms', url: TERMS_URL, version: '', accept: true } }),
  }
})

import StoreTermsRequired from './StoreTermsRequired'

const held: StoreTermsStatus = { accepted: false, sign_in_required: true, trial_waiting: false, papers: [], changed: [] }
const me = (role: string, extra = {}) => ({
  id: 1, email: 'a@acme.test', name: 'A', needs_org_selection: false, tenant_id: 3, tenant_name: 'Acme', role, ...extra,
})

function renderPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={['/store-terms']}>
        <Routes>
          <Route path="/store-terms" element={<StoreTermsRequired />} />
          <Route path="/start-trial" element={<p>start page</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('StoreTermsRequired', () => {
  const assign = vi.fn()
  beforeEach(() => {
    assign.mockReset()
    acceptStoreTerms.mockReset()
    vi.stubGlobal('location', { ...window.location, assign })
  })

  it('an owner ticks the box, whose name links to the Store Terms page, and gets in', async () => {
    getMe.mockResolvedValue(me('owner'))
    getStoreTermsStatus.mockResolvedValue(held)
    acceptStoreTerms.mockResolvedValue({ ...held, accepted: true, sign_in_required: false })
    const user = userEvent.setup()
    renderPage()

    expect(await screen.findByRole('link', { name: /OpenLoc Integration Store Terms/ })).toHaveAttribute('href', TERMS_URL)
    const accept = screen.getByRole('button', { name: 'Accept and continue' })
    expect(accept).toHaveAttribute('aria-disabled', 'true')
    await user.click(accept)
    expect(acceptStoreTerms).not.toHaveBeenCalled()

    await user.click(screen.getByTestId('accept-papers'))
    await user.click(screen.getByRole('button', { name: 'Accept and continue' }))
    await vi.waitFor(() => expect(assign).toHaveBeenCalledWith('/'))
    expect(acceptStoreTerms).toHaveBeenCalledTimes(1)
  })

  it('a linguist, or an operator signed in as an owner, waits for an owner or admin', async () => {
    for (const who of [me('linguist'), me('owner', { impersonating: true })]) {
      getMe.mockResolvedValue(who)
      getStoreTermsStatus.mockResolvedValue(held)
      const view = renderPage()
      expect(await screen.findByRole('heading', { name: 'Waiting for an owner or admin' })).toBeInTheDocument()
      expect(screen.queryByTestId('accept-papers')).toBeNull()
      expect(screen.getByRole('button', { name: 'Sign out' })).toBeInTheDocument()
      view.unmount()
    }
  })

  it('on a shared server, an owner ticks the papers once, each a link, and gets in; a member waits for the terms', async () => {
    const shared = { ...held, papers: TEST_PAPERS }
    getMe.mockResolvedValue(me('admin'))
    getStoreTermsStatus.mockResolvedValue(shared)
    acceptStoreTerms.mockResolvedValue({ ...shared, papers: [], accepted: true, sign_in_required: false })
    const user = userEvent.setup()
    const view = renderPage()

    expect(await screen.findByRole('heading', { name: 'Accept the terms' })).toBeInTheDocument()
    // A browser puts a space before the hidden text; jsdom has no styles and does not.
    expect(screen.getByRole('checkbox', {
      name: 'I accept the Store Terms, the Hosted Terms and the Data Processing Agreement for this organization. I have read the Store Privacy Policy and the Hosted Privacy Notice.'
        .replace(/(Terms|Agreement|Policy|Notice)(?=[ ,.])/g, '$1(opens in a new tab)'),
    })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /Hosted Privacy Notice/ })).toHaveAttribute('href', 'https://store.example.com/hosted-privacy')
    expect(screen.queryByTestId('store-terms-text')).toBeNull()
    await user.click(screen.getByTestId('accept-papers'))
    await user.click(screen.getByRole('button', { name: 'Accept and continue' }))
    await vi.waitFor(() => expect(assign).toHaveBeenCalledWith('/'))
    expect(acceptStoreTerms).toHaveBeenCalledWith(shared)
    view.unmount()

    getMe.mockResolvedValue(me('linguist'))
    renderPage()
    expect(await screen.findByText('An owner or admin of Acme must accept the terms before anyone can use OpenLoc. This page updates once they do.')).toBeInTheDocument()
  })

  it('on a shared server, a changed list unticks the box and loads the list again', async () => {
    getMe.mockResolvedValue(me('owner'))
    getStoreTermsStatus.mockReset()
    getStoreTermsStatus.mockResolvedValue({ ...held, papers: TEST_PAPERS })
    acceptStoreTerms.mockRejectedValue(new ApiError(409, 'The terms changed.', { error: { code: 'papers_changed' } }))
    const user = userEvent.setup()
    renderPage()

    await user.click(await screen.findByTestId('accept-papers'))
    await user.click(screen.getByRole('button', { name: 'Accept and continue' }))
    await vi.waitFor(() => expect(getStoreTermsStatus).toHaveBeenCalledTimes(2))
    expect(screen.getByTestId('accept-papers')).not.toBeChecked()
    expect(screen.getByRole('button', { name: 'Accept and continue' })).toHaveAttribute('aria-disabled', 'true')
  })

  it('a status that fails to load says so, with Retry and Sign out', async () => {
    getMe.mockResolvedValue(me('owner'))
    getStoreTermsStatus.mockRejectedValueOnce(new Error('server down')).mockResolvedValue(held)
    const user = userEvent.setup()
    renderPage()

    expect(await screen.findByText("Couldn't load the Store Terms: server down")).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Sign out' })).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Retry' }))
    expect(await screen.findByTestId('accept-papers')).toBeInTheDocument()
  })

  it('while a trial waits, an owner ticks here first; once accepted it moves on', async () => {
    getMe.mockResolvedValue(me('owner'))
    getStoreTermsStatus.mockResolvedValue({ ...held, trial_waiting: true })
    const view = renderPage()
    expect(await screen.findByTestId('accept-papers')).toBeInTheDocument()
    expect(assign).not.toHaveBeenCalled()
    view.unmount()

    getStoreTermsStatus.mockResolvedValue({ ...held, accepted: true, sign_in_required: false, trial_waiting: true })
    renderPage()
    await vi.waitFor(() => expect(assign).toHaveBeenCalledWith('/'))
  })

  it('moves on once the organization is no longer held', async () => {
    getMe.mockResolvedValue(me('linguist'))
    getStoreTermsStatus.mockResolvedValue({ ...held, accepted: true, sign_in_required: false })
    renderPage()
    await vi.waitFor(() => expect(assign).toHaveBeenCalledWith('/'))
  })
})
