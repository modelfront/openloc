import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import type { MemberFilters, UserProfile } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { Where } from '@/test/router'
import { customer, domainSettings } from './customer-test-fixtures'
import { vendorOrg } from './vendor-test-fixtures'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)

const api = vi.hoisted(() => ({
  getMe: vi.fn(),
  listMembersPage: vi.fn(),
  getMemberFacets: vi.fn(),
  listInvites: vi.fn(),
  listAcceptedInvites: vi.fn(),
  listLinguistsWithoutPairs: vi.fn(),
  listLanguages: vi.fn(),
  listVendorOrgs: vi.fn(),
  getVendorOrgFacets: vi.fn(),
  getOrgSettings: vi.fn(),
}))
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))

import PeoplePage, { PersonDialog } from './PeoplePage'

const CUSTOMER_OWNER: Partial<UserProfile> = { id: 1, role: 'owner', tenant_kind: 'customer', tenant_name: 'Example Org' }
const VENDOR_ADMIN: Partial<UserProfile> = {
  id: 1, role: 'admin', tenant_kind: 'vendor', tenant_name: 'Acme Vendors', client_org_name: 'Example Org',
}

/** A window over the People page, as each person, vendor or the domain opens. */
const personWindow = <PersonDialog title="Window"><p data-testid="window-body" /></PersonDialog>

function renderPage(url = '/org/people') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[url]}>
        <Routes>
          <Route path="/org/people" element={<PeoplePage />} />
          <Route path="/org/people/team/:userId" element={personWindow} />
          <Route path="/org/people/vendors/:vendorId" element={personWindow} />
          <Route path="/org/people/customers/domain" element={personWindow} />
          <Route path="/org/people/customers/:userId" element={personWindow} />
        </Routes>
        <Where path />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return qc
}

/** The member lists asked for one group, each call's filters. */
const membersAsked = (group: MemberFilters['group']) =>
  api.listMembersPage.mock.calls.map(([f]) => f as MemberFilters).filter(f => f.group === group && !f.joined_via)

beforeEach(() => {
  Object.values(api).forEach(f => f.mockReset())
  localStorage.clear()
  api.getMe.mockResolvedValue(CUSTOMER_OWNER)
  api.listMembersPage.mockImplementation(async (filters: MemberFilters) =>
    filters.group === 'customer' ? { data: [customer(2)], cursor: 1, has_more: false, total: 1 } : { data: [], cursor: 0, has_more: false, total: 0 })
  api.getMemberFacets.mockResolvedValue({ roles: ['owner', 'admin'], sources: [], targets: [] })
  api.listInvites.mockResolvedValue([])
  api.listAcceptedInvites.mockResolvedValue({ data: [], cursor: 0, has_more: false, total: 0 })
  api.listLinguistsWithoutPairs.mockResolvedValue({ total: 0, members: [] })
  api.listLanguages.mockResolvedValue([])
  api.listVendorOrgs.mockResolvedValue({ data: [], cursor: 0, has_more: false, total: 0 })
  api.getVendorOrgFacets.mockResolvedValue({ sources: [], targets: [] })
  api.getOrgSettings.mockResolvedValue(domainSettings())
})

