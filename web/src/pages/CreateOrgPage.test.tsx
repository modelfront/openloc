import { describe, it, expect, vi, beforeEach } from 'vitest'
import { act, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { Org, UserProfile } from '../api'
import { TEST_PAPERS } from '../test/fixtures/papers'

const listOrgs = vi.fn()
const getMe = vi.fn()
const createOrg = vi.fn()
const requestToJoin = vi.fn()
const logout = vi.fn()
const HOSTED = { google_enabled: false, microsoft_enabled: false, dev_login_enabled: false, hosting_region: 'eu', papers: TEST_PAPERS }
const getAuthConfig = vi.fn()
const getOtherRegion = vi.fn()
const US = { region: 'us', url: 'https://us.openloc.example' }
vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api')
  return {
    ...actual,
    listOrgs: () => listOrgs(),
    getMe: () => getMe(),
    createOrg: (...args: unknown[]) => createOrg(...args),
    requestToJoin: () => requestToJoin(),
    logout: () => logout(),
    getAuthConfig: () => getAuthConfig(),
    getOtherRegion: () => getOtherRegion(),
  }
})

import { ApiError } from '../api'
import CreateOrgPage from './CreateOrgPage'
import OrgPicker from './OrgPicker'

const ME: UserProfile = { id: 1, email: 'ana@taken.test', name: 'Ana', needs_org_selection: true }

function Address() {
  const { pathname, search } = useLocation()
  return <p data-testid="address">{pathname + search}</p>
}

function renderPage(url = '/create-org') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[url]}>
    <Address />
    <Routes>
      <Route path="/create-org" element={<CreateOrgPage />} />
      <Route path="/select-org" element={<OrgPicker />} />
    </Routes>
  </MemoryRouter></QueryClientProvider>)
}

beforeEach(() => {
  listOrgs.mockReset().mockResolvedValue([])
  getMe.mockReset()
  createOrg.mockReset()
  requestToJoin.mockReset()
  logout.mockReset()
  getOtherRegion.mockReset().mockResolvedValue(null)
  getAuthConfig.mockReset().mockResolvedValue(HOSTED)
})

