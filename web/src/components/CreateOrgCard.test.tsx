import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { CreateOrgCard } from './CreateOrgCard'
// Resolves to the mocked class defined in the vi.mock factory below.
import { TEST_PAPERS } from '../test/fixtures/papers'
import { ApiError } from '../api'

const TERMS_URL = 'https://store.example.com/terms'
const mockCreateOrg = vi.fn()
const mockGetAuthConfig = vi.fn()
vi.mock('../api', () => {
  // Defined inside the factory (hoisted) so `instanceof ApiError` works in the
  // component. Re-exported for the test to construct rejections.
  class ApiError extends Error {
    status: number
    body?: unknown
    constructor(status: number, message: string, body?: unknown) {
      super(message)
      this.status = status
      this.body = body
      this.name = 'ApiError'
    }
  }
  return {
    createOrg: (...args: unknown[]) => mockCreateOrg(...args),
    getAuthConfig: () => mockGetAuthConfig(),
    START_TRIAL_PATH: '/free-trial',
    ApiError,
  }
})

// jsdom has no navigation; stub window.location so the success redirect is inert.
beforeEach(() => {
  mockCreateOrg.mockReset()
  mockGetAuthConfig.mockReset()
  mockGetAuthConfig.mockResolvedValue({ google_enabled: false, dev_login_enabled: false, store_terms: { id: 'store-terms', name: 'OpenLoc Integration Store Terms', url: TERMS_URL, version: '', accept: true } })
  Object.defineProperty(window, 'location', { value: { href: '' }, writable: true })
})

function renderCard(email?: string) {
  const qc = new QueryClient({ defaultOptions: { mutations: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <CreateOrgCard email={email} />
    </QueryClientProvider>,
  )
}

describe('CreateOrgCard', () => {
  it('offers org creation for a work email, prefilled from the domain', async () => {
    renderCard('john@nordwind.example')
    // Confirmation copy names the domain.
    expect(screen.getByText('nordwind.example')).toBeInTheDocument()
    const input = screen.getByPlaceholderText('Nordwind') as HTMLInputElement
    expect(input).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /create organization/i })).toBeInTheDocument()
  })

  it('creates the org only after the Store Terms tick, sends it, and redirects to awaiting-approval', async () => {
    mockCreateOrg.mockResolvedValue({ token: 't', status: 'pending', trial_waiting: false, tenant: {} })
    const user = userEvent.setup()
    renderCard('owner@acmecorp.com')

    const tick = await screen.findByTestId('accept-papers')
    expect(screen.getByRole('link', { name: /OpenLoc Integration Store Terms/ })).toHaveAttribute('href', TERMS_URL)
    const create = screen.getByRole('button', { name: /create organization/i })
    expect(create).toHaveAttribute('aria-disabled', 'true')
    await user.click(create)
    expect(mockCreateOrg).not.toHaveBeenCalled()
    await user.click(tick)
    await user.click(screen.getByRole('button', { name: /create organization/i }))
    await waitFor(() => expect(mockCreateOrg).toHaveBeenCalledWith(undefined, { acceptStoreTerms: true }))
    await waitFor(() => expect(window.location.href).toBe('/awaiting-approval'))
  })

  it('blocks personal email providers with guidance, no create button', () => {
    renderCard('someone@gmail.com')
    expect(screen.getByText(/personal email accounts can.t create/i)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /create organization/i })).not.toBeInTheDocument()
  })

  it('shows a friendly message when the backend rejects a free email', async () => {
    // Backend is authoritative: even if the client check misses, the coded
    // error is surfaced.
    mockCreateOrg.mockRejectedValue(new ApiError(400, 'nope', { error: { code: 'free_email' } }))
    const user = userEvent.setup()
    renderCard('weird@corp-that-looks-real.com')

    await user.click(await screen.findByTestId('accept-papers'))
    await user.click(screen.getByRole('button', { name: /create organization/i }))
    await waitFor(() =>
      expect(screen.getByText(/personal email addresses can.t create an organization/i)).toBeInTheDocument(),
    )
  })

  it('on a shared server, creates only after the one tick, sends the papers it showed, and goes on to the trial page', async () => {
    mockGetAuthConfig.mockResolvedValue({ google_enabled: false, dev_login_enabled: false, papers: TEST_PAPERS })
    mockCreateOrg.mockResolvedValue({ token: 't', status: 'pending', trial_waiting: true, tenant: {} })
    const user = userEvent.setup()
    renderCard('owner@acmecorp.com')

    const tick = await screen.findByTestId('accept-papers')
    expect(screen.queryByText(/trial|reviewed by our team/i)).toBeNull()
    expect(screen.getByRole('link', { name: /Hosted Terms/ })).toHaveAttribute('href', 'https://store.example.com/hosted-terms')
    const create = screen.getByRole('button', { name: /create organization/i })
    expect(create).toHaveAttribute('aria-disabled', 'true')
    await user.click(create)
    expect(mockCreateOrg).not.toHaveBeenCalled()
    await user.click(tick)
    await user.click(screen.getByRole('button', { name: /create organization/i }))
    await waitFor(() => expect(mockCreateOrg).toHaveBeenCalledWith(undefined, { papers: TEST_PAPERS }))
    await waitFor(() => expect(window.location.href).toBe('/free-trial'))
  })

  it('on a shared server, a changed list unticks the box and loads the list again', async () => {
    mockGetAuthConfig.mockResolvedValue({ google_enabled: false, dev_login_enabled: false, papers: TEST_PAPERS })
    mockCreateOrg.mockRejectedValue(new ApiError(409, 'The terms changed.', { error: { code: 'papers_changed' } }))
    const user = userEvent.setup()
    renderCard('owner@acmecorp.com')

    await user.click(await screen.findByTestId('accept-papers'))
    await user.click(screen.getByRole('button', { name: /create organization/i }))
    await waitFor(() => expect(mockGetAuthConfig).toHaveBeenCalledTimes(2))
    expect(screen.getByTestId('accept-papers')).not.toBeChecked()
    expect(screen.getByRole('button', { name: /create organization/i })).toHaveAttribute('aria-disabled', 'true')
  })
})
