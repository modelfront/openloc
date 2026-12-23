import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'

const api = vi.hoisted(() => ({
  config: {} as Record<string, unknown>,
  live: false,
  me: {} as Record<string, unknown>,
  joinPortal: vi.fn(),
  requestPortalAccess: vi.fn(),
  devLogin: vi.fn(),
}))
vi.mock('@/api', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api')>()),
  getAuthConfig: () => Promise.resolve(api.config),
  hasLiveSession: () => Promise.resolve(api.live),
  getMe: () => Promise.resolve(api.me),
  joinPortal: () => api.joinPortal(),
  requestPortalAccess: () => api.requestPortalAccess(),
  devLogin: () => api.devLogin(),
}))
const loadInOrg = vi.hoisted(() => vi.fn())
vi.mock('@/lib/load-in-org', () => ({ loadInOrg }))

import { ApiError } from '@/api'
import { signsInOnPortal } from '@/lib/sign-in-page'
import { withQueryClient } from '@/test/query-client'
import { TEST_PAPERS } from '../test/fixtures/papers'
import LoginPage from './LoginPage'
import PortalSignInPage from './PortalSignInPage'

const ME = { id: 1, email: 'ana@acme.test', name: 'Ana', needs_org_selection: true }

function Address() {
  const { pathname, search } = useLocation()
  return <p data-testid="address">{pathname + search}</p>
}

function visit(url = '/portal/sign-in') {
  return render(
    <MemoryRouter initialEntries={[url]}>
      <Address />
      <Routes>
        <Route path="/portal/sign-in" element={<PortalSignInPage />} />
        <Route path="/signin" element={<LoginPage />} />
        <Route path="*" element={null} />
      </Routes>
    </MemoryRouter>,
    { wrapper: withQueryClient().wrapper },
  )
}

const refuse = (code: string) => api.joinPortal.mockRejectedValue(new ApiError(409, 'Refused.', { error: { code } }))

beforeEach(() => {
  localStorage.clear()
  vi.clearAllMocks()
  api.config = { google_enabled: true, microsoft_enabled: true, dev_login_enabled: false }
  api.live = false
  api.me = ME
})

// The wordmark's link and the legal links stay; who hosts the server and its
// regions are not the customer's concern.
function expectNoHosting() {
  expect(screen.getByRole('link', { name: 'OpenLoc' })).toHaveAttribute('href', 'https://openloc.com')
  expect(screen.getByRole('link', { name: new RegExp(TEST_PAPERS[0].name) })).toHaveAttribute('href', TEST_PAPERS[0].url)
  expect(screen.queryByTestId('hosted-by')).toBeNull()
  expect(screen.queryByTestId('hosting-region')).toBeNull()
  expect(document.body).not.toHaveTextContent(/deployment|ModelFront|data region/i)
}
const HOSTED = { hosting_region: 'eu', hosting_instances: [{ region: 'us', url: 'https://app.example.com' }], papers: TEST_PAPERS }

describe('PortalSignInPage on a server with a region', () => {
  beforeEach(() => { api.config = { ...api.config, ...HOSTED } })

  it.each(['/portal/sign-in', '/portal/sign-in?create=1'])('names no hosting and no region at %s', async (url) => {
    visit(url)
    expect(await screen.findByRole('link', { name: 'Google' })).toBeInTheDocument()
    expectNoHosting()
  })

  it('names none while it lets the person in', async () => {
    api.live = true
    api.joinPortal.mockReturnValue(new Promise(() => {}))
    visit()
    expect(await screen.findByText(ME.email)).toBeInTheDocument()
    await waitFor(() => expect(api.joinPortal).toHaveBeenCalled())
    expectNoHosting()
  })

  it('names none when it refuses, and says who is signed in', async () => {
    api.live = true
    refuse('portal_off')
    visit()
    expect(await screen.findByRole('heading', { name: 'The Portal is off for your organization' })).toBeInTheDocument()
    expect(screen.getByText(ME.email)).toBeInTheDocument()
    expectNoHosting()
  })
})

