import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'

const devLogin = vi.fn()
const DEV_ONLY = { google_enabled: false, microsoft_enabled: false, dev_login_enabled: true }
const authConfig = vi.hoisted(() => ({ current: {} as Record<string, unknown> }))
const session = vi.hoisted(() => ({ live: false }))
vi.mock('../api', () => ({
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
  return render(<MemoryRouter initialEntries={['/login?signedout=1']}><LoginPage /></MemoryRouter>, { wrapper: withQueryClient().wrapper })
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
    renderAt('/login?signedout=1&next=%2Fprojects%2F7%3Ftab%3Dfiles')
    expect(await screen.findByRole('link', { name: 'Sign in with Google' }))
      .toHaveAttribute('href', '/api/auth/google?next=%2Fprojects%2F7%3Ftab%3Dfiles')
    expect(screen.getByRole('link', { name: 'Sign in with Microsoft' }))
      .toHaveAttribute('href', '/api/auth/microsoft?next=%2Fprojects%2F7%3Ftab%3Dfiles')
  })

  it('drop a next on another site', async () => {
    renderAt('/login?next=%2F%2Fevil.example')
    expect(await screen.findByRole('link', { name: 'Sign in with Google' })).toHaveAttribute('href', '/api/auth/google')
    expect(screen.getByRole('link', { name: 'Sign in with Microsoft' })).toHaveAttribute('href', '/api/auth/microsoft')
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
    visit('/login')
    await waitFor(() => expect(devLogin).toHaveBeenCalledTimes(1))
  })

  it('is not needed when a session is live: the page goes on instead', async () => {
    session.live = true
    const replace = visit('/login')
    await waitFor(() => expect(replace).toHaveBeenCalledWith('/'))
    await new Promise(r => setTimeout(r, 0))
    expect(devLogin).not.toHaveBeenCalled()
  })
})

describe('LoginPage opened to sign in with another account', () => {
  it('does not dev-login by itself', async () => {
    render(<MemoryRouter initialEntries={['/login?switch=1']}><LoginPage /></MemoryRouter>, { wrapper: withQueryClient().wrapper })
    expect(await screen.findByRole('button', { name: 'Dev Login' })).toBeInTheDocument()
    expect(devLogin).not.toHaveBeenCalled()
  })
})

describe('LoginPage on a server with no organization', () => {
  it('sends the visitor to the setup page and does not dev-login', async () => {
    authConfig.current = { ...DEV_ONLY, setup_needed: true }
    render(
      <MemoryRouter initialEntries={['/login']}>
        <Routes>
          <Route path="/login" element={<LoginPage />} />
          <Route path="/setup" element={<p>setup page</p>} />
        </Routes>
      </MemoryRouter>,
      { wrapper: withQueryClient().wrapper },
    )
    expect(await screen.findByText('setup page')).toBeInTheDocument()
    expect(devLogin).not.toHaveBeenCalled()
  })
})

describe('LoginPage on a server we host and share', () => {
  const line = /New to OpenLoc\? Continue with your work email\. A trial starts when you create your organization\./

  it('says "Continue with" and tells a new person how to start', async () => {
    authConfig.current = { google_enabled: true, microsoft_enabled: true, dev_login_enabled: false, papers: TEST_PAPERS }
    renderPage()
    expect(await screen.findByRole('link', { name: 'Continue with Google' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Continue with Microsoft' })).toBeInTheDocument()
    expect(screen.getByText(line)).toBeInTheDocument()
  })

  it('any other server keeps "Sign in with" and no line', async () => {
    authConfig.current = { google_enabled: true, microsoft_enabled: true, dev_login_enabled: false, papers: [] }
    renderPage()
    expect(await screen.findByRole('link', { name: 'Sign in with Google' })).toBeInTheDocument()
    expect(screen.queryByText(line)).toBeNull()
  })
})

describe('LoginPage hosting region', () => {
  const US = { region: 'us', url: 'https://app.example.com' }
  const APAC = { region: 'apac', url: 'https://apac.example.com' }
  const visit = async (instances: typeof US[]) => {
    authConfig.current = { ...DEV_ONLY, hosting_region: 'eu', hosting_instances: instances }
    renderPage()
    const region = await screen.findByText('EU instance')
    expect(region.parentElement).toHaveTextContent(/^You are on the EU instance$/)
    return screen.queryAllByRole('link', { name: /instance/ }).map(a => [a.textContent, a.getAttribute('href')])
  }

  it('names the region, with no link when there is no other instance', async () => {
    expect(await visit([])).toEqual([])
  })

  it('links to the other instance', async () => {
    expect(await visit([US])).toEqual([['Go to the US instance', US.url]])
  })

  it('links to each other instance, in the order given', async () => {
    expect(await visit([US, APAC])).toEqual([['Go to the US instance', US.url], ['Go to the APAC instance', APAC.url]])
  })

  it('shows nothing on a server with no region', async () => {
    authConfig.current = { ...DEV_ONLY, hosting_region: '', hosting_instances: [] }
    renderPage()
    expect(await screen.findByRole('button', { name: 'Dev Login' })).toBeInTheDocument()
    expect(screen.queryByText(/instance/)).toBeNull()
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
    const replace = visit('/login?signedout=1&next=%2Fprojects')
    await waitFor(() => expect(replace).toHaveBeenCalledWith('/projects'))
  })

  it('never shows the form on the way', async () => {
    session.live = true
    const replace = visit('/login?signedout=1&next=%2Fprojects')
    await waitFor(() => expect(replace).toHaveBeenCalled())
    await new Promise(r => setTimeout(r, 0))
    expect(screen.queryByRole('link', { name: 'Sign in with Google' })).toBeNull()
  })

  it('opens the home page when next is missing or on another site', async () => {
    session.live = true
    const replace = visit('/login?next=%2F%2Fevil.example')
    await waitFor(() => expect(replace).toHaveBeenCalledWith('/'))
  })

  it('stays without a session, and goes on once a session appears and the tab gets focus', async () => {
    const replace = visit('/login?signedout=1&next=%2Fprojects')
    expect(await screen.findByRole('link', { name: 'Sign in with Google' })).toBeInTheDocument()
    expect(replace).not.toHaveBeenCalled()
    session.live = true
    window.dispatchEvent(new Event('focus'))
    await waitFor(() => expect(replace).toHaveBeenCalledWith('/projects'))
  })

  it('stays on the form when opened to sign in with another account', async () => {
    session.live = true
    const replace = visit('/login?switch=1')
    expect(await screen.findByRole('link', { name: 'Sign in with Google' })).toBeInTheDocument()
    window.dispatchEvent(new Event('focus'))
    await new Promise(r => setTimeout(r, 0))
    expect(replace).not.toHaveBeenCalled()
  })
})
