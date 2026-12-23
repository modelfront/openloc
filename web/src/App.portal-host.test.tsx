// Which pages each host shows, on the whole app: the Portal's own host
// (portal_host in the auth config) and the app's.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, useLocation } from 'react-router-dom'

const api = vi.hoisted(() => ({
  getAuthConfig: vi.fn(),
  getAppConfig: vi.fn(),
  getMe: vi.fn(),
  listOrgs: vi.fn(),
  joinPortal: vi.fn(),
  getOtherRegion: vi.fn(),
  getStoreTermsStatus: vi.fn(),
  passwordLogin: vi.fn(),
  twoStepLogin: vi.fn(),
  requestSignupCode: vi.fn(),
  verifySignupCode: vi.fn(),
  signedIn: false,
}))
vi.mock('@/api', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api')>()),
  getAuthConfig: () => api.getAuthConfig(),
  getAppConfig: () => api.getAppConfig(),
  getMe: () => api.getMe(),
  listOrgs: () => api.listOrgs(),
  joinPortal: () => api.joinPortal(),
  getOtherRegion: () => api.getOtherRegion(),
  getStoreTermsStatus: () => api.getStoreTermsStatus(),
  passwordLogin: api.passwordLogin,
  twoStepLogin: api.twoStepLogin,
  requestSignupCode: api.requestSignupCode,
  verifySignupCode: api.verifySignupCode,
  isLoggedIn: () => api.signedIn,
  checkAuth: () => Promise.resolve(api.signedIn),
  hasLiveSession: () => Promise.resolve(api.signedIn),
}))
// The pages themselves are not what these tests are about.
vi.mock('./pages/portal/PortalPage', () => ({ default: () => <p>Portal page</p> }))
vi.mock('./pages/portal/PortalSettingsPage', () => ({ default: () => <p>Portal settings page</p> }))
vi.mock('./pages/ProjectList', () => ({ default: () => <p>Projects page</p> }))
vi.mock('./components/editor/EditorRoutePage', () => ({ EditorRoutePage: () => <p>Editor page</p> }))
vi.mock('./pages/docs/PublicDocsPage', () => ({ PublicDocsPage: () => <p>Public docs</p>, default: () => <p>Public docs</p> }))
vi.mock('./components/chat/ChatPanel', () => ({ ChatPanel: () => null }))
vi.mock('./components/RoleSwitcher', () => ({ RoleSwitcher: () => null }))

import { ApiError } from '@/api'
import { setPortalHost } from '@/lib/portal-host'
import { rememberPortalSignIn } from '@/lib/sign-in-page'
import { withQueryClient } from '@/test/query-client'
import { TEST_PAPERS } from './test/fixtures/papers'
import App from './App'

const CONFIG = { google_enabled: true, microsoft_enabled: false, dev_login_enabled: false, password_enabled: true }
// The two hosts of one server; both name the Portal's address.
const PORTAL_HOST = { portal_host: true, portal_url: 'https://portal.example.com' }
const APP_HOST = { ...PORTAL_HOST, portal_host: false }
const ME = { id: 1, tenant_id: 1, tenant_name: 'Acme', tenant_kind: 'customer', email: 'ana@acme.test', name: 'Ana', needs_org_selection: false }
const ORG = { tenant_id: 1, tenant_name: 'Acme', tenant_slug: 'acme', role: 'owner', tenant_kind: 'customer', client_org_name: null }
const TERMS = { shipped: true, accepted: true, sign_in_required: false, trial_waiting: false, preinstalled: [], papers: [] }

function Address() {
  const { pathname, search } = useLocation()
  return <p data-testid="address">{pathname + search}</p>
}

function open(url: string) {
  return render(
    <MemoryRouter initialEntries={[url]}><Address /><App /></MemoryRouter>,
    { wrapper: withQueryClient().wrapper },
  )
}

const onHost = (config: object) => api.getAuthConfig.mockResolvedValue({ ...CONFIG, ...config })
const signIn = (me: object) => {
  api.signedIn = true
  api.getMe.mockResolvedValue({ ...ME, ...me })
}
const address = () => screen.getByTestId('address').textContent
const menu = () => within(screen.getByTestId('nav-rail')).getAllByRole('link').map(a => a.textContent).filter(t => t !== 'OpenLoc')

