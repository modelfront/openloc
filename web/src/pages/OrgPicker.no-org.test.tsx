import { describe, it, expect, vi, beforeEach } from 'vitest'
import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { UserProfile } from '../api'

const listOrgs = vi.fn()
const getMe = vi.fn()
const createOrg = vi.fn()
vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api')
  return {
    ...actual,
    listOrgs: () => listOrgs(),
    getMe: () => getMe(),
    createOrg: (...args: unknown[]) => createOrg(...args),
    getAuthConfig: () => Promise.resolve({ google_enabled: false, dev_login_enabled: false }),
  }
})

import { ApiError } from '../api'
import OrgPicker from './OrgPicker'

const ME: UserProfile = { id: 1, email: 'ana@taken.test', name: 'Ana', needs_org_selection: true }

function renderPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(<QueryClientProvider client={qc}><MemoryRouter><OrgPicker /></MemoryRouter></QueryClientProvider>)
}

beforeEach(() => {
  listOrgs.mockReset().mockResolvedValue([])
  getMe.mockReset()
  createOrg.mockReset()
})

describe('OrgPicker for a person with no organization', () => {
  it('sends a person whose domain has an organization to an admin, with no create form', async () => {
    getMe.mockResolvedValue({ ...ME, signup_blocked: 'domain_taken' })
    renderPage()
    expect(await screen.findByRole('heading', { name: 'Ask an admin to invite you' })).toBeInTheDocument()
    expect(screen.getByTestId('ask-admin')).toHaveTextContent('taken.test already has an organization on OpenLoc. Ask one of its admins for an invite. You’ll get an email when they invite you.')
    expect(screen.getByTestId('org-picker-email')).toHaveTextContent('ana@taken.test')
    expect(screen.getByTestId('org-picker-change-email')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Sign out' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Create organization' })).toBeNull()
    expect(screen.queryByRole('heading', { name: 'Choose an organization' })).toBeNull()
  })

  it('says the organization is under review while it waits for approval', async () => {
    getMe.mockResolvedValue({ ...ME, signup_blocked: 'domain_pending' })
    renderPage()
    expect(await screen.findByRole('heading', { name: 'Your organization is under review' })).toBeInTheDocument()
    expect(screen.getByTestId('ask-admin')).toHaveTextContent('Someone from taken.test already created an organization. Once our team approves it, ask them to invite you. You’ll get an email when they invite you.')
    expect(screen.queryByRole('button', { name: 'Create organization' })).toBeNull()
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
    expect(screen.queryByRole('heading', { name: 'Choose an organization' })).toBeNull()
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
    const create = await screen.findByRole('button', { name: 'Create organization' })
    getMe.mockResolvedValue({ ...ME, signup_blocked: 'domain_pending' })
    await userEvent.click(create)
    expect(await screen.findByRole('heading', { name: 'Your organization is under review' })).toBeInTheDocument()
  })
})