describe('PeoplePage', () => {
  it('shows the Team, Vendors and Customers cards on one page, in that order', async () => {
    renderPage()
    await screen.findByRole('heading', { name: 'Customers' })
    expect(screen.getAllByRole('heading', { level: 2 }).map(h => h.textContent))
      .toEqual(expect.arrayContaining(['Team', 'Vendors', 'Customers']))
    const titles = ['Team', 'Vendors', 'Customers'].map(name => screen.getByRole('heading', { name }))
    // Stacked in that order.
    expect(titles[0].compareDocumentPosition(titles[1]) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(titles[1].compareDocumentPosition(titles[2]) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('in a vendor org shows only the team', async () => {
    api.getMe.mockResolvedValue(VENDOR_ADMIN)
    const qc = renderPage()
    // The Team card shows before the profile loads: assert once it loaded.
    await waitFor(() => expect(qc.getQueryState(queryKeys.auth.me)?.status).toBe('success'))
    expect(await screen.findByRole('heading', { name: 'Team' })).toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: 'Vendors' })).toBeNull()
    expect(screen.queryByRole('heading', { name: 'Customers' })).toBeNull()
    expect(api.listVendorOrgs).not.toHaveBeenCalled()
    expect(membersAsked('customer')).toEqual([])
  })

  it("keeps each card's search to itself", async () => {
    const user = userEvent.setup()
    renderPage('/org/people?cq=ola')
    await waitFor(() => expect(membersAsked('customer')).toContainEqual({ group: 'customer', q: 'ola' }))
    await waitFor(() => expect(api.listVendorOrgs).toHaveBeenCalled())
    expect(membersAsked('team').some(f => f.q != null)).toBe(false)
    expect(api.listVendorOrgs.mock.calls.some(([f]) => (f as { q?: string }).q != null)).toBe(false)
    expect(screen.getByTestId('member-search')).toHaveValue('')
    expect(screen.getByTestId('vendor-search')).toHaveValue('')
    expect(screen.getByTestId('customer-search')).toHaveValue('ola')

    await user.type(screen.getByTestId('member-search'), 'ada')
    await waitFor(() => expect(membersAsked('team')).toContainEqual({ group: 'team', q: 'ada' }))
    expect(screen.getByTestId('where')).toHaveTextContent('/org/people?cq=ola&q=ada')
    expect(membersAsked('customer').some(f => f.q === 'ada')).toBe(false)
    expect(api.listVendorOrgs.mock.calls.some(([f]) => (f as { q?: string }).q != null)).toBe(false)
  })

  it("keeps each card's status to itself", async () => {
    renderPage('/org/people?cstatus=pending')
    await waitFor(() => expect(api.listInvites).toHaveBeenCalledWith({ status: 'pending', group: 'customer' }))
    expect(api.listInvites).not.toHaveBeenCalledWith(expect.objectContaining({ group: 'team' }))
    expect(api.listInvites).not.toHaveBeenCalledWith(expect.objectContaining({ group: 'vendor' }))
    await waitFor(() => expect(membersAsked('team')).not.toEqual([]))
    expect(api.listVendorOrgs).toHaveBeenCalled()
  })

  it.each([
    ['a team member', 'member-row-9', '/org/people/team/9'],
    ['a vendor', 'vendor-org-row-4', '/org/people/vendors/4'],
    ['a customer', 'customer-row-2', '/org/people/customers/2'],
    ['the email domain', 'customer-defaults-change', '/org/people/customers/domain'],
  ])("keeps the lists' search and filters while %s's window is open and after it closes", async (_what, row, path) => {
    const user = userEvent.setup()
    api.listMembersPage.mockImplementation(async (filters: MemberFilters) => filters.group === 'customer'
      ? { data: [customer(2)], cursor: 1, has_more: false, total: 1 }
      : { data: [customer(9, { name: 'Ivy Inhouse', role: 'linguist', roles: ['linguist'] })], cursor: 1, has_more: false, total: 1 })
    api.listVendorOrgs.mockResolvedValue({ data: [vendorOrg()], cursor: 1, has_more: false, total: 1 })
    const search = '?q=ivy&vstate=all&page=2'
    renderPage(`/org/people${search}`)
    await user.click(await screen.findByTestId(row))
    expect(await screen.findByTestId('window-body')).toBeInTheDocument()
    expect(screen.getByTestId('where')).toHaveTextContent(`${path}${search}`)
    await user.keyboard('{Escape}')
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent(`/org/people${search}`))
    expect(screen.getByTestId('where').textContent).toBe(`/org/people${search}`)
    expect(screen.getByTestId('member-search')).toHaveValue('ivy')
  })
})
