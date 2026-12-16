import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { ApiError, type MemberPageItem } from '@/api'
import { Where } from '@/test/router'
import { customer, domainSettings } from './customer-test-fixtures'

const api = vi.hoisted(() => ({
  getMember: vi.fn(),
  getOrgSettings: vi.fn(),
  setMemberPortalRights: vi.fn(),
  updateMemberRoles: vi.fn(),
}))
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))
vi.mock('../OrgPageFrame', async () => (await import('@/test/people-page-mock')).orgFrameMock)
vi.mock('./TeamPage', async () => (await import('@/test/people-page-mock')).peopleCardsMock)
vi.mock('./VendorsPage', async () => (await import('@/test/people-page-mock')).peopleCardsMock)
vi.mock('./CustomersListPage', async (importOriginal) => ({
  ...(await importOriginal<object>()), ...(await import('@/test/people-page-mock')).peopleCardsMock,
}))

vi.mock('./MemberAccess', () => ({
  MemberAccess: () => <p data-testid="member-access" />,
  MemberTwoStep: ({ member }: { member: MemberPageItem }) => <p data-testid="member-two-step">{member.name}</p>,
}))

import CustomerPage from './CustomerPage'

function renderPage(id = 7, search = '') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[`/org/people/customers/${id}${search}`]}>
        <Routes>
          <Route path="/org/people/customers/:userId" element={<CustomerPage />} />
          <Route path="/org/people/team/:userId" element={<p data-testid="team-page">team</p>} />
          <Route path="/org/people/customers" element={<p data-testid="customers-list">customers</p>} />
        </Routes>
        <Where path />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

/** The member as stored: a save changes it, and the page reloads it. */
function serve(member: MemberPageItem) {
  let stored = member
  api.getMember.mockImplementation(async () => stored)
  api.setMemberPortalRights.mockImplementation(async (_id: number, human: boolean | null) => {
    stored = { ...stored, portal_human: human }
    return { portal_human: human }
  })
}

beforeEach(() => {
  Object.values(api).forEach(f => f.mockReset())
  api.getOrgSettings.mockResolvedValue(domainSettings())
})
afterEach(cleanup)

