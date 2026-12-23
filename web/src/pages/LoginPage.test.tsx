import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'

const devLogin = vi.fn()
const DEV_ONLY = { google_enabled: false, microsoft_enabled: false, dev_login_enabled: true }
const authConfig = vi.hoisted(() => ({ current: {} as Record<string, unknown> }))
const session = vi.hoisted(() => ({ live: false }))
const signup = vi.hoisted(() => ({ request: vi.fn(), verify: vi.fn() }))
vi.mock('../api', () => ({
  requestSignupCode: signup.request,
  verifySignupCode: signup.verify,
  needsTwoStep: () => false,
  getAuthConfig: () => Promise.resolve(authConfig.current),
  devLogin: (who?: unknown) => devLogin(who),
  passwordLogin: vi.fn(),
  saveLoginResult: vi.fn(),
  hasLiveSession: () => Promise.resolve(session.live),
}))

import LoginPage from './LoginPage'
import { TEST_PAPERS } from '../test/fixtures/papers'
import { withQueryClient } from '@/test/query-client'

// ?signedout=1 keeps dev mode from logging in by itself on load.
function renderPage() {
  return render(<MemoryRouter initialEntries={['/signin?signedout=1']}><LoginPage /></MemoryRouter>, { wrapper: withQueryClient().wrapper })
}

beforeEach(() => {
  authConfig.current = DEV_ONLY
  session.live = false
  devLogin.mockReset()
  devLogin.mockResolvedValue({ token: 't', needs_org_selection: false, user: {} })
})

describe('LoginPage dev buttons', () => {
  it('Vendor login signs in as the seed vendor', async () => {
    const user = userEvent.setup()
    renderPage()
    await user.click(await screen.findByRole('button', { name: 'Vendor login' }))
    await waitFor(() => expect(devLogin).toHaveBeenCalledWith({ as: 'vendor' }))
  })

  it('Dev Login signs in as the default seed owner', async () => {
    const user = userEvent.setup()
    renderPage()
    await user.click(await screen.findByRole('button', { name: 'Dev Login' }))
    await waitFor(() => expect(devLogin).toHaveBeenCalledWith(undefined))
  })
})

describe('LoginPage Google and Microsoft buttons', () => {
  const renderAt = (url: string) => {
    authConfig.current = { google_enabled: true, microsoft_enabled: true, dev_login_enabled: false }
    return render(<MemoryRouter initialEntries={[url]}><LoginPage /></MemoryRouter>, { wrapper: withQueryClient().wrapper })
  }

  it('carry the page to open after the sign-in', async () => {
    renderAt('/signin?signedout=1&next=%2Fprojects%2F7%3Ftab%3Dfiles')
    expect(await screen.findByRole('link', { name: 'Google' }))
      .toHaveAttribute('href', '/api/auth/google?next=%2Fprojects%2F7%3Ftab%3Dfiles')
    expect(screen.getByRole('link', { name: 'Microsoft' }))
      .toHaveAttribute('href', '/api/auth/microsoft?next=%2Fprojects%2F7%3Ftab%3Dfiles')
  })

  it('drop a next on another site', async () => {
    renderAt('/signin?next=%2F%2Fevil.example')
    expect(await screen.findByRole('link', { name: 'Google' })).toHaveAttribute('href', '/api/auth/google')
    expect(screen.getByRole('link', { name: 'Microsoft' })).toHaveAttribute('href', '/api/auth/microsoft')
  })
})

describe('LoginPage dev auto-login', () => {
  const visit = (url: string) => {
    const loc = { ...window.location, replace: vi.fn() }
    vi.stubGlobal('location', loc)
    render(<MemoryRouter initialEntries={[url]}><LoginPage /></MemoryRouter>, { wrapper: withQueryClient().wrapper })
    return loc.replace
  }
  afterEach(() => vi.unstubAllGlobals())

  it('signs in by itself once the session check finds no session', async () => {
    visit('/signin')
    await waitFor(() => expect(devLogin).toHaveBeenCalledTimes(1))
  })

  it('is not needed when a session is live: the page goes on instead', async () => {
    session.live = true
    const replace = visit('/signin')
    await waitFor(() => expect(replace).toHaveBeenCalledWith('/'))
    await new Promise(r => setTimeout(r, 0))
    expect(devLogin).not.toHaveBeenCalled()
  })
})

