import { describe, it, expect, vi, beforeEach, afterEach, onTestFinished } from 'vitest'
import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { MemberFilters, OrgSettings } from '@/api'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { setPortalHost } from '@/lib/portal-host'
import { renderAtRoute, Where } from '@/test/router'
import { customer, domainSettings } from './customer-test-fixtures'

const api = vi.hoisted(() => ({
  getOrgSettings: vi.fn(),
  updateOrgSettings: vi.fn(),
  listMembersPage: vi.fn(),
}))
const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }))
vi.mock('sonner', () => ({ toast }))
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))
vi.mock('../OrgPageFrame', async () => (await import('@/test/people-page-mock')).orgFrameMock)
vi.mock('./TeamPage', async () => (await import('@/test/people-page-mock')).peopleCardsMock)
vi.mock('./VendorsPage', async () => (await import('@/test/people-page-mock')).peopleCardsMock)
vi.mock('./CustomersListPage', async (importOriginal) => ({
  ...(await importOriginal<object>()), ...(await import('@/test/people-page-mock')).peopleCardsMock,
}))

import CustomerDomainPage from './CustomerDomainPage'

/** The domain window, and the Customers list its Save goes back to. */
function renderPage(search = '') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[`/org/people/customers/domain${search}`]}>
        <Routes>
          <Route path="/org/people/customers/domain" element={<CustomerDomainPage />} />
          <Route path="/org/people/customers" element={<p data-testid="customers-list" />} />
        </Routes>
        <Where path />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  Object.values(api).forEach(f => f.mockReset())
  Object.values(toast).forEach(f => f.mockReset())
  let stored = domainSettings()
  api.getOrgSettings.mockImplementation(async () => stored)
  api.updateOrgSettings.mockImplementation(async (change: Partial<OrgSettings>) => (stored = { ...stored, ...change }))
  api.listMembersPage.mockImplementation(async (filters: MemberFilters) => filters.joined_via === 'domain'
    ? { data: [customer(3, { name: 'Finn Follows', joined_via: 'domain' }), customer(5, { joined_via: 'domain', portal_human: true })], total: 2 }
    : { data: [], total: 0 })
})
afterEach(cleanup)

