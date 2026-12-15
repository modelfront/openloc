import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock('@/api', async () => {
  const actual = await vi.importActual<typeof import('@/api')>('@/api')
  return { ...actual, getEmailChange: vi.fn(), getAuthConfig: vi.fn(), requestEmailChange: vi.fn() }
})

import { getAuthConfig, getEmailChange, requestEmailChange } from '@/api'
import { ChangeEmailDialog } from './ChangeEmailDialog'

function renderDialog(from: 'orgs' | 'settings' = 'orgs') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  return render(<QueryClientProvider client={qc}><ChangeEmailDialog from={from} onClose={vi.fn()} /></QueryClientProvider>)
}

const orgs = [
  { tenant_id: 1, name: 'Alpha', role: 'linguist' },
  { tenant_id: 2, name: 'Beta', role: 'admin' },
]

beforeEach(() => {
  vi.mocked(getAuthConfig).mockResolvedValue({ google_enabled: true, microsoft_enabled: false, dev_login_enabled: false })
  vi.mocked(requestEmailChange).mockResolvedValue({ sent_to: 'me@new.example.com' })
})

describe('ChangeEmailDialog', () => {
  it('lists every org the change turns access off in, and mails a link to the new address', async () => {
    vi.mocked(getEmailChange).mockResolvedValue({ email: 'me@example.com', orgs, blocked: [], link_available: true })
    renderDialog()
    const notice = await screen.findByTestId('change-email-orgs')
    expect(notice).toHaveTextContent('This changes your email in all 2 organizations you are in')
    expect(notice).toHaveTextContent('Alpha')
    expect(notice).toHaveTextContent('Beta')
    expect(notice).toHaveTextContent('stays off until an owner or admin there enables it again')
    expect(screen.queryByRole('button', { name: 'Cancel' })).toBeNull()

    await userEvent.type(screen.getByTestId('change-email-input'), 'me@new.example.com')
    await userEvent.click(screen.getByTestId('change-email-send'))
    await waitFor(() => expect(requestEmailChange).toHaveBeenCalledWith('me@new.example.com'))
    expect(await screen.findByTestId('change-email-sent')).toHaveTextContent('We sent a link to me@new.example.com')
  })

  it('offers the Google sign-in for the new account, back to where it started', async () => {
    vi.mocked(getEmailChange).mockResolvedValue({ email: 'me@example.com', orgs, blocked: [], link_available: true })
    renderDialog('settings')
    const google = await screen.findByRole('link', { name: 'Continue with Google' })
    expect(google).toHaveAttribute('href', '/api/auth/google?purpose=email_change&from=settings')
    expect(screen.queryByRole('link', { name: 'Continue with Microsoft' })).toBeNull()
    // The sign-in page's order: providers first, then "or", then email.
    const email = screen.getByTestId('change-email-input')
    expect(google.compareDocumentPosition(email) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(screen.getByText('or')).toBeInTheDocument()
  })

  it('says what to do in each org that blocks the change, and offers no way to send', async () => {
    vi.mocked(getEmailChange).mockResolvedValue({
      email: 'me@example.com',
      orgs,
      blocked: [{ tenant_id: 2, name: 'Beta', role: 'owner', needs: 'owner' }],
      link_available: true,
    })
    renderDialog()
    expect(await screen.findByTestId('change-email-blocked')).toHaveTextContent('Your access will be disabled after the change')
    expect(screen.getByTestId('change-email-blocked-why')).toHaveTextContent('Make another member an owner, so they can enable you again.')
    const steps = screen.getByTestId('change-email-blocked-2')
    expect(steps).toHaveTextContent('Beta')
    expect(steps).toHaveTextContent('Go to your name (top right) → Organization settings → People')
    expect(steps).toHaveTextContent('Click a member → Role: Owner → Save')
    expect(screen.queryByTestId('change-email-input')).toBeNull()
    expect(screen.queryByTestId('change-email-send')).toBeNull()
  })

  it('without email offers only the Google sign-in, and says so when there is none', async () => {
    vi.mocked(getEmailChange).mockResolvedValue({ email: 'me@example.com', orgs, blocked: [], link_available: false })
    const { unmount } = renderDialog()
    expect(await screen.findByRole('link', { name: 'Continue with Google' })).toBeInTheDocument()
    expect(screen.getByTestId('change-email-sso-hint')).toHaveTextContent('Sign in with the new address:')
    expect(screen.queryByTestId('change-email-input')).toBeNull()
    expect(screen.queryByTestId('change-email-send')).toBeNull()
    unmount()

    vi.mocked(getAuthConfig).mockResolvedValue({ google_enabled: false, microsoft_enabled: false, dev_login_enabled: false })
    renderDialog()
    expect(await screen.findByTestId('change-email-unavailable')).toHaveTextContent("can't confirm a new address")
  })
})