describe('PortalSignInPage, signed out', () => {
  it('brings every sign-in back to itself, with the page to open after', async () => {
    visit('/portal/sign-in?next=%2Fissues')
    expect(await screen.findByRole('heading', { name: 'Sign in to the Portal' })).toBeInTheDocument()
    expect(await screen.findByRole('link', { name: 'Google' }))
      .toHaveAttribute('href', '/api/auth/google?next=%2Fportal%2Fsign-in%3Fnext%3D%252Fissues')
    expect(screen.getByRole('link', { name: 'Microsoft' }))
      .toHaveAttribute('href', '/api/auth/microsoft?next=%2Fportal%2Fsign-in%3Fnext%3D%252Fissues')
    expect(api.joinPortal).not.toHaveBeenCalled()
  })

  it('has its own sign-up form, on a server that offers one', async () => {
    api.config = { ...api.config, password_enabled: true, password_signup_enabled: true, papers: TEST_PAPERS }
    visit()
    await userEvent.click(await screen.findByRole('link', { name: 'Create your account' }))
    expect(screen.getByTestId('address')).toHaveTextContent(/^\/portal\/sign-in\?create=1$/)
    expect(await screen.findByRole('heading', { name: 'Create your Portal account' })).toBeInTheDocument()
  })

  it('never signs in as the seed owner by itself', async () => {
    api.config = { google_enabled: false, microsoft_enabled: false, dev_login_enabled: true }
    visit()
    expect(await screen.findByRole('button', { name: 'Dev Login' })).toBeInTheDocument()
    expect(api.devLogin).not.toHaveBeenCalled()
  })

  it('is remembered as the page of this browser’s person, until they open the app’s', async () => {
    const { unmount } = visit()
    await screen.findByRole('link', { name: 'Google' })
    expect(signsInOnPortal()).toBe(true)
    unmount()
    visit('/signin')
    await waitFor(() => expect(signsInOnPortal()).toBe(false))
  })

  it('has no link to the app’s sign-in page', async () => {
    visit()
    await screen.findByRole('link', { name: 'Google' })
    expect(document.querySelector('a[href^="/signin"]')).toBeNull()
    expect(screen.queryByText(/translation team/i)).toBeNull()
  })
})

describe('PortalSignInPage, signed in', () => {
  beforeEach(() => { api.live = true })

  it('joins the portal and opens it, or the page that was asked for', async () => {
    api.joinPortal.mockResolvedValue({ token: 't', user: {}, tenant: {} })
    const { unmount } = visit()
    await waitFor(() => expect(loadInOrg).toHaveBeenCalledWith('/', { replace: true }))
    expect(api.joinPortal).toHaveBeenCalledOnce()
    unmount()
    visit('/portal/sign-in?next=%2Fissues')
    await waitFor(() => expect(loadInOrg).toHaveBeenLastCalledWith('/issues', { replace: true }))
  })

  it('sends a person of several organizations to the picker', async () => {
    api.joinPortal.mockResolvedValue({ needs_org_selection: true })
    visit('/portal/sign-in?next=%2Fissues')
    await waitFor(() => expect(screen.getByTestId('address')).toHaveTextContent(/^\/select-org\?next=%2Fissues$/))
    expect(loadInOrg).not.toHaveBeenCalled()
  })

  it.each(['demo', 'impersonating'])('joins nothing during a %s visit', async (flag) => {
    api.me = { ...ME, needs_org_selection: false, [flag]: true }
    visit()
    await waitFor(() => expect(screen.getByTestId('address')).toHaveTextContent(/^\/$/))
    expect(api.joinPortal).not.toHaveBeenCalled()
  })

  it('says that the Portal is off and asks the admins for access', async () => {
    refuse('portal_off')
    api.requestPortalAccess.mockResolvedValue(undefined)
    visit()
    expect(await screen.findByRole('heading', { name: 'The Portal is off for your organization' })).toBeInTheDocument()
    expect(screen.getByTestId('portal-refused')).toHaveTextContent('New people from acme.test can’t sign up on their own.')
    await userEvent.click(screen.getByRole('button', { name: 'Request access' }))
    expect(api.requestPortalAccess).toHaveBeenCalledOnce()
    expect(await screen.findByTestId('join-request-sent')).toHaveTextContent('Request sent')
    expect(screen.queryByRole('button', { name: 'Request access' })).toBeNull()
  })

  it('remembers a request for the Portal, not one for the team', async () => {
    refuse('portal_off')
    const now = new Date().toISOString()
    api.me = { ...ME, join_requested_at: now }
    const { unmount } = visit()
    expect(await screen.findByRole('button', { name: 'Request access' })).toBeEnabled()
    unmount()
    api.me = { ...ME, portal_requested_at: now }
    visit()
    expect(await screen.findByTestId('join-request-sent')).toBeInTheDocument()
  })

  it.each([
    ['org_inactive', 'Your organization is not active'],
    ['free_email_domain', 'Use your work email'],
    ['no_org', 'We couldn’t find your company’s Portal'],
  ])('explains %s, with no request to send', async (code, title) => {
    refuse(code)
    visit()
    expect(await screen.findByRole('heading', { name: title })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Request access' })).toBeNull()
    expect(screen.getByRole('button', { name: 'Switch account' })).toBeInTheDocument()
  })

  it('says only that this server has no organization for the domain', async () => {
    refuse('no_org')
    visit()
    expect(await screen.findByTestId('portal-refused')).toHaveTextContent('No organization here uses acme.test. Check that you signed in with the right email, or ask your company for its Portal address.')
  })

  it('offers to try again when joining failed', async () => {
    api.joinPortal.mockRejectedValueOnce(new ApiError(500, 'Could not join the portal.', {}))
    visit()
    expect(await screen.findByText(/^Couldn't load the Portal: /)).toBeInTheDocument()
    const retry = await screen.findByRole('button', { name: /try again|retry/i })
    api.joinPortal.mockResolvedValue({ token: 't', user: {}, tenant: {} })
    await userEvent.click(retry)
    await waitFor(() => expect(loadInOrg).toHaveBeenCalledWith('/', { replace: true }))
  })
})