describe('CustomerDomainPage', () => {
  it('names the domain in the dialog title and lists who joined through it, with their rights', async () => {
    renderPage()
    expect(await screen.findByRole('dialog', { name: 'Everyone at @example.com' })).toBeInTheDocument()
    expect(await screen.findByTestId('domain-customer-row-3')).toHaveTextContent('Finn Follows')
    expect(screen.getByTestId('domain-customer-rights-3')).toHaveAttribute('aria-label', 'AI translation only')
    expect(screen.getByTestId('domain-customer-rights-5')).toHaveAttribute('aria-label', 'AI and human translation')
    expect(api.listMembersPage).toHaveBeenCalledWith({ group: 'customer', joined_via: 'domain' }, 0, 10)
  })

  it.each([
    ['this address', undefined, window.location.origin],
    ['the Portal’s own host', 'https://portal.example.com', 'https://portal.example.com'],
  ])('says that customers sign in at %s', async (_, portalUrl, origin) => {
    setPortalHost(false, portalUrl)
    onTestFinished(() => setPortalHost(false))
    renderPage()
    expect(await screen.findByText(`${origin}/portal/sign-in`)).toBeInTheDocument()
  })

  it('pages who joined through the domain apart from the Team list behind the dialog', async () => {
    // The Team list behind the dialog owns `page`; this list must not follow it.
    renderAtRoute(<CustomerDomainPage />, { url: '/org/people/customers/domain?page=3&dpage=2', path: '/org/people/customers/domain' })
    await waitFor(() => expect(api.listMembersPage).toHaveBeenCalledWith({ group: 'customer', joined_via: 'domain' }, 10, 10))
    expect(api.listMembersPage).not.toHaveBeenCalledWith({ group: 'customer', joined_via: 'domain' }, 20, 10)
  })

  const save = () => screen.getByTestId('customer-domain-save')

  it('holds a switch change until the footer Save, then goes back to the Customers list as it was', async () => {
    renderPage('?cq=ola')
    const open = await screen.findByTestId('customer-domain-open')
    // The switch decides who may join; customers who already joined keep their access.
    expect(open).toHaveAccessibleName('Anyone at @example.com can sign up on the Portal')
    expect(open).toHaveAttribute('aria-checked', 'true')
    // One Save, in the window's footer; nothing to save until something changes.
    expect(save().closest('[data-slot="dialog-footer"]')).not.toBeNull()
    expect(save()).toHaveAttribute('aria-disabled', 'true')
    await userEvent.click(open)
    expect(screen.getByTestId('customer-domain-open')).toHaveAttribute('aria-checked', 'false')
    expect(api.updateOrgSettings).not.toHaveBeenCalled()
    await userEvent.click(save())
    await waitFor(() => expect(api.updateOrgSettings).toHaveBeenCalledWith({ open_registration: false }))
    expect(await screen.findByTestId('customers-list')).toBeInTheDocument()
    expect(screen.getByTestId('where').textContent).toBe('/org/people/customers?cq=ola')
    expect(toast.success).toHaveBeenCalledWith('Portal sign-up is off for @example.com. Customers who joined keep their access.')
  })

  it('sets the default rights in their own card, the same rows as a customer, saved with the footer Save', async () => {
    renderPage()
    const card = await screen.findByRole('region', { name: 'Default portal rights' })
    expect(card).toHaveTextContent('For every customer set to Default.')
    expect(within(card).getByTestId('customer-rights-ai')).toHaveTextContent('AI translationAlways available')
    expect(within(card).getByTestId('customer-rights-human')).toHaveTextContent('Human translation')
    const human = within(card).getByTestId('customer-domain-human')
    expect(human.querySelector('[aria-checked="true"]')).toHaveTextContent('No')
    // The email domain card only says who may join.
    expect(screen.getByRole('region', { name: /^Portal sign-up/ })).not.toContainElement(human)
    await userEvent.click(within(human).getByTestId('customer-domain-human-yes'))
    expect(human.querySelector('[aria-checked="true"]')).toHaveTextContent('Yes')
    expect(api.updateOrgSettings).not.toHaveBeenCalled()
    await userEvent.click(save())
    await waitFor(() => expect(api.updateOrgSettings).toHaveBeenCalledWith({ domain_portal_human: true }))
    expect(await screen.findByTestId('customers-list')).toBeInTheDocument()
  })

  it('saves both changes in one request, with a toast for each', async () => {
    renderPage()
    await userEvent.click(await screen.findByTestId('customer-domain-open'))
    await userEvent.click(screen.getByTestId('customer-domain-human-yes'))
    await userEvent.click(save())
    await waitFor(() => expect(api.updateOrgSettings).toHaveBeenCalledTimes(1))
    expect(api.updateOrgSettings).toHaveBeenCalledWith({ open_registration: false, domain_portal_human: true })
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith(
      'Portal sign-up is off for @example.com. Customers who joined keep their access. Customers set to Default can order human translation too.',
    ))
  })

  it('ends each sentence of a two-change toast with a full stop', async () => {
    api.getOrgSettings.mockResolvedValueOnce(domainSettings({ open_registration: false, domain_portal_human: true }))
    renderPage()
    const open = await screen.findByTestId('customer-domain-open')
    expect(open).toHaveAttribute('aria-checked', 'false')
    await userEvent.click(open)
    await userEvent.click(screen.getByTestId('customer-domain-human-no'))
    await userEvent.click(save())
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith(
      'Portal sign-up is on for @example.com. Customers set to Default can order AI translation only.',
    ))
  })

  it('changing a value back leaves nothing to save', async () => {
    renderPage()
    const open = await screen.findByTestId('customer-domain-open')
    await userEvent.click(open)
    expect(save()).not.toHaveAttribute('aria-disabled', 'true')
    await userEvent.click(open)
    expect(save()).toHaveAttribute('aria-disabled', 'true')
  })

  it('says the organization has no domain, with nothing to switch', async () => {
    api.getOrgSettings.mockResolvedValue(domainSettings({ domain: null }))
    renderPage()
    expect(await screen.findByText('Your organization has no email domain, so nobody joins through it. Customers join by invitation.')).toBeVisible()
    expect(screen.getByRole('dialog', { name: 'Email domain' })).toBeInTheDocument()
    expect(screen.queryByTestId('customer-domain-open')).toBeNull()
    expect(api.listMembersPage).not.toHaveBeenCalled()
  })
})