describe('CreateOrgPage', () => {
  it('is where the org picker sends a person with no organization, with the page to open', async () => {
    getMe.mockResolvedValue(ME)
    renderPage('/select-org?next=%2Fprojects')
    expect(await screen.findByRole('heading', { name: 'Create your organization' })).toBeInTheDocument()
    expect(await screen.findByTestId('hosting-region')).toHaveTextContent('Your data is stored in the EU data region.')
    expect(screen.getByTestId('address')).toHaveTextContent(/^\/create-org\?next=%2Fprojects$/)
  })

  it('sends a person who has an organization to the org picker', async () => {
    const org: Org = { tenant_id: 1, tenant_name: 'Acme', tenant_slug: 'acme', role: 'owner', tenant_kind: 'customer', client_org_name: null, disabled_at: null, disabled_reason: null }
    listOrgs.mockResolvedValue([org])
    getMe.mockResolvedValue(ME)
    renderPage()
    expect(await screen.findByRole('button', { name: /Acme/ })).toBeInTheDocument()
    expect(screen.getByTestId('address')).toHaveTextContent(/^\/select-org$/)
    expect(screen.queryByRole('button', { name: 'Create organization' })).toBeNull()
  })

  it('signs out on the way to another account, and offers no change of the sign-in email', async () => {
    getMe.mockResolvedValue(ME)
    renderPage()
    await userEvent.click(await screen.findByRole('button', { name: 'Switch account' }))
    expect(logout).toHaveBeenCalledOnce()
    expect(screen.queryByRole('button', { name: 'Sign out' })).toBeNull()
    expect(screen.queryByTestId('org-picker-change-email')).toBeNull()
  })

  it('offers a person whose domain has an organization to ask its admins, with no create form', async () => {
    getMe.mockResolvedValue({ ...ME, signup_blocked: 'domain_taken' })
    renderPage()
    expect(await screen.findByRole('heading', { name: 'Looks like your team’s already on OpenLoc.' })).toBeInTheDocument()
    expect(screen.getByTestId('join-org')).toHaveTextContent(/^There is already a taken\.test organization on OpenLoc\.$/)
    expect(screen.getByRole('button', { name: 'Request to join' })).toBeEnabled()
    expect(screen.getByTestId('join-org-note')).toHaveTextContent('Notifies the admins. They decide who joins.')
    expect(screen.getByTestId('org-picker-email')).toHaveTextContent(/^ana@taken\.test$/)
    expect(screen.queryByTestId('org-picker-change-email')).toBeNull()
    expect(screen.getByRole('button', { name: 'Switch account' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Create organization' })).toBeNull()
    expect(screen.queryByRole('heading', { name: 'Create your organization' })).toBeNull()
  })

  it('sends the request, then says it is sent and what comes next', async () => {
    getMe.mockResolvedValue({ ...ME, signup_blocked: 'domain_taken' })
    requestToJoin.mockResolvedValue(undefined)
    renderPage()
    await userEvent.click(await screen.findByRole('button', { name: 'Request to join' }))
    expect(requestToJoin).toHaveBeenCalledOnce()
    expect(await screen.findByTestId('join-request-sent')).toHaveTextContent('Request sent')
    expect(screen.queryByRole('button', { name: 'Request to join' })).toBeNull()
    expect(screen.getByTestId('join-org-note')).toHaveTextContent('You’ll get an email when an admin approves your request.')
  })

  it('remembers a request sent in the last day', async () => {
    getMe.mockResolvedValue({ ...ME, signup_blocked: 'domain_taken', join_requested_at: new Date(Date.now() - 60 * 60 * 1000).toISOString() })
    renderPage()
    expect(await screen.findByTestId('join-request-sent')).toHaveTextContent('Request sent')
    expect(screen.queryByRole('button', { name: 'Request to join' })).toBeNull()
    expect(requestToJoin).not.toHaveBeenCalled()
  })

  it('offers to ask again once a day has passed', async () => {
    getMe.mockResolvedValue({ ...ME, signup_blocked: 'domain_taken', join_requested_at: new Date(Date.now() - 25 * 60 * 60 * 1000).toISOString() })
    renderPage()
    expect(await screen.findByRole('button', { name: 'Request to join' })).toBeEnabled()
  })

  it('says why a request was refused', async () => {
    getMe.mockResolvedValue({ ...ME, signup_blocked: 'domain_taken' })
    requestToJoin.mockRejectedValue(new ApiError(409, 'You already belong to this organization.', { error: { code: 'already_member' } }))
    renderPage()
    await userEvent.click(await screen.findByRole('button', { name: 'Request to join' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('You already belong to this organization.')
  })

  it.each(['domain_pending', 'domain_trial_waiting'] as const)('offers the same request while the organization is %s', async (block) => {
    getMe.mockResolvedValue({ ...ME, signup_blocked: block })
    renderPage()
    expect(await screen.findByRole('heading', { name: 'Looks like your team’s already on OpenLoc.' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Request to join' })).toBeEnabled()
  })

  it('links to our team by email on a server we host, with no subject filled in', async () => {
    getMe.mockResolvedValue({ ...ME, signup_blocked: 'domain_taken' })
    renderPage()
    const contact = await screen.findByRole('link', { name: 'Contact the OpenLoc team' })
    expect(contact).toHaveAttribute('href', 'mailto:support@openloc.com')
  })

  it('has no link to our team on a server someone else runs', async () => {
    getAuthConfig.mockResolvedValue({ google_enabled: false, microsoft_enabled: false, dev_login_enabled: false, papers: [] })
    getMe.mockResolvedValue({ ...ME, signup_blocked: 'domain_taken' })
    renderPage()
    await screen.findByRole('button', { name: 'Request to join' })
    expect(screen.queryByTestId('contact-team')).toBeNull()
  })

  it('links to openloc.com above the card, and to each paper in a footer named OpenLoc', async () => {
    getMe.mockResolvedValue(ME)
    renderPage()
    const footer = await screen.findByRole('contentinfo')
    expect(footer).toHaveTextContent(/^OpenLoc ?Store Terms/)
    expect(within(footer).getAllByRole('link').map(a => a.getAttribute('href'))).toEqual(TEST_PAPERS.map(p => p.url))
    expect(screen.getByRole('link', { name: 'OpenLoc' })).toHaveAttribute('href', 'https://openloc.com')
  })

  it('a page that cannot find out who is signed in still offers Sign out', async () => {
    getMe.mockRejectedValue(new Error('offline'))
    renderPage()
    await screen.findByRole('button', { name: 'Retry' })
    expect(screen.getByRole('button', { name: 'Sign out' })).toBeInTheDocument()
  })

  it('sends the person to our team when the organization is turned off, since nobody in it can invite', async () => {
    getMe.mockResolvedValue({ ...ME, signup_blocked: 'domain_inactive' })
    renderPage()
    expect(await screen.findByRole('heading', { name: 'Your organization is not active' })).toBeInTheDocument()
    expect(screen.getByTestId('join-org')).toHaveTextContent('The organization for taken.test isn’t currently available. If you think this is a mistake, contact our team.')
    expect(screen.queryByRole('button', { name: 'Request to join' })).toBeNull()
    expect(screen.getByRole('link', { name: 'Contact the OpenLoc team' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Create organization' })).toBeNull()
  })

  it('offers to create the organization when the domain has none', async () => {
    getMe.mockResolvedValue(ME)
    renderPage()
    expect(await screen.findByRole('button', { name: 'Create organization' })).toBeInTheDocument()
    expect(screen.queryByTestId('join-org')).toBeNull()
  })

  it.each([undefined, 'domain_pending', 'domain_trial_waiting', 'domain_inactive'] as const)('sends a person whose organization is in another region there (here: %s)', async (block) => {
    getAuthConfig.mockResolvedValue({ ...HOSTED, hosting_instances: [US] })
    getMe.mockResolvedValue({ ...ME, signup_blocked: block })
    getOtherRegion.mockResolvedValue(US)
    renderPage()
    expect(await screen.findByRole('heading', { name: 'Looking for your team?' })).toBeInTheDocument()
    expect(screen.getByTestId('other-region')).toHaveTextContent(/^Your organization is on US hosting\. Sign in or create an account there with your work email\.$/)
    expect(screen.getByRole('link', { name: 'Switch to US' })).toHaveAttribute('href', US.url)
    expect(screen.getByRole('link', { name: 'Contact the OpenLoc team' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Create organization' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Request to join' })).toBeNull()
  })

  it('asks about no other region when the organization here is active', async () => {
    getAuthConfig.mockResolvedValue({ ...HOSTED, hosting_instances: [US] })
    getMe.mockResolvedValue({ ...ME, signup_blocked: 'domain_taken' })
    renderPage()
    expect(await screen.findByRole('button', { name: 'Request to join' })).toBeInTheDocument()
    expect(getOtherRegion).not.toHaveBeenCalled()
  })

  it('asks about no other region on a server that links to none', async () => {
    getMe.mockResolvedValue(ME)
    renderPage()
    expect(await screen.findByRole('button', { name: 'Create organization' })).toBeInTheDocument()
    expect(getOtherRegion).not.toHaveBeenCalled()
  })

  it('offers the create form when the other regions cannot be checked', async () => {
    getAuthConfig.mockResolvedValue({ ...HOSTED, hosting_instances: [US] })
    getMe.mockResolvedValue(ME)
    getOtherRegion.mockRejectedValue(new ApiError(503, 'We could not check the other regions.'))
    renderPage()
    expect(await screen.findByRole('button', { name: 'Create organization' })).toBeInTheDocument()
  })

  it('never shows the create form while it checks the other regions', async () => {
    getAuthConfig.mockResolvedValue({ ...HOSTED, hosting_instances: [US] })
    getMe.mockResolvedValue(ME)
    getOtherRegion.mockReturnValue(new Promise(() => {}))
    renderPage()
    await vi.waitFor(() => expect(getOtherRegion).toHaveBeenCalled())
    expect(screen.queryByRole('heading')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Create organization' })).toBeNull()
  })

  it('switches to the other region when the server refuses the organization for it', async () => {
    getAuthConfig.mockResolvedValue({ ...HOSTED, hosting_instances: [US] })
    getMe.mockResolvedValue(ME)
    createOrg.mockRejectedValue(new ApiError(409, 'Your organization is on US hosting.', { error: { code: 'other_region' } }))
    renderPage()
    await userEvent.click(await screen.findByTestId('accept-papers'))
    getOtherRegion.mockResolvedValue(US)
    await userEvent.click(screen.getByRole('button', { name: 'Create organization' }))
    expect(await screen.findByRole('link', { name: 'Switch to US' })).toBeInTheDocument()
  })

  it('shows no heading before it knows whether the person has an organization', async () => {
    listOrgs.mockReturnValue(new Promise(() => {}))
    getMe.mockResolvedValue({ ...ME, signup_blocked: 'domain_taken' })
    renderPage()
    await act(async () => { await Promise.resolve() })
    expect(screen.queryByRole('heading')).toBeNull()
  })

  it('never shows the create form or its heading before it knows about the domain', async () => {
    let answer: (me: UserProfile) => void = () => {}
    getMe.mockReturnValue(new Promise<UserProfile>(resolve => { answer = resolve }))
    renderPage()
    await act(async () => { await Promise.resolve() })
    expect(listOrgs).toHaveBeenCalled()
    expect(screen.queryByRole('button', { name: 'Create organization' })).toBeNull()
    expect(screen.queryByRole('heading', { name: 'Create your organization' })).toBeNull()
    await act(async () => { answer({ ...ME, signup_blocked: 'domain_taken' }) })
    expect(await screen.findByTestId('join-org')).toBeInTheDocument()
  })

  it('offers a retry, never the create form, when it cannot find out about the domain', async () => {
    getMe.mockRejectedValue(new Error('offline'))
    renderPage()
    const retry = await screen.findByRole('button', { name: 'Retry' })
    expect(screen.queryByRole('button', { name: 'Create organization' })).toBeNull()
    getMe.mockResolvedValue({ ...ME, signup_blocked: 'domain_taken' })
    await userEvent.click(retry)
    expect(await screen.findByTestId('join-org')).toBeInTheDocument()
  })

  it('switches to the page when someone else took the domain while the form was open', async () => {
    getMe.mockResolvedValue(ME)
    createOrg.mockRejectedValue(new ApiError(409, 'An organization for taken.test already exists.', { error: { code: 'domain_taken' } }))
    renderPage()
    await userEvent.click(await screen.findByTestId('accept-papers'))
    getMe.mockResolvedValue({ ...ME, signup_blocked: 'domain_pending' })
    await userEvent.click(screen.getByRole('button', { name: 'Create organization' }))
    expect(await screen.findByRole('heading', { name: 'Looks like your team’s already on OpenLoc.' })).toBeInTheDocument()
  })
})