beforeEach(() => {
  vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(new Response('{}', { status: 404 }))))
  localStorage.clear()
  api.signedIn = false
  api.getMe.mockReset().mockResolvedValue(ME)
  api.listOrgs.mockReset().mockResolvedValue([ORG])
  api.joinPortal.mockReset().mockReturnValue(new Promise(() => {}))
  api.getOtherRegion.mockReset().mockResolvedValue(null)
  api.getStoreTermsStatus.mockReset().mockResolvedValue(TERMS)
  api.getAuthConfig.mockReset()
  api.getAppConfig.mockReset().mockResolvedValue({})
})
afterEach(() => {
  setPortalHost(false)
  vi.unstubAllGlobals()
})

describe('before the host is known', () => {
  it('decides no route', async () => {
    let answer: (c: object) => void = () => {}
    api.getAuthConfig.mockReturnValueOnce(new Promise(resolve => { answer = resolve }))
    api.getAuthConfig.mockResolvedValue({ ...CONFIG, ...PORTAL_HOST })
    // /login moves to /signin in its first render, so an app that decides early has left it by now.
    open('/login')
    await waitFor(() => expect(api.getAuthConfig).toHaveBeenCalled())
    expect(address()).toBe('/login')
    expect(screen.queryByRole('heading')).toBeNull()
    await act(async () => answer({ ...CONFIG, ...PORTAL_HOST }))
    expect(await screen.findByRole('heading', { name: 'Sign in to the Portal' })).toBeInTheDocument()
  })

  it('asks again when the server is briefly away', async () => {
    onHost(PORTAL_HOST)
    api.getAuthConfig.mockRejectedValueOnce(new ApiError(502, 'Bad gateway'))
    open('/signin')
    expect(await screen.findByRole('heading', { name: 'Sign in to the Portal' }, { timeout: 3000 })).toBeInTheDocument()
  })

  it.each([
    ['answers with an error', new ApiError(500, 'Database is away')],
    ['cannot be reached', new TypeError('Failed to fetch')],
  ])('shows no page and offers Retry while the server %s', async (_, error) => {
    api.getAuthConfig.mockRejectedValue(error)
    open('/signin')
    expect(await screen.findByText(/Couldn't load the app: the server did not answer/, {}, { timeout: 3000 })).toBeInTheDocument()
    expect(address()).toBe('/signin')
    expect(screen.queryByRole('heading')).toBeNull()
    onHost(PORTAL_HOST)
    await userEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(await screen.findByRole('heading', { name: 'Sign in to the Portal' })).toBeInTheDocument()
  })

  it('takes a server without the route for the app’s host', async () => {
    api.getAuthConfig.mockRejectedValue(new ApiError(404, 'Not found'))
    open('/signin')
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument()
  })
})

describe('the Portal’s host, signed out', () => {
  beforeEach(() => onHost(PORTAL_HOST))

  it.each([
    ['/', '/portal/sign-in'],
    ['/signin', '/portal/sign-in'],
    ['/signin?switch=1', '/portal/sign-in?switch=1'],
    ['/login?next=%2Fissues', '/portal/sign-in?next=%2Fissues'],
    ['/create-account', '/portal/sign-in'],
    ['/setup', '/portal/sign-in'],
    ['/login/two-step', '/portal/sign-in'],
    ['/portal', expect.stringMatching(/^\/portal\/sign-in/)],
    ['/projects/5', expect.stringMatching(/^\/portal\/sign-in/)],
    ['/docs/guides/translation-portal', expect.stringMatching(/^\/portal\/sign-in/)],
  ])('leads from %s to the Portal’s sign-in page', async (from, to) => {
    open(from)
    expect(await screen.findByRole('heading', { name: 'Sign in to the Portal' })).toBeInTheDocument()
    expect(address()).toEqual(to)
  })

  it('stays on the sign-in form while the server has no organization yet', async () => {
    onHost({ ...PORTAL_HOST, setup_needed: true })
    open('/')
    expect(await screen.findByRole('button', { name: 'Email and password' })).toBeInTheDocument()
    expect(address()).toBe('/portal/sign-in')
  })

  // On these servers the app's host shows the page itself.
  it.each([
    ['/create-account', { password_signup_enabled: true, papers: TEST_PAPERS }],
    ['/setup', { setup_needed: true, setup_providers: [] }],
  ])('has no %s, also on a server that offers it', async (from, config) => {
    onHost({ portal_host: false, ...config })
    const { unmount } = open(from)
    expect(await screen.findByRole('heading', { level: 1 })).toBeInTheDocument()
    expect(address()).toBe(from)
    unmount()
    onHost({ ...PORTAL_HOST, ...config })
    open(from)
    expect(await screen.findByRole('heading', { name: 'Sign in to the Portal' })).toBeInTheDocument()
    expect(address()).toBe('/portal/sign-in')
  })

  it('has the forgot password page, which leads back', async () => {
    open('/forgot-password')
    expect(await screen.findByRole('link', { name: 'Back to sign in' })).toHaveAttribute('href', '/portal/sign-in')
  })
})

describe('the Portal’s host, codes', () => {
  const assign = vi.fn()
  beforeEach(() => {
    assign.mockReset()
    vi.stubGlobal('location', { ...window.location, origin: window.location.origin, assign })
  })
  const enterCode = async (button: string) => {
    await userEvent.type(await screen.findByTestId('two-step-code'), '123456')
    await userEvent.click(screen.getByRole('button', { name: button }))
  }

  it('comes back to the Portal’s sign-in page after the two-step code', async () => {
    onHost(PORTAL_HOST)
    api.passwordLogin.mockResolvedValue({ needs_two_step: true, challenge: 'c1' })
    api.twoStepLogin.mockResolvedValue({ token: 't', needs_org_selection: false })
    open('/signin')
    await userEvent.click(await screen.findByRole('button', { name: 'Email and password' }))
    await userEvent.type(screen.getByLabelText('Email'), 'ana@acme.test')
    await userEvent.type(screen.getByLabelText('Password'), 'A-long-passw0rd')
    await userEvent.click(screen.getByRole('button', { name: 'Sign in' }))
    await waitFor(() => expect(address()).toBe('/login/two-step'))
    expect(screen.getByRole('link', { name: 'Back to sign in' })).toHaveAttribute('href', '/portal/sign-in')
    await enterCode('Sign in')
    await waitFor(() => expect(assign).toHaveBeenCalledWith('/portal/sign-in'))
    expect(api.twoStepLogin).toHaveBeenCalledWith('c1', '123456')
  })

  it('comes back to the Portal’s sign-in page after the sign-up code', async () => {
    onHost({ ...PORTAL_HOST, password_signup_enabled: true, papers: TEST_PAPERS })
    api.requestSignupCode.mockResolvedValue({ signup_token: 's1' })
    api.verifySignupCode.mockResolvedValue({ token: 't', needs_org_selection: true })
    open('/portal/sign-in?create=1')
    await userEvent.click(await screen.findByRole('button', { name: 'Email and password' }))
    await userEvent.type(screen.getByLabelText('Your name'), 'Ana')
    await userEvent.type(screen.getByLabelText('Work email'), 'ana@acme.test')
    await userEvent.type(screen.getByLabelText('Password'), 'A-long-passw0rd')
    await userEvent.type(screen.getByLabelText('Repeat password'), 'A-long-passw0rd')
    await userEvent.click(screen.getByRole('button', { name: 'Send code' }))
    await enterCode('Create account')
    await waitFor(() => expect(assign).toHaveBeenCalledWith('/portal/sign-in'))
  })
})

describe('the Portal’s host, signed in', () => {
  beforeEach(() => onHost(PORTAL_HOST))

  it.each(['owner', 'admin', 'project_manager'])('gives an %s the Portal alone', async role => {
    signIn({ role })
    open('/')
    expect(await screen.findByText('Portal page')).toBeInTheDocument()
    expect(screen.getByTestId('portal-shell')).toBeInTheDocument()
    expect(address()).toBe('/portal')
    expect(menu()).toEqual(['Portal'])
  })

  it.each([
    '/portal/settings', '/projects', '/projects/5', '/projects/5/jobs/7/edit', '/projects/5/jobs/7/preview',
    '/tasks', '/memories', '/org/people', '/start', '/platform/orgs', '/debug',
  ])('leads an owner from %s to the Portal', async from => {
    signIn({ role: 'owner', is_platform_admin: true })
    open(from)
    expect(await screen.findByText('Portal page')).toBeInTheDocument()
    expect(address()).toBe('/portal')
  })

  it('warns no owner that the browser is not at the server’s address, as the app’s host does', async () => {
    api.getAppConfig.mockResolvedValue({ app_url: 'https://app.example.com' })
    signIn({ role: 'owner' })
    onHost({ portal_host: false })
    const { unmount } = open('/projects')
    expect(await screen.findByTestId('server-address-banner')).toBeInTheDocument()
    unmount()
    api.getAppConfig.mockClear()
    onHost(PORTAL_HOST)
    open('/portal')
    expect(await screen.findByText('Portal page')).toBeInTheDocument()
    await waitFor(() => expect(api.getAppConfig).toHaveBeenCalled())
    await act(async () => {})
    expect(screen.queryByTestId('server-address-banner')).toBeNull()
  })

  it('sends no owner to a waiting free trial, as the app’s host does', async () => {
    api.getStoreTermsStatus.mockResolvedValue({ ...TERMS, trial_waiting: true })
    signIn({ role: 'owner' })
    onHost({ portal_host: false })
    const { unmount } = open('/portal')
    await waitFor(() => expect(address()).toBe('/free-trial'))
    unmount()
    api.getStoreTermsStatus.mockClear()
    onHost(PORTAL_HOST)
    open('/portal')
    expect(await screen.findByText('Portal page')).toBeInTheDocument()
    // The menu has the account: from here on the trial's status would be asked.
    await screen.findByRole('button', { name: 'Ana — account menu' })
    expect(api.getStoreTermsStatus).not.toHaveBeenCalled()
    expect(address()).toBe('/portal')
  })

  it.each(['/', '/free-trial', '/start-trial'])('tells the owner of an organization whose trial waits to set it up in the app, from %s', async from => {
    signIn({ role: 'owner', org_pending: true, tenant_status: 'pending', trial_waiting: true })
    open(from)
    expect(await screen.findByRole('heading', { name: 'Acme is not set up yet' })).toBeInTheDocument()
    expect(address()).toBe('/awaiting-approval')
    expect(screen.queryByTestId('start-trial-submit')).toBeNull()
  })

  it('does not look for the organization in another region while it is under review', async () => {
    const US = { region: 'us', url: 'https://us.example.com' }
    onHost({ ...PORTAL_HOST, hosting_region: 'eu', hosting_instances: [US] })
    api.getOtherRegion.mockResolvedValue(US)
    signIn({ role: 'customer', org_pending: true, tenant_status: 'pending' })
    open('/awaiting-approval')
    expect(await screen.findByRole('heading', { name: 'Your organization is under review' })).toBeInTheDocument()
    expect(api.getOtherRegion).not.toHaveBeenCalled()
  })

  it('names no hosting and no region on the organization picker', async () => {
    onHost({ ...PORTAL_HOST, hosting_region: 'eu' })
    signIn({ needs_org_selection: true, tenant_id: null })
    open('/select-org')
    expect(await screen.findByRole('button', { name: /Acme/ })).toBeInTheDocument()
    expect(screen.queryByTestId('hosted-by')).toBeNull()
    expect(screen.queryByTestId('hosting-region')).toBeNull()
  })

  it('gives a customer their projects, the editor and the API', async () => {
    signIn({ role: 'customer' })
    const { unmount } = open('/projects')
    expect(await screen.findByText('Projects page')).toBeInTheDocument()
    expect(menu()).toEqual(['Portal', 'Projects', 'API'])
    unmount()
    open('/projects/5/jobs/7/edit')
    expect(await screen.findByText('Editor page')).toBeInTheDocument()
  })

  it.each([
    ['a linguist', { role: 'linguist' }],
    ['a vendor organization’s admin', { role: 'admin', tenant_kind: 'vendor' }],
    ['a vendor organization’s linguist', { role: 'linguist', tenant_kind: 'vendor' }],
  ])('tells %s that the Portal is not for them', async (_, me) => {
    signIn(me)
    open('/tasks')
    expect(await screen.findByRole('heading', { name: 'The Portal is not available for your role.' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Sign out' })).toBeInTheDocument()
    expect(screen.queryByTestId('nav-rail')).toBeNull()
    expect(screen.queryByRole('link')).toBeNull()
  })

  it('lets a linguist who is in another organization too open that one', async () => {
    signIn({ role: 'linguist' })
    api.listOrgs.mockResolvedValue([ORG, { ...ORG, tenant_id: 2, tenant_name: 'Example', role: 'customer' }])
    open('/')
    expect(await screen.findByRole('link', { name: 'Open another organization' })).toHaveAttribute('href', '/select-org')
  })

  it('takes a person with no organization to the Portal’s sign-in page, which says why', async () => {
    signIn({ needs_org_selection: true, tenant_id: null })
    api.listOrgs.mockResolvedValue([])
    api.joinPortal.mockRejectedValue(new ApiError(409, 'Off.', { error: { code: 'portal_off' } }))
    open('/')
    expect(await screen.findByRole('button', { name: 'Request access' })).toBeInTheDocument()
    expect(address()).toBe('/portal/sign-in')
  })
})

describe('the app’s host while the Portal has its own', () => {
  beforeEach(() => onHost(APP_HOST))

  it.each([
    ['/portal/sign-in', '/signin'],
    ['/portal/sign-in?create=1&next=%2Fissues', '/signin?create=1&next=%2Fissues'],
  ])('leads from %s to the app’s sign-in page, with no word of the Portal', async (from, to) => {
    open(from)
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument()
    expect(address()).toBe(to)
    expect(document.body).not.toHaveTextContent(/Portal/)
  })

  it('joins nobody to the Portal', async () => {
    signIn({ needs_org_selection: true, tenant_id: null, role: undefined, signup_blocked: 'domain_taken' })
    api.listOrgs.mockResolvedValue([])
    const replace = vi.fn()
    vi.stubGlobal('location', { ...window.location, replace })
    open('/portal/sign-in')
    // The app's sign-in page opens the app for whoever is signed in already.
    await waitFor(() => expect(replace).toHaveBeenCalledWith('/'))
    expect(api.joinPortal).not.toHaveBeenCalled()
  })

  it('keeps the Portal in the team’s menu', async () => {
    signIn({ role: 'owner' })
    open('/portal')
    expect(await screen.findByText('Portal page')).toBeInTheDocument()
    expect(menu()).toEqual(expect.arrayContaining(['Projects', 'Portal']))
  })
})

// A server without the field answers like one that says false.
describe.each([['false', { portal_host: false }], ['missing', {}]])('the app’s host (portal_host %s)', (_, config) => {
  beforeEach(() => onHost(config))

  it('sends a signed-out person to the page their browser remembers', async () => {
    const { unmount } = open('/projects')
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument()
    expect(address()).toMatch(/^\/signin/)
    unmount()
    rememberPortalSignIn(true)
    open('/projects')
    expect(await screen.findByRole('heading', { name: 'Sign in to the Portal' })).toBeInTheDocument()
    expect(address()).toMatch(/^\/portal\/sign-in/)
  })

  it('has the Portal’s sign-in page', async () => {
    open('/portal/sign-in')
    expect(await screen.findByRole('heading', { name: 'Sign in to the Portal' })).toBeInTheDocument()
    expect(address()).toBe('/portal/sign-in')
  })

  it('keeps the docs open to visitors', async () => {
    open('/docs')
    expect(await screen.findByText('Public docs')).toBeInTheDocument()
  })

  it('keeps the Portal in the team’s menu, with its settings', async () => {
    signIn({ role: 'owner' })
    open('/portal/settings')
    expect(await screen.findByText('Portal settings page')).toBeInTheDocument()
    expect(screen.queryByTestId('portal-shell')).toBeNull()
    expect(menu()).toEqual(expect.arrayContaining(['Projects', 'Tasks', 'Portal', 'Translation memories']))
  })

  it('leaves a linguist their tasks', async () => {
    signIn({ role: 'linguist' })
    open('/portal')
    await waitFor(() => expect(address()).toBe('/tasks'))
  })

  it('shows a customer with one host their Portal, projects and API', async () => {
    signIn({ role: 'customer' })
    open('/')
    expect(await screen.findByText('Portal page')).toBeInTheDocument()
    expect(menu()).toEqual(['Portal', 'Projects', 'API'])
  })

  // With two hosts, the server leaves customer memberships out here.
  it.each(['/', '/portal', '/projects'])('lets a person with no organization ask to join the team, from %s', async from => {
    signIn({ needs_org_selection: true, tenant_id: null, role: undefined, signup_blocked: 'domain_taken' })
    api.listOrgs.mockResolvedValue([])
    open(from)
    expect(await screen.findByRole('button', { name: 'Request to join' })).toBeInTheDocument()
    expect(address()).toMatch(/^\/create-org/)
    expect(document.body).not.toHaveTextContent(/Portal|customer/i)
    expect(api.joinPortal).not.toHaveBeenCalled()
  })
})