describe('LoginPage opened to sign in with another account', () => {
  it('does not dev-login by itself', async () => {
    render(<MemoryRouter initialEntries={['/signin?switch=1']}><LoginPage /></MemoryRouter>, { wrapper: withQueryClient().wrapper })
    expect(await screen.findByRole('button', { name: 'Dev Login' })).toBeInTheDocument()
    expect(devLogin).not.toHaveBeenCalled()
  })
})

describe('LoginPage on a server with no organization', () => {
  it('sends the visitor to the setup page and does not dev-login', async () => {
    authConfig.current = { ...DEV_ONLY, setup_needed: true }
    render(
      <MemoryRouter initialEntries={['/signin']}>
        <Routes>
          <Route path="/signin" element={<LoginPage />} />
          <Route path="/setup" element={<p>setup page</p>} />
        </Routes>
      </MemoryRouter>,
      { wrapper: withQueryClient().wrapper },
    )
    expect(await screen.findByText('setup page')).toBeInTheDocument()
    expect(devLogin).not.toHaveBeenCalled()
  })
})

describe('Sign in and create account on a server we host and share', () => {
  const SHARED = { google_enabled: true, microsoft_enabled: true, dev_login_enabled: false, password_enabled: true, papers: TEST_PAPERS }
  function Address() {
    const { pathname, search } = useLocation()
    return <p data-testid="address">{pathname + search}</p>
  }
  const visit = (url: string) => render(
    <MemoryRouter initialEntries={[url]}>
      <Address />
      <Routes>
        <Route path="/signin" element={<LoginPage />} />
        <Route path="/create-account" element={<LoginPage createAccount />} />
      </Routes>
    </MemoryRouter>,
    { wrapper: withQueryClient().wrapper },
  )

  it('the sign-in page opens the password form on a click, shows no trial, and leads a new person to create an account', async () => {
    authConfig.current = SHARED
    visit('/signin?error=oauth_failed&switch=1&next=%2Fprojects')
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument()
    const open = await screen.findByRole('button', { name: 'Email and password' })
    expect(screen.queryByLabelText('Password')).toBeNull()
    expect(screen.queryByRole('link', { name: 'Forgot password?' })).toBeNull()
    await userEvent.click(open)
    expect(screen.getByLabelText('Email')).toHaveFocus()
    expect(screen.getByLabelText('Password')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Forgot password?' })).toBeInTheDocument()
    expect(screen.queryByText(/trial/i)).toBeNull()
    expect(screen.getByText('Sign in failed. Please try again.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('link', { name: 'Create your account' }))
    expect(screen.queryByText('Sign in failed. Please try again.')).toBeNull()
    expect(screen.getByTestId('address')).toHaveTextContent(/^\/create-account\?switch=1&next=%2Fprojects$/)
  })

  it('the create account page has Google and Microsoft, no trial, and no password form where the server takes no password sign-up', async () => {
    authConfig.current = SHARED
    visit('/create-account?next=%2Fprojects')
    expect(await screen.findByRole('link', { name: 'Google' })).toHaveAttribute('href', '/api/auth/google?next=%2Fprojects')
    expect(screen.getByRole('heading', { name: 'Create your account' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Microsoft' })).toBeInTheDocument()
    expect(screen.queryByText(/trial/i)).toBeNull()
    expect(screen.queryByLabelText('Password')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Email and password' })).toBeNull()
    await userEvent.click(screen.getByRole('link', { name: 'Sign in' }))
    expect(screen.getByTestId('address')).toHaveTextContent(/^\/signin\?next=%2Fprojects$/)
  })

  it('creates an account with a work email, a password and the emailed code', async () => {
    authConfig.current = { ...SHARED, password_signup_enabled: true }
    signup.request.mockReset().mockResolvedValue({ ok: true, signup_token: 'tok-1' })
    signup.verify.mockReset().mockResolvedValue({ token: 't', needs_org_selection: true, orgs: [] })
    visit('/create-account')
    await userEvent.click(await screen.findByRole('button', { name: 'Email and password' }))
    expect(screen.queryByText(/trial/i)).toBeNull()
    await userEvent.type(screen.getByLabelText('Your name'), 'Pat Doe')
    await userEvent.type(screen.getByLabelText('Work email'), 'pat@acme.example')
    await userEvent.type(screen.getByLabelText('Password'), 'A-long-passw0rd')
    await userEvent.type(screen.getByLabelText('Repeat password'), 'A-long-passw0rd')
    await userEvent.click(screen.getByRole('button', { name: 'Send code' }))
    expect(signup.request).toHaveBeenCalledWith('pat@acme.example', 'A-long-passw0rd', 'Pat Doe')
    expect(await screen.findByText('pat@acme.example')).toBeInTheDocument()

    expect(screen.getByText('Code from the email')).toBeInTheDocument()
    await userEvent.type(screen.getByTestId('two-step-code'), '123456')
    await userEvent.click(screen.getByRole('button', { name: 'Create account' }))
    expect(signup.verify).toHaveBeenCalledWith('pat@acme.example', '123456', 'tok-1')
    await waitFor(() => expect(screen.getByTestId('address')).toHaveTextContent(/^\/select-org$/))
  })

  it('refuses a password without the full mix before sending a code', async () => {
    authConfig.current = { ...SHARED, password_signup_enabled: true }
    signup.request.mockReset().mockResolvedValue({ ok: true, signup_token: 'tok-1' })
    visit('/create-account')
    await userEvent.click(await screen.findByRole('button', { name: 'Email and password' }))
    expect(screen.getByText('At least 8 characters, with an uppercase letter, a lowercase letter, a number and a special character.')).toBeInTheDocument()
    await userEvent.type(screen.getByLabelText('Your name'), 'Pat Doe')
    await userEvent.type(screen.getByLabelText('Work email'), 'pat@acme.example')
    await userEvent.type(screen.getByLabelText('Password'), 'long-enough-password')
    await userEvent.type(screen.getByLabelText('Repeat password'), 'long-enough-password')
    await userEvent.click(screen.getByRole('button', { name: 'Send code' }))
    expect(await screen.findByText('Use an uppercase letter, a lowercase letter, a number and a special character.')).toBeInTheDocument()
    expect(signup.request).not.toHaveBeenCalled()
  })

  it('shows why the code was refused and keeps the code step', async () => {
    authConfig.current = { ...SHARED, password_signup_enabled: true }
    signup.request.mockReset().mockResolvedValue({ ok: true, signup_token: 'tok-1' })
    signup.verify.mockReset().mockRejectedValue(new Error('This code is wrong. Check the email and try again.'))
    visit('/create-account')
    await userEvent.click(await screen.findByRole('button', { name: 'Email and password' }))
    await userEvent.type(screen.getByLabelText('Your name'), 'Pat Doe')
    await userEvent.type(screen.getByLabelText('Work email'), 'pat@acme.example')
    await userEvent.type(screen.getByLabelText('Password'), 'A-long-passw0rd')
    await userEvent.type(screen.getByLabelText('Repeat password'), 'A-long-passw0rd')
    await userEvent.click(screen.getByRole('button', { name: 'Send code' }))
    await userEvent.type(await screen.findByTestId('two-step-code'), '000000')
    await userEvent.click(screen.getByRole('button', { name: 'Create account' }))
    expect(await screen.findByText('This code is wrong. Check the email and try again.')).toBeInTheDocument()
    expect(screen.getByTestId('two-step-code')).toBeInTheDocument()
  })

  it('says why a Google sign-in from a personal address was refused', async () => {
    authConfig.current = SHARED
    visit('/signin?error=personal_email')
    expect(await screen.findByText(/Personal email addresses can.t create an account/)).toBeInTheDocument()
  })

  it('any other server has no create account page: it goes on to the sign-in form', async () => {
    authConfig.current = { ...SHARED, papers: [] }
    visit('/create-account?next=%2Fprojects')
    expect(await screen.findByRole('link', { name: 'Google' })).toBeInTheDocument()
    expect(screen.getByTestId('address')).toHaveTextContent(/^\/signin\?next=%2Fprojects$/)
    expect(screen.queryByRole('link', { name: 'Create your account' })).toBeNull()
    expect(screen.queryByText(/trial/i)).toBeNull()
  })

  it('going on from there keeps the error of a failed sign-in', async () => {
    authConfig.current = { ...SHARED, papers: [] }
    visit('/create-account?error=personal_email')
    await waitFor(() => expect(screen.getByTestId('address')).toHaveTextContent(/^\/signin\?error=personal_email$/))
    expect(await screen.findByText(/Personal email addresses can.t create an account/)).toBeInTheDocument()
  })

  it('names no Portal, on either form', async () => {
    authConfig.current = SHARED
    const { unmount } = visit('/signin?signedout=1')
    expect(await screen.findByRole('link', { name: 'Google' })).toBeInTheDocument()
    expect(document.body).not.toHaveTextContent(/portal|translations/i)
    unmount()
    visit('/create-account')
    expect(await screen.findByRole('link', { name: 'Google' })).toBeInTheDocument()
    expect(document.body).not.toHaveTextContent(/portal|translations/i)
  })

  it('a shared server with only password sign-up keeps its create account page', async () => {
    authConfig.current = { ...SHARED, google_enabled: false, microsoft_enabled: false, password_signup_enabled: true }
    visit('/create-account')
    expect(await screen.findByRole('button', { name: 'Email and password' })).toBeInTheDocument()
    expect(screen.getByTestId('address')).toHaveTextContent(/^\/create-account$/)
  })

  it('a shared server with neither Google nor Microsoft has none either', async () => {
    authConfig.current = { ...SHARED, google_enabled: false, microsoft_enabled: false }
    visit('/create-account')
    expect(await screen.findByLabelText('Password')).toBeInTheDocument()
    expect(screen.getByTestId('address')).toHaveTextContent(/^\/signin$/)
    expect(screen.queryByRole('link', { name: 'Create your account' })).toBeNull()
  })
})

describe('LoginPage hosting region', () => {
  const US = { region: 'us', url: 'https://app.example.com' }
  const APAC = { region: 'apac', url: 'https://apac.example.com' }
  const EU = { region: 'eu', url: 'https://eu.example.com' }
  // Each card in order: its text, then its link and target, or 'current' for
  // this server's own, which is selected and not a link.
  const visit = async (instances: typeof US[], own = 'eu') => {
    authConfig.current = { ...DEV_ONLY, hosting_region: own, hosting_instances: instances }
    renderPage()
    const region = await screen.findByRole('navigation', { name: 'Data region' })
    expect(screen.getByTestId('hosted-by')).toHaveTextContent(/^This deployment of OpenLoc is hosted ?\(opens in a new tab\) and supported by ModelFront\.$/)
    expect(screen.getByRole('link', { name: /^hosted/ })).toHaveAttribute('href', 'https://openloc.com/hosting')
    expect(region).toHaveTextContent(new RegExp(`Your data is stored in the ${own.toUpperCase()} data region\\.$`))
    return Array.from(region.querySelectorAll('[aria-current], a')).map(card =>
      card.getAttribute('aria-current') === 'true' && card.tagName === 'DIV'
        ? [card.textContent, 'current']
        : [card.textContent, card.getAttribute('href'), card.getAttribute('target')])
  }

  it('shows only its own region card when there is no other instance', async () => {
    expect(await visit([])).toEqual([['EUEuropean Union', 'current']])
  })

  it('links to the other instance in the same tab, with its full name', async () => {
    expect(await visit([US])).toEqual([['USUnited States', US.url, null], ['EUEuropean Union', 'current']])
  })

  it('keeps the cards in the same places on the other server; only the selection moves', async () => {
    expect(await visit([EU], 'us')).toEqual([['USUnited States', 'current'], ['EUEuropean Union', EU.url, null]])
  })

  it('puts US first, then the others by code; a region with no known name shows its code', async () => {
    expect(await visit([APAC, US])).toEqual([['USUnited States', US.url, null], ['APAC', APAC.url, null], ['EUEuropean Union', 'current']])
  })

  it('shows no flag', async () => {
    await visit([US])
    expect(document.body.textContent).not.toMatch(/🇪🇺|🇺🇸/u)
  })

  it('says it is self-hosted on a server with no region, and names no region', async () => {
    authConfig.current = { ...DEV_ONLY, hosting_region: '', hosting_instances: [] }
    renderPage()
    expect(await screen.findByRole('button', { name: 'Dev Login' })).toBeInTheDocument()
    expect(screen.getByTestId('hosted-by')).toHaveTextContent(/^This deployment of OpenLoc is self-hosted ?\(opens in a new tab\)\.$/)
    expect(screen.getByRole('link', { name: /self-hosted/ })).toHaveAttribute('href', 'https://openloc.com/hosting')
    expect(screen.queryByText(/hosting|ModelFront/)).toBeNull()
  })
})

describe('LoginPage when the person is already signed in', () => {
  // Another tab signed in: the page goes on to `next` instead of asking again.
  const visit = (url: string) => {
    authConfig.current = { google_enabled: true, microsoft_enabled: false, dev_login_enabled: false }
    const loc = { ...window.location, replace: vi.fn() }
    vi.stubGlobal('location', loc)
    render(<MemoryRouter initialEntries={[url]}><LoginPage /></MemoryRouter>, { wrapper: withQueryClient().wrapper })
    return loc.replace
  }
  afterEach(() => vi.unstubAllGlobals())

  it('opens the next page', async () => {
    session.live = true
    const replace = visit('/signin?signedout=1&next=%2Fprojects')
    await waitFor(() => expect(replace).toHaveBeenCalledWith('/projects'))
  })

  it('never shows the form on the way', async () => {
    session.live = true
    const replace = visit('/signin?signedout=1&next=%2Fprojects')
    await waitFor(() => expect(replace).toHaveBeenCalled())
    await new Promise(r => setTimeout(r, 0))
    expect(screen.queryByRole('link', { name: 'Google' })).toBeNull()
  })

  it('opens the home page when next is missing or on another site', async () => {
    session.live = true
    const replace = visit('/signin?next=%2F%2Fevil.example')
    await waitFor(() => expect(replace).toHaveBeenCalledWith('/'))
  })

  it('stays without a session, and goes on once a session appears and the tab gets focus', async () => {
    const replace = visit('/signin?signedout=1&next=%2Fprojects')
    expect(await screen.findByRole('link', { name: 'Google' })).toBeInTheDocument()
    expect(replace).not.toHaveBeenCalled()
    session.live = true
    window.dispatchEvent(new Event('focus'))
    await waitFor(() => expect(replace).toHaveBeenCalledWith('/projects'))
  })

  it('stays on the form when opened to sign in with another account', async () => {
    session.live = true
    const replace = visit('/signin?switch=1')
    expect(await screen.findByRole('link', { name: 'Google' })).toBeInTheDocument()
    window.dispatchEvent(new Event('focus'))
    await new Promise(r => setTimeout(r, 0))
    expect(replace).not.toHaveBeenCalled()
  })
})