describe('CustomerPage', () => {
  const picker = () => screen.getByTestId('customer-rights')
  const checked = () => picker().querySelector('[aria-checked="true"]')
  const pick = async (value: 'domain' | 'yes' | 'no') => {
    await userEvent.click(within(picker()).getByTestId(`customer-rights-${value}`))
  }
  const save = () => screen.getByTestId('customer-rights-save')

  it('shows who they are, how they joined, and that they follow the domain', async () => {
    serve(customer(7, { name: 'Finn Follows', joined_via: 'domain' }))
    renderPage()
    const dialog = await screen.findByRole('dialog', { name: 'Finn Follows' })
    expect(screen.getByTestId('customer-email')).toHaveTextContent('c7@example.com')
    expect(screen.getByTestId('customer-joined')).toHaveTextContent(/^Joined through @example\.com on /)
    expect(checked()).toHaveTextContent('Default')
    expect(screen.getByTestId('customer-rights-human')).toHaveTextContent('Default for the organization: no')
    expect(screen.getByTestId('customer-rights-ai')).toHaveTextContent('AI translationAlways available')
    // One Save, in the window's footer; nothing to save until something changes.
    expect(save().closest('[data-slot="dialog-footer"]')).not.toBeNull()
    expect(save()).toHaveAttribute('aria-disabled', 'true')
    expect(dialog).toContainElement(picker())
    expect(screen.getByTestId('member-two-step')).toHaveTextContent('Finn Follows')
    // Access comes last, as on a team member's window.
    expect(picker().compareDocumentPosition(screen.getByTestId('member-access')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('allows human workflows with the window Save, then goes back to the lists as they were', async () => {
    serve(customer(7))
    renderPage(7, '?cq=ola&q=ivy')
    await screen.findByTestId('customer-rights')
    await pick('yes')
    await userEvent.click(save())
    await waitFor(() => expect(api.setMemberPortalRights).toHaveBeenCalledWith(7, true))
    expect(await screen.findByTestId('customers-list')).toBeInTheDocument()
    expect(screen.getByTestId('where').textContent).toBe('/org/people/customers?cq=ola&q=ivy')
  })

  it('goes back to following the domain', async () => {
    serve(customer(7, { portal_human: true }))
    renderPage()
    await screen.findByTestId('customer-rights')
    expect(checked()).toHaveTextContent('Yes')
    await pick('domain')
    await userEvent.click(save())
    await waitFor(() => expect(api.setMemberPortalRights).toHaveBeenCalledWith(7, null))
  })

  it('saves Not allowed, even while the domain allows human workflows', async () => {
    api.getOrgSettings.mockResolvedValue(domainSettings({ domain_portal_human: true }))
    serve(customer(7))
    renderPage()
    await screen.findByTestId('customer-rights')
    expect(checked()).toHaveTextContent('Default')
    expect(screen.getByTestId('customer-rights-human')).toHaveTextContent('Default for the organization: yes')
    await pick('no')
    await userEvent.click(save())
    await waitFor(() => expect(api.setMemberPortalRights).toHaveBeenCalledWith(7, false))
  })

  it('offers no domain to follow when the org has none', async () => {
    api.getOrgSettings.mockResolvedValue(domainSettings({ domain: null }))
    serve(customer(7))
    renderPage()
    await screen.findByTestId('customer-rights')
    expect(checked()).toHaveTextContent('No')
    expect(screen.queryByTestId('customer-rights-domain')).toBeNull()
    expect(screen.getByTestId('customer-rights-human')).not.toHaveTextContent('Default for the organization')
    await pick('yes')
    await userEvent.click(save())
    await waitFor(() => expect(api.setMemberPortalRights).toHaveBeenCalledWith(7, true))
  })

  it("opens a team member's own page instead", async () => {
    serve(customer(7, { role: 'project_manager', roles: ['project_manager'] }))
    renderPage()
    expect(await screen.findByTestId('team-page')).toBeInTheDocument()
  })

  it('says so when the customer is not in the org', async () => {
    api.getMember.mockRejectedValue(new ApiError(404, 'not found'))
    renderPage()
    expect(await screen.findByText('This customer is not in your organization.')).toBeVisible()
    expect(screen.getByRole('dialog', { name: 'Not found' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Back to customers' })).toHaveAttribute('href', '/org/people/customers')
  })

  it('moves the customer to the team with a role, after a confirmation, and opens their team window', async () => {
    serve(customer(7, { name: 'Rita Customer' }))
    api.updateMemberRoles.mockResolvedValue({ role: 'project_manager', roles: ['project_manager'] })
    renderPage()
    const card = await screen.findByRole('region', { name: 'Team' })
    expect(card.compareDocumentPosition(screen.getByTestId('member-access')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    await userEvent.click(within(card).getByRole('button', { name: 'Move to team' }))
    const dialog = screen.getByRole('alertdialog')
    expect(dialog).toHaveTextContent('Move Rita Customer to the team?')
    // Linguist unless another role is picked; no owner here.
    expect(within(dialog).getByRole('radio', { name: 'Linguist' })).toHaveAttribute('aria-checked', 'true')
    expect(within(dialog).queryByRole('radio', { name: 'Owner' })).toBeNull()
    await userEvent.click(within(dialog).getByRole('radio', { name: 'Project manager' }))
    await userEvent.click(screen.getByTestId('customer-move-confirm'))
    await waitFor(() => expect(api.updateMemberRoles).toHaveBeenCalledWith(7, ['project_manager']))
    expect(await screen.findByTestId('team-page')).toBeInTheDocument()
  })

  it('keeps the customer when the move is cancelled', async () => {
    serve(customer(7, { name: 'Rita Customer' }))
    renderPage()
    await userEvent.click(within(await screen.findByRole('region', { name: 'Team' })).getByRole('button', { name: 'Move to team' }))
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Cancel' }))
    expect(api.updateMemberRoles).not.toHaveBeenCalled()
    expect(screen.getByTestId('customer-email')).toBeInTheDocument()
  })
})
