import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { toast } from 'sonner'
import { ImpersonationBanner } from './ImpersonationBanner'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

const getMe = vi.fn()
const exitImpersonation = vi.fn()
vi.mock('@/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api')>()),
  getMe: () => getMe(),
  exitImpersonation: () => exitImpersonation(),
}))

function renderBanner() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}><ImpersonationBanner /></QueryClientProvider>)
}

describe('ImpersonationBanner', () => {
  beforeEach(() => {
    getMe.mockReset()
    exitImpersonation.mockReset()
  })

  it('names the member and exits to the operator before the org picker', async () => {
    getMe.mockResolvedValue({ id: 2, name: 'Lin Guist', email: 'lin@example.com', tenant_name: 'Acme', impersonating: true, impersonating_user: true })
    exitImpersonation.mockResolvedValue({ token: 't' })
    const assign = vi.fn()
    vi.stubGlobal('location', { set href(v: string) { assign(v) } })
    renderBanner()

    const banner = await screen.findByTestId('session-banner')
    await waitFor(() => expect(banner).toHaveTextContent('logged in as Lin Guist (lin@example.com) in Acme'))
    await userEvent.click(screen.getByText('Exit'))
    expect(exitImpersonation).toHaveBeenCalledOnce()
    await waitFor(() => expect(assign).toHaveBeenCalledWith('/select-org'))
    vi.unstubAllGlobals()
  })

  it('says so when exit fails, and stays', async () => {
    getMe.mockResolvedValue({ id: 2, name: 'Lin Guist', email: 'lin@example.com', tenant_name: 'Acme', impersonating: true, impersonating_user: true })
    exitImpersonation.mockRejectedValue(new Error('Service unavailable'))
    const assign = vi.fn()
    vi.stubGlobal('location', { set href(v: string) { assign(v) } })
    renderBanner()

    await waitFor(() => expect(screen.getByTestId('session-banner')).toHaveTextContent('Lin Guist'))
    await userEvent.click(screen.getByText('Exit'))
    await waitFor(() => expect(toast.error).toHaveBeenCalled())
    expect(assign).not.toHaveBeenCalled()
    vi.unstubAllGlobals()
  })

  it('keeps the org link for an operator who opened the org', async () => {
    getMe.mockResolvedValue({ id: 1, name: 'Owner', email: 'owner@example.com', tenant_name: 'Acme', impersonating: true, impersonating_user: false })
    renderBanner()

    await waitFor(() => expect(screen.getByTestId('session-banner')).toHaveTextContent('viewing Acme as a platform operator'))
    expect(screen.getByText('Exit').closest('a')).toHaveAttribute('href', '/select-org')
    expect(exitImpersonation).not.toHaveBeenCalled()
  })
})
