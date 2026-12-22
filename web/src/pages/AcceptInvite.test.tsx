import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { ApiError, type InviteLookup } from '../api'

const lookupInvite = vi.fn()
const liveSessionEmail = vi.fn()
const joinInvite = vi.fn()
const acceptInvite = vi.fn()
vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api')
  return {
    ...actual,
    getAuthConfig: () => Promise.resolve({ google_enabled: false, dev_login_enabled: false }),
    lookupInvite: (token: string) => lookupInvite(token),
    liveSessionEmail: () => liveSessionEmail(),
    joinInvite: (token: string) => joinInvite(token),
    acceptInvite: (...args: unknown[]) => acceptInvite(...args),
  }
})

import AcceptInvite from './AcceptInvite'

const MEMBER_INVITE: InviteLookup = {
  email: 'new@example.com', org_name: 'Example Org', role: 'project_manager', kind: 'member',
  user_exists: false, has_password: false,
}

function renderPage() {
  render(
    <MemoryRouter initialEntries={['/invite/tok']}>
      <Routes><Route path="/invite/:token" element={<AcceptInvite />} /></Routes>
    </MemoryRouter>,
  )
}

beforeEach(() => {
  lookupInvite.mockReset()
  joinInvite.mockReset()
  liveSessionEmail.mockReset().mockResolvedValue(null)
})

describe('AcceptInvite', () => {
  it('a new password needs an uppercase and a lowercase letter, a number and a special character', async () => {
    lookupInvite.mockResolvedValue(MEMBER_INVITE)
    acceptInvite.mockReset().mockResolvedValue({ token: 't', needs_org_selection: true, orgs: [] })
    renderPage()
    expect(await screen.findByText('At least 8 characters, with an uppercase letter, a lowercase letter, a number and a special character.')).toBeInTheDocument()
    await userEvent.type(screen.getByLabelText('Password'), 'long-enough-password')
    await userEvent.type(screen.getByLabelText('Confirm password'), 'long-enough-password')
    await userEvent.click(screen.getByRole('button', { name: 'Create account & join' }))
    expect(await screen.findByText('Use an uppercase letter, a lowercase letter, a number and a special character.')).toBeInTheDocument()
    expect(acceptInvite).not.toHaveBeenCalled()

    await userEvent.clear(screen.getByLabelText('Password'))
    await userEvent.clear(screen.getByLabelText('Confirm password'))
    await userEvent.type(screen.getByLabelText('Password'), 'A-long-passw0rd')
    await userEvent.type(screen.getByLabelText('Confirm password'), 'A-long-passw0rd')
    await userEvent.click(screen.getByRole('button', { name: 'Create account & join' }))
    await waitFor(() => expect(acceptInvite).toHaveBeenCalledWith('tok', 'A-long-passw0rd', ''))
  })

  it('invites a member into the org', async () => {
    lookupInvite.mockResolvedValue(MEMBER_INVITE)
    renderPage()
    const intro = await screen.findByText(/You've been invited to/)
    expect(intro).toHaveTextContent("You've been invited to Example Org as new@example.com.")
    expect(screen.queryByText(/as a vendor for/)).toBeNull()
  })

  it('sets up a vendor org for its client, with the invitee as its admin', async () => {
    lookupInvite.mockResolvedValue({
      ...MEMBER_INVITE, role: 'admin', kind: 'vendor_org', vendor_org_name: 'Acme Translations',
    } satisfies InviteLookup)
    renderPage()
    const intro = await screen.findByTestId('invite-vendor-copy')
    expect(intro).toHaveTextContent("Set up Acme Translations as a vendor for Example Org. You'll be its admin.")
    expect(screen.queryByText(/You've been invited to/)).toBeNull()
  })

  // Whoever is signed in now may be another account: the form must show.
  it('sends an existing account to the sign-in form for another account', async () => {
    lookupInvite.mockResolvedValue({ ...MEMBER_INVITE, user_exists: true } satisfies InviteLookup)
    renderPage()
    expect(await screen.findByRole('link', { name: 'Sign in' })).toHaveAttribute('href', '/signin?switch=1')
  })

  it('joins at once when already signed in with the invited address', async () => {
    lookupInvite.mockResolvedValue({ ...MEMBER_INVITE, user_exists: true } satisfies InviteLookup)
    liveSessionEmail.mockResolvedValue('New@Example.com')
    joinInvite.mockResolvedValue({ token: 't' })
    const location = { href: '' }
    vi.stubGlobal('location', location)
    try {
      renderPage()
      await waitFor(() => expect(location.href).toBe('/'))
      expect(joinInvite).toHaveBeenCalledWith('tok')
      expect(screen.queryByRole('link', { name: 'Sign in' })).toBeNull()
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it('says so when signed in with another address, and offers to switch', async () => {
    lookupInvite.mockResolvedValue({ ...MEMBER_INVITE, user_exists: true } satisfies InviteLookup)
    liveSessionEmail.mockResolvedValue('other@example.com')
    renderPage()
    const note = await screen.findByTestId('invite-other-account')
    expect(note).toHaveTextContent("You're signed in as other@example.com. This invitation is for new@example.com.")
    expect(screen.getByRole('link', { name: 'Sign in as new@example.com' })).toHaveAttribute('href', '/signin?switch=1')
    expect(joinInvite).not.toHaveBeenCalled()
  })

  it('sends a used or expired link to the app', async () => {
    lookupInvite.mockRejectedValue(new Error('invalid_invite'))
    renderPage()
    expect(await screen.findByRole('link', { name: 'Open the app' })).toHaveAttribute('href', '/')
    expect(screen.queryByText(/sign in/i)).toBeNull()
  })

  it('shows the used-link page when the join finds the invite gone', async () => {
    lookupInvite.mockResolvedValue({ ...MEMBER_INVITE, user_exists: true } satisfies InviteLookup)
    liveSessionEmail.mockResolvedValue('new@example.com')
    joinInvite.mockRejectedValue(new ApiError(404, 'invitation not found'))
    renderPage()
    expect(await screen.findByRole('link', { name: 'Open the app' })).toHaveAttribute('href', '/')
    expect(joinInvite).toHaveBeenCalledTimes(1)
  })

  it('stops and offers to switch when the server says the address differs', async () => {
    lookupInvite.mockResolvedValue({ ...MEMBER_INVITE, user_exists: true } satisfies InviteLookup)
    liveSessionEmail.mockResolvedValue('new@example.com')
    joinInvite.mockRejectedValue(new ApiError(409, 'different address', { error: { code: 'email_mismatch' } }))
    renderPage()
    expect(await screen.findByTestId('invite-other-account')).toHaveTextContent('This invitation is for new@example.com.')
    expect(joinInvite).toHaveBeenCalledTimes(1)
    expect(screen.queryByText('different address')).toBeNull()
  })

  it('shows the error, and no other-address warning, when the join fails for another reason', async () => {
    lookupInvite.mockResolvedValue({ ...MEMBER_INVITE, user_exists: true } satisfies InviteLookup)
    liveSessionEmail.mockResolvedValue('new@example.com')
    joinInvite.mockRejectedValue(new ApiError(500, 'failed to accept invitation'))
    renderPage()
    expect(await screen.findByText('failed to accept invitation')).toBeInTheDocument()
    expect(joinInvite).toHaveBeenCalledTimes(1)
    expect(screen.queryByTestId('invite-other-account')).toBeNull()
  })
})
