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
const logout = vi.fn()
vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api')
  return {
    ...actual,
    listOrgs: () => listOrgs(),
    getMe: () => getMe(),
    createOrg: (...args: unknown[]) => createOrg(...args),
    logout: () => logout(),
    getAuthConfig: () => Promise.resolve({ google_enabled: false, microsoft_enabled: false, dev_login_enabled: false, hosting_region: 'eu', papers: TEST_PAPERS }),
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
  logout.mockReset()
})

describe('CreateOrgPage', () => {
  it('is where the org picker sends a person with no organization, with the page to open', async () => {
    getMe.mockResolvedValue(ME)
    renderPage('/select-org?next=%2Fprojects')
    expect(await screen.findByRole('heading', { name: 'Create your organization' })).toBeInTheDocument()
    expect(await screen.findByTestId('hosting-region')).toHaveTextContent('You’re on EU hosting. Your data is stored in the EU.')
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

  it('sends a person whose domain has an organization to an admin, with no create form', async () => {
    getMe.mockResolvedValue({ ...ME, signup_blocked: 'domain_taken' })
    renderPage()
    expect(await screen.findByRole('heading', { name: 'Ask an admin to invite you' })).toBeInTheDocument()
    expect(screen.getByTestId('ask-admin')).toHaveTextContent('taken.test already has an organization on OpenLoc. Ask one of its admins for an invite. You’ll get an email when they invite you.')
    expect(screen.getByTestId('org-picker-email')).toHaveTextContent(/^ana@taken\.test$/)
    expect(screen.queryByTestId('org-picker-change-email')).toBeNull()
    expect(screen.getByRole('button', { name: 'Switch account' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Create organization' })).toBeNull()
    expect(screen.queryByRole('heading', { name: 'Create your organization' })).toBeNull()
  })

  it('says the organization is under review while it waits for approval', async () => {
    getMe.mockResolvedValue({ ...ME, signup_blocked: 'domain_pending' })
    renderPage()
    expect(await screen.findByRole('heading', { name: 'Your organization is under review' })).toBeInTheDocument()
    expect(screen.getByTestId('ask-admin')).toHaveTextContent('Someone from taken.test already created an organization. Once our team approves it, ask them to invite you. You’ll get an email when they invite you.')
    expect(screen.queryByRole('button', { name: 'Create organization' })).toBeNull()
  })

  it('sends a coworker to whoever created the organization while its trial has not started', async () => {
    getMe.mockResolvedValue({ ...ME, signup_blocked: 'domain_trial_waiting' })
    renderPage()
    expect(await screen.findByRole('heading', { name: 'Your organization is almost ready' })).toBeInTheDocument()
    expect(screen.getByTestId('ask-admin')).toHaveTextContent('Someone from taken.test already created an organization. Ask them to start its trial and invite you. You’ll get an email when they invite you.')
    expect(screen.queryByText(/under review/)).toBeNull()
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
    expect(screen.getByTestId('ask-admin')).toHaveTextContent('The organization for taken.test isn’t currently available. If you think this is a mistake, contact our team.')
    expect(screen.getByTestId('ask-admin')).not.toHaveTextContent('invite')
    expect(screen.queryByRole('button', { name: 'Create organization' })).toBeNull()
  })

  it('offers to create the organization when the domain has none', async () => {
    getMe.mockResolvedValue(ME)
    renderPage()
    expect(await screen.findByRole('button', { name: 'Create organization' })).toBeInTheDocument()
    expect(screen.queryByTestId('ask-admin')).toBeNull()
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
    expect(await screen.findByTestId('ask-admin')).toBeInTheDocument()
  })

  it('offers a retry, never the create form, when it cannot find out about the domain', async () => {
    getMe.mockRejectedValue(new Error('offline'))
    renderPage()
    const retry = await screen.findByRole('button', { name: 'Retry' })
    expect(screen.queryByRole('button', { name: 'Create organization' })).toBeNull()
    getMe.mockResolvedValue({ ...ME, signup_blocked: 'domain_taken' })
    await userEvent.click(retry)
    expect(await screen.findByTestId('ask-admin')).toBeInTheDocument()
  })

  it('switches to the page when someone else took the domain while the form was open', async () => {
    getMe.mockResolvedValue(ME)
    createOrg.mockRejectedValue(new ApiError(409, 'An organization for taken.test already exists.', { error: { code: 'domain_taken' } }))
    renderPage()
    await userEvent.click(await screen.findByTestId('accept-papers'))
    getMe.mockResolvedValue({ ...ME, signup_blocked: 'domain_pending' })
    await userEvent.click(screen.getByRole('button', { name: 'Create organization' }))
    expect(await screen.findByRole('heading', { name: 'Your organization is under review' })).toBeInTheDocument()
  })
})
