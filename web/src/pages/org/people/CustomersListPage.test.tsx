import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import type { MemberFilters } from '@/api'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { customer, domainSettings } from './customer-test-fixtures'

const api = vi.hoisted(() => ({
  getOrgSettings: vi.fn(),
  listMembersPage: vi.fn(),
}))
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))
vi.mock('./PeopleInvites', () => ({
  PeopleInvites: ({ group, status }: { group: string; status: string }) => <p data-testid="people-invites">{group} {status}</p>,
}))

import { CustomersCard } from './CustomersListPage'

const own = customer(2, { name: 'Ola Own', portal_human: true })
const follows = customer(3, { name: 'Finn Follows', joined_via: 'domain' })
const ownAIOnly = customer(4, { name: 'Ada AIonly', portal_human: false, disabled_at: '2026-11-10T00:00:00Z', disabled_reason: 'offboarded' })

function renderList(url = '/org/people/customers') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[url]}>
        <Routes>
          <Route path="/org/people/customers" element={<CustomersCard />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  Object.values(api).forEach(f => f.mockReset())
  api.getOrgSettings.mockResolvedValue(domainSettings())
  api.listMembersPage.mockImplementation(async (filters: MemberFilters, _offset: number, limit: number) => {
    if (filters.joined_via === 'domain') return { data: [follows].slice(0, limit), total: 7 }
    return { data: [own, follows, ownAIOnly], total: 3 }
  })
})
afterEach(cleanup)

const rows = () => screen.getAllByTestId(/^customer-row-/).map(r => r.getAttribute('data-testid'))

describe('CustomersCard', () => {
  it('shows the customer defaults in one card above a list of people only', async () => {
    renderList()
    await screen.findByTestId('customer-row-2')
    await waitFor(() => expect(rows()).toEqual(['customer-row-2', 'customer-row-3', 'customer-row-4']))
    const card = screen.getByRole('region', { name: 'Customer defaults' })
    expect(card).toHaveAttribute('data-testid', 'customer-defaults')
    expect(within(card).getAllByRole('button', { name: 'Change defaults' })).toHaveLength(1)
    expect(within(card).getByRole('button', { name: 'Change defaults' })).toHaveAttribute('href', '/org/people/customers/domain')
    expect(within(card).getAllByTestId(/^customer-defaults-(domain|rights)$/).map(r => r.dataset.testid)).toEqual(['customer-defaults-domain', 'customer-defaults-rights'])
    const rights = within(card).getByTestId('customer-defaults-rights')
    expect(rights).toHaveTextContent('Human translation in the portal')
    expect(rights).toHaveTextContent('For every customer set to Default')
    expect(rights).toHaveTextContent('No, AI only')
    const domain = within(card).getByTestId('customer-defaults-domain')
    expect(domain).toHaveTextContent('Portal sign-up for @example.com')
    expect(domain).toHaveTextContent('Anyone with that email address can sign up on the Portal')
    expect(await within(domain).findByTestId('customer-domain-joined')).toHaveTextContent('On·7 joined')
    expect(screen.getByRole('table')).not.toContainElement(card)
    for (const name of ['Customer', 'Human translation', 'Joined']) {
      expect(screen.getByRole('columnheader', { name })).toBeInTheDocument()
    }
    expect(screen.queryByRole('columnheader', { name: 'Joined via' })).toBeNull()
    // Only customers are asked for.
    expect(api.listMembersPage).toHaveBeenCalledWith({ group: 'customer' }, 0, 10)
    expect(api.listMembersPage).toHaveBeenCalledWith({ group: 'customer', joined_via: 'domain' }, 0, 1)
  })

  it('counts every customer in the header, the search left out, and hides the count on the invites', async () => {
    api.listMembersPage.mockImplementation(async (filters: MemberFilters) =>
      filters.q ? { data: [own], total: 1 } : { data: [own, follows, ownAIOnly], total: 3 })
    renderList('/org/people/customers?cq=ola')
    expect(await screen.findByTestId('customers-total')).toHaveTextContent('3 customers')
    expect(api.listMembersPage).toHaveBeenCalledWith({ group: 'customer' }, 0, 1)
    cleanup()

    renderList('/org/people/customers?cstatus=pending')
    await screen.findByTestId('people-invites')
    expect(screen.queryByTestId('customers-total')).toBeNull()
  })

  it("shows each customer's human translation: their own, or the default, marked Default", async () => {
    renderList()
    await screen.findByTestId('customer-row-2')
    expect(screen.getByTestId('customer-rights-2')).toHaveAttribute('aria-label', 'AI and human translation')
    expect(screen.getByTestId('customer-rights-2')).toHaveTextContent('Yes')
    expect(screen.queryByTestId('customer-rights-default-2')).toBeNull()
    expect(screen.getByTestId('customer-rights-3')).toHaveAttribute('aria-label', 'AI translation only')
    expect(screen.getByTestId('customer-rights-default-3')).toHaveTextContent('Default')
    expect(screen.getByTestId('customer-rights-4')).toHaveAttribute('aria-label', 'AI translation only')
    expect(screen.queryByTestId('customer-rights-default-4')).toBeNull()
    expect(screen.getByTestId('customer-row-3')).toHaveTextContent(/Email domain·\d/)
    expect(within(screen.getByTestId('customer-row-4')).getByText('Disabled')).toBeInTheDocument()
  })

  it('gives a customer set to Default human translation when the default allows it', async () => {
    api.getOrgSettings.mockResolvedValue(domainSettings({ domain_portal_human: true }))
    renderList()
    await screen.findByTestId('customer-row-3')
    await waitFor(() => expect(screen.getByTestId('customer-rights-3')).toHaveAttribute('aria-label', 'AI and human translation'))
    expect(screen.getByTestId('customer-rights-4')).toHaveAttribute('aria-label', 'AI translation only')
  })

  it('says when sign-up through the domain is off', async () => {
    api.getOrgSettings.mockResolvedValue(domainSettings({ open_registration: false }))
    renderList()
    expect(await screen.findByTestId('customer-domain-joined')).toHaveTextContent('Off·7 joined')
  })

  it('shows no strip without a domain, and keeps it while searching', async () => {
    api.getOrgSettings.mockResolvedValue(domainSettings({ domain: null }))
    renderList()
    await screen.findByTestId('customer-row-2')
    expect(screen.queryByTestId('customer-defaults')).toBeNull()
    // No email domain, no default to follow: nobody is marked Default.
    expect(screen.queryByTestId('customer-rights-default-3')).toBeNull()
    cleanup()

    api.getOrgSettings.mockResolvedValue(domainSettings())
    renderList('/org/people/customers?cq=ola')
    await screen.findByTestId('customer-row-2')
    expect(api.listMembersPage).toHaveBeenCalledWith({ group: 'customer', q: 'ola' }, 0, 10)
    expect(await screen.findByTestId('customer-defaults')).toBeInTheDocument()
  })

  it('shows the invites for the pending or accepted status', async () => {
    renderList('/org/people/customers?cstatus=pending')
    expect(await screen.findByTestId('people-invites')).toHaveTextContent('customer pending')
    expect(screen.queryByTestId('customer-defaults')).toBeNull()
  })
})
