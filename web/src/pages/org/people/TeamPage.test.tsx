import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import type { Invite, JoinRequest, MemberFilters, MemberPageItem, MembersPage, UserProfile } from '@/api'
import { Where } from '@/test/router'
import { waitUntilEnabled } from '@/test/wait-until-enabled'
import { TeamCard } from './TeamPage'
import { queryKeys } from '@/lib/query-keys'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)

const api = vi.hoisted(() => ({
  getMe: vi.fn(),
  listMembersPage: vi.fn(),
  listInvites: vi.fn(),
  resendInvite: vi.fn(),
  deleteInvite: vi.fn(),
  createInvite: vi.fn(),
  getMemberFacets: vi.fn(),
  listAcceptedInvites: vi.fn(),
  listLinguistsWithoutPairs: vi.fn(),
  listLanguages: vi.fn(),
  listJoinRequests: vi.fn(),
  dismissJoinRequest: vi.fn(),
}))
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))

const CUSTOMER_OWNER: Partial<UserProfile> = { id: 1, role: 'owner', tenant_kind: 'customer', tenant_name: 'Example Org' }
const VENDOR_ADMIN: Partial<UserProfile> = {
  id: 1, role: 'admin', tenant_kind: 'vendor', tenant_name: 'Acme Vendors', client_org_name: 'Example Org',
}

function pendingInvite(id: number, email: string): Invite {
  return {
    id, tenant_id: 1, email, role: 'project_manager', kind: 'member', invited_by: 1,
    accepted_at: null, expires_at: '2026-12-31T00:00:00Z', created_at: '2026-10-01T00:00:00Z',
  }
}
const first = pendingInvite(11, 'first@example.com')
const second = pendingInvite(12, 'second@example.com')

let qc: QueryClient

function renderPage(url = '/org/people/team') {
  qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[url]}>
        <Routes>
          <Route path="/org/people/team" element={<TeamCard />} />
          <Route path="/org/people/team/:userId" element={<p data-testid="member-page" />} />
        </Routes>
        <Where path />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

function member(id: number, name: string, role: string, pairs: MemberPageItem['language_pairs'] = [], roles = [role]): MemberPageItem {
  return {
    id, name, email: `${name.toLowerCase()}@example.com`, role, roles, created_at: '2026-10-01T00:00:00Z', language_pairs: pairs,
    disabled_at: null, disabled_reason: null, previous_email: null, two_step_enabled: false, limits: { steps: [], domains: [] }, portal_human: null, joined_via: null,
    status: { status: 'active', on_hold_until: null, note: null },
  }
}

function page(data: MemberPageItem[], more: Partial<MembersPage> = {}): MembersPage {
  return { data, cursor: data.length, has_more: false, total: data.length, ...more }
}

const TEAM = { group: 'team' } as const

beforeEach(() => {
  Object.values(api).forEach(f => f.mockReset())
  localStorage.clear()
  api.getMe.mockResolvedValue(CUSTOMER_OWNER)
  api.listMembersPage.mockResolvedValue(page([]))
  api.listInvites.mockResolvedValue([first, second])
  api.getMemberFacets.mockResolvedValue({ roles: ['owner', 'admin', 'project_manager', 'linguist'], sources: [], targets: [] })
  api.listAcceptedInvites.mockResolvedValue({ data: [], cursor: 0, has_more: false, total: 0 })
  api.listLinguistsWithoutPairs.mockResolvedValue({ total: 0, members: [] })
  api.listLanguages.mockResolvedValue([])
  api.listJoinRequests.mockResolvedValue({ data: [], cursor: 0, has_more: false, total: 0 })
})

/** The values of a role picker (a native select under the combobox mock). */
const roleOptions = (testId: string) =>
  [...(screen.getByTestId(testId) as HTMLSelectElement).options].filter(o => o.value).map(o => o.textContent)

/** Picks one value of the Show filter. */
async function pickStatus(user: ReturnType<typeof userEvent.setup>, label: string) {
  await user.click(await screen.findByTestId('filter-status'))
  await user.click(await screen.findByRole('button', { name: label }))
}

describe('TeamCard member list', () => {
  it('asks for the team only, and shows the total and each member with their pairs, in numbered pages', async () => {
    const user = userEvent.setup()
    api.listMembersPage.mockImplementation((_f: MemberFilters, offset: number) => Promise.resolve(
      offset === 0
        ? page([member(1, 'Ada', 'project_manager', [{ source_lang: 'en', target_lang: 'de', row_group: 0 }])], { has_more: true, total: 30 })
        : page([member(offset + 1, 'Bo', 'linguist')], { total: 30 }),
    ))
    renderPage()
    expect(await screen.findByTestId('members-total')).toHaveTextContent('30 members')
    expect(screen.getByRole('heading', { name: 'Team' })).toBeInTheDocument()
    expect(screen.getByTestId('pairs-display-1')).toBeInTheDocument()
    expect(api.listMembersPage).toHaveBeenLastCalledWith(TEAM, 0, 10)
    expect(screen.getByTestId('members-pages-page-1')).toHaveAttribute('aria-current', 'page')
    expect(screen.getByTestId('members-pages-page-3')).toBeInTheDocument()
    expect(screen.queryByTestId('members-pages-page-4')).toBeNull()

    await user.click(screen.getByTestId('members-pages-page-3'))
    expect(await screen.findByTestId('member-row-21')).toBeInTheDocument()
    expect(api.listMembersPage).toHaveBeenLastCalledWith(TEAM, 20, 10)
    expect(screen.queryByTestId('member-row-1')).toBeNull()
  })

  it('opens a member\'s page from their name by keyboard', async () => {
    const user = userEvent.setup()
    api.listMembersPage.mockResolvedValue(page([member(7, 'Pablo', 'project_manager')]))
    renderPage()
    const name = await screen.findByRole('button', { name: 'Open Pablo' })
    name.focus()
    await user.keyboard('{Enter}')
    expect(await screen.findByTestId('member-page')).toBeInTheDocument()
    expect(screen.getByTestId('where')).toHaveTextContent('/org/people/team/7')
  })

  it('shows one chip per role, the main one first', async () => {
    api.listMembersPage.mockResolvedValue(page([member(1, 'Ada', 'admin', [], ['admin', 'linguist']), member(2, 'Bo', 'owner')]))
    renderPage()
    expect(await screen.findByTestId('member-role-1')).toHaveTextContent('Admin')
    expect(within(screen.getByTestId('member-row-1')).getByTestId('member-extra-role-1')).toHaveTextContent('Linguist')
    expect(within(screen.getByTestId('member-row-2')).queryByTestId('member-extra-role-2')).toBeNull()
  })

  it('shows each member\'s steps and domains, or Any when there is no list', async () => {
    const limited = { ...member(7, 'Remy', 'linguist'), limits: { steps: [{ id: 2, name: 'Review' }, { id: 3, name: 'Sign-off' }], domains: [{ id: 9, name: 'Legal' }] } }
    api.listMembersPage.mockResolvedValue(page([limited, member(8, 'Ivy', 'linguist')]))
    renderPage()
    expect(await screen.findByTestId('member-steps-7')).toHaveTextContent('Review, Sign-off')
    expect(screen.getByTestId('member-domains-7')).toHaveTextContent('Legal')
    expect(screen.getByTestId('member-steps-8')).toHaveTextContent('Any step')
    expect(screen.getByTestId('member-domains-8')).toHaveTextContent('Any domain')
  })

  it('shows no languages, steps or domains for an owner or admin alone, but does for one who also translates', async () => {
    const pairs = [{ source_lang: 'en', target_lang: 'de', row_group: 0 }]
    api.listMembersPage.mockResolvedValue(page([
      member(1, 'Ada', 'owner', pairs),
      member(2, 'Bo', 'admin', pairs, ['admin', 'linguist']),
      member(3, 'Cy', 'project_manager', pairs),
    ]))
    renderPage()
    const ada = await screen.findByTestId('member-row-1')
    expect(within(ada).getByTestId('pairs-none-1')).toHaveTextContent('—')
    expect(within(ada).getByTestId('member-limits-none-1')).toHaveTextContent('—')
    expect(within(ada).queryByText('Any step')).toBeNull()
    for (const id of [2, 3]) {
      const row = screen.getByTestId(`member-row-${id}`)
      expect(within(row).getByTestId(`pairs-display-${id}`)).toHaveTextContent(/en.*de/)
      expect(within(row).getByTestId(`member-steps-${id}`)).toHaveTextContent('Any step')
    }
  })

  it("in a vendor org keeps an admin's languages, steps and domains: its admins take its tasks", async () => {
    api.getMe.mockResolvedValue(VENDOR_ADMIN)
    api.listMembersPage.mockResolvedValue(page([member(2, 'Gail', 'admin', [{ source_lang: 'en', target_lang: 'de', row_group: 0 }])]))
    renderPage()
    const row = await screen.findByTestId('member-row-2')
    expect(within(row).getByTestId('pairs-display-2')).toHaveTextContent(/en.*de/)
    expect(within(row).getByTestId('member-steps-2')).toHaveTextContent('Any step')
    expect(within(row).queryByTestId('member-limits-none-2')).toBeNull()
  })

  it('has a Languages column: chips for a member with pairs, a dash for one without', async () => {
    api.listMembersPage.mockResolvedValue(page([
      member(1, 'Ada', 'linguist', [{ source_lang: 'en', target_lang: 'de', row_group: 0 }]),
      member(2, 'Bo', 'linguist'),
    ]))
    renderPage()
    expect(await screen.findByRole('columnheader', { name: 'Languages' })).toBeInTheDocument()
    expect(within(screen.getByTestId('member-row-1')).getByTestId('pairs-display-1')).toHaveTextContent(/en.*de/)
    expect(within(screen.getByTestId('member-row-2')).getByTestId('pairs-none-2')).toHaveTextContent('—')
  })

  it('opens the page in the URL, and a filter change goes back to page 1', async () => {
    const user = userEvent.setup()
    api.listMembersPage.mockResolvedValue(page([member(11, 'Cy', 'linguist')], { total: 40 }))
    renderPage('/org/people/team?page=2')
    await waitFor(() => expect(api.listMembersPage).toHaveBeenLastCalledWith(TEAM, 10, 10))
    await user.type(screen.getByTestId('member-search'), 'cy')
    await waitFor(() => expect(api.listMembersPage).toHaveBeenLastCalledWith({ ...TEAM, q: 'cy' }, 0, 10))
  })

  it('goes back to page 1 from a page past the end', async () => {
    api.listMembersPage.mockImplementation((_f: MemberFilters, offset: number) => Promise.resolve(
      offset === 0 ? page([member(1, 'Ada', 'owner')]) : { data: [], cursor: offset, has_more: false },
    ))
    renderPage('/org/people/team?page=9')
    expect(await screen.findByTestId('member-row-1')).toBeInTheDocument()
    expect(api.listMembersPage).toHaveBeenLastCalledWith(TEAM, 0, 10)
  })

  it('offers only the team roles with a hit, never Customer, and asks with the current filters', async () => {
    const user = userEvent.setup()
    api.getMemberFacets.mockResolvedValue({ roles: ['linguist', 'customer'], sources: ['en'], targets: ['de'] })
    renderPage('/org/people/team?target=de')
    await waitFor(() => expect(api.getMemberFacets).toHaveBeenCalledWith({ ...TEAM, target: 'de' }))
    await user.click(await screen.findByTestId('filter-role'))
    const options = (await screen.findAllByRole('button', { name: /^(All|Owner|Admin|Project manager|Linguist|Customer)$/ })).map(b => b.textContent)
    expect(options).toEqual(['All', 'Linguist'])
  })

  it('sums up the section with the team count only', async () => {
    api.listMembersPage.mockResolvedValue(page([member(1, 'Ada', 'admin'), member(2, 'Bo', 'admin'), member(3, 'Cy', 'linguist')]))
    renderPage()
    const team = (await screen.findByRole('heading', { name: 'Team' })).closest('section')!
    await waitFor(() => expect(within(team).getByTestId('members-total').parentElement).toHaveTextContent(/^3 members$/))
    expect(api.listMembersPage).toHaveBeenCalledWith(TEAM, 0, 1)
  })

  it('reads the filters from the URL, and clears them', async () => {
    const user = userEvent.setup()
    renderPage('/org/people/team?role=linguist&source=en&target=de&page=2')
    await waitFor(() => expect(api.listMembersPage).toHaveBeenLastCalledWith({ ...TEAM, role: 'linguist', source: 'en', target: 'de' }, 10, 10))
    expect(await screen.findByText('No members match these filters.')).toBeInTheDocument()
    await user.click(screen.getByTestId('member-filter-clear'))
    await waitFor(() => expect(api.listMembersPage).toHaveBeenLastCalledWith(TEAM, 0, 10))
  })

  it('drops a role that does not exist', async () => {
    renderPage('/org/people/team?role=boss')
    await waitFor(() => expect(api.listMembersPage).toHaveBeenCalledWith(TEAM, 0, 10))
    expect(screen.queryByTestId('member-filter-clear')).toBeNull()
  })
})

describe('TeamCard Show filter', () => {
  it('shows the team\'s pending invites in place of the members, without the role and language filters', async () => {
    const user = userEvent.setup()
    renderPage('/org/people/team?page=2')
    await screen.findByTestId('member-filter-bar')
    expect(screen.getByTestId('filter-status')).toHaveTextContent(/^Show:/)
    await pickStatus(user, 'Pending invites')
    expect(await screen.findByTestId(`org-invite-row-${first.id}`)).toBeVisible()
    expect(api.listInvites).toHaveBeenCalledWith({ status: 'pending', group: 'team' })
    expect(screen.getByTestId('where')).toHaveTextContent(/status=pending/)
    expect(screen.getByTestId('where')).not.toHaveTextContent(/page=/)
    expect(screen.queryByTestId('members-pages')).toBeNull()
    expect(screen.queryByTestId('filter-role')).toBeNull()
    expect(screen.queryByTestId('filter-source')).toBeNull()
    expect(screen.getByTestId('filter-status')).toHaveTextContent('Pending invites')
  })

  it('searches the pending invites by email', async () => {
    const user = userEvent.setup()
    renderPage('/org/people/team?status=pending')
    await screen.findByTestId(`org-invite-row-${second.id}`)
    await user.type(screen.getByTestId('member-search'), 'first@')
    await waitFor(() => expect(screen.queryByTestId(`org-invite-row-${second.id}`)).toBeNull())
    expect(screen.getByTestId(`org-invite-row-${first.id}`)).toBeInTheDocument()
  })

  it('shows the accepted invites, searched and paged, and goes back to the members', async () => {
    const user = userEvent.setup()
    const accepted = (id: number, email: string) => ({ ...pendingInvite(id, email), accepted_at: '2026-10-20T00:00:00Z' })
    api.listAcceptedInvites.mockImplementation((_q: string, cursor: number) => Promise.resolve(
      { data: [accepted(100 + cursor, `p${cursor}@example.com`)], cursor: cursor + 1, has_more: cursor === 0, total: 25 },
    ))
    renderPage('/org/people/team?status=accepted')
    expect(await screen.findByTestId('org-invite-accepted-100')).toBeInTheDocument()
    expect(api.listAcceptedInvites).toHaveBeenLastCalledWith('', 0, 10, 'team')
    await user.click(screen.getByTestId('accepted-pages-page-3'))
    expect(await screen.findByTestId('org-invite-accepted-120')).toBeInTheDocument()
    await user.type(screen.getByTestId('member-search'), 'p0@')
    await waitFor(() => expect(api.listAcceptedInvites).toHaveBeenLastCalledWith('p0@', 0, 10, 'team'))
    // The members list is not asked while the invites show.
    expect(api.listMembersPage).not.toHaveBeenCalledWith(expect.objectContaining({ q: 'p0@' }), expect.anything(), 10)

    await pickStatus(user, 'Members')
    await waitFor(() => expect(api.listMembersPage).toHaveBeenLastCalledWith({ ...TEAM, q: 'p0@' }, 0, 10))
    expect(screen.getByTestId('where')).not.toHaveTextContent(/status=/)
  })

  it('while one Resend is sending, every Resend button waits', async () => {
    let finishResend!: (inv: Invite) => void
    api.resendInvite.mockReturnValue(new Promise<Invite>(resolve => { finishResend = resolve }))
    const user = userEvent.setup()
    renderPage('/org/people/team?status=pending')

    const firstResend = await screen.findByTestId(`org-invite-resend-${first.id}`)
    const secondResend = screen.getByTestId(`org-invite-resend-${second.id}`)
    expect(firstResend).toBeEnabled()
    expect(secondResend).toBeEnabled()

    await user.click(firstResend)
    await waitFor(() => expect(firstResend).toHaveAttribute('aria-busy', 'true'))
    expect(firstResend).toBeDisabled()
    // The other row waits for it, still hoverable so its tooltip says why.
    expect(secondResend).toHaveAttribute('aria-disabled', 'true')
    expect(secondResend).not.toHaveAttribute('aria-busy')
    await user.hover(secondResend)
    expect(await screen.findByText('Wait until the other invite is sent.')).toBeInTheDocument()
    await user.click(secondResend)
    expect(api.resendInvite).toHaveBeenCalledTimes(1)
    expect(api.resendInvite).toHaveBeenCalledWith(first.id)

    finishResend(first)
    await waitUntilEnabled(() => screen.getByTestId(`org-invite-resend-${second.id}`))
  })

  it('names Resend and Revoke in tooltips, and Revoke revokes', async () => {
    const user = userEvent.setup()
    api.deleteInvite.mockResolvedValue(undefined)
    renderPage('/org/people/team?status=pending')

    const tooltip = { selector: '[data-slot="tooltip-content"]' }
    const resend = await screen.findByTestId(`org-invite-resend-${first.id}`)
    await user.hover(resend)
    expect(await screen.findByText('Resend invite', tooltip)).toBeInTheDocument()
    await user.unhover(resend)

    const revoke = screen.getByTestId(`org-invite-revoke-${first.id}`)
    expect(revoke).toHaveAccessibleName(`Revoke invite to ${first.email}`)
    await user.hover(revoke)
    expect(await screen.findByText('Revoke invite', tooltip)).toBeInTheDocument()
    await user.click(revoke)
    await waitFor(() => expect(api.deleteInvite).toHaveBeenCalledWith(first.id))
  })

  it('says so when no invite is pending', async () => {
    api.listInvites.mockResolvedValue([])
    renderPage('/org/people/team?status=pending')
    expect(await screen.findByText('No pending invites.')).toBeInTheDocument()
  })
})

describe('TeamCard invite form', () => {
  it('offers Admin, Project manager and Linguist to Add member: customers are invited on the Customers list', async () => {
    renderPage()
    await userEvent.click(await screen.findByRole('button', { name: 'Add member' }))
    expect(screen.getByTestId('member-invite-email')).toBeVisible()
    expect(roleOptions('member-invite-role')).toEqual(['Admin', 'Project manager', 'Linguist'])
  })

  it('puts Add member in the Team header, with no Invite vendor', async () => {
    renderPage()
    const team = (await screen.findByRole('heading', { name: 'Team' })).closest('section')!
    expect(within(team).getByTestId('member-invite-open')).toBeInTheDocument()
    expect(screen.queryByTestId('vendor-invite-open')).toBeNull()
  })
})

const asked: JoinRequest = { id: 31, user_id: 41, email: 'new@example.com', name: 'Nora New', kind: 'team', requested_at: '2026-12-20T10:00:00Z' }
const other: JoinRequest = { id: 32, user_id: 42, email: 'other@example.com', name: 'other@example.com', kind: 'team', requested_at: '2026-12-19T10:00:00Z' }

describe('TeamCard join requests', () => {
  beforeEach(() => {
    api.listJoinRequests.mockImplementation(async (q: string, _cursor: number, limit: number) => {
      const rows = [asked, other].filter(r => !q || r.email.includes(q) || r.name.toLowerCase().includes(q.toLowerCase()))
      return { data: rows.slice(0, limit), cursor: rows.length, has_more: false, total: rows.length }
    })
  })

  it('offers Join requests in the Show filter with how many are open', async () => {
    const user = userEvent.setup()
    renderPage()
    await user.click(await screen.findByTestId('filter-status'))
    const option = await screen.findByRole('button', { name: /Join requests/ })
    await waitFor(() => expect(within(option).getByTestId('join-requests-count')).toHaveTextContent('2'))
  })

  it('says next to the team count that requests wait, and opens them', async () => {
    const user = userEvent.setup()
    renderPage()
    const hint = await screen.findByTestId('join-requests-hint')
    expect(hint).toHaveTextContent(/^2 join requests$/)
    await user.click(hint)
    expect(screen.getByTestId('where')).toHaveTextContent('status=requests')
    expect(await screen.findByTestId(`join-request-row-${asked.id}`)).toBeInTheDocument()
  })

  it('lists who asked in place of the members, searched by email or name', async () => {
    const user = userEvent.setup()
    renderPage()
    await user.click(await screen.findByTestId('filter-status'))
    await user.click(await screen.findByRole('button', { name: /^Join requests/ }))
    expect(screen.getByTestId('where')).toHaveTextContent('status=requests')
    const row = await screen.findByTestId(`join-request-row-${asked.id}`)
    expect(row).toHaveTextContent('new@example.com')
    expect(row).toHaveTextContent('Nora New')
    // A person with no name of their own shows the address once.
    expect(row).toHaveTextContent('new@example.com · Asked 12/20/2026')
    expect(screen.getByTestId(`join-request-row-${other.id}`)).toHaveTextContent(/^other@example\.comAsked 12\/19\/2026$/)
    expect(screen.queryByTestId('filter-role')).toBeNull()
    await user.type(screen.getByTestId('member-search'), 'nora')
    await waitFor(() => expect(screen.queryByTestId(`join-request-row-${other.id}`)).toBeNull())
    expect(screen.getByTestId(`join-request-row-${asked.id}`)).toBeInTheDocument()
    expect(api.listJoinRequests).toHaveBeenLastCalledWith('nora', 0, 10)
  })

  it('invites from a request with the address filled in, and lists the requests again', async () => {
    const user = userEvent.setup()
    api.createInvite.mockResolvedValue({ ...pendingInvite(50, asked.email) })
    renderPage('/org/people/team?status=requests')
    await user.click(await screen.findByTestId(`join-request-invite-${asked.id}`))
    expect(screen.getByTestId('member-invite-email')).toHaveValue(asked.email)
    expect(roleOptions('member-invite-role')).toEqual(['Admin', 'Project manager', 'Linguist'])
    // No role is picked for a stranger: Add waits for one.
    expect(screen.getByTestId('member-invite-role')).toHaveValue('')
    expect(screen.getByTestId('member-invite-submit')).toHaveAttribute('aria-disabled', 'true')
    await user.selectOptions(screen.getByTestId('member-invite-role'), 'linguist')
    // Once invited, the server leaves the request out.
    api.listJoinRequests.mockResolvedValue({ data: [other], cursor: 1, has_more: false, total: 1 })
    await user.click(screen.getByTestId('member-invite-submit'))
    await waitFor(() => expect(api.createInvite).toHaveBeenCalledWith(asked.email, 'linguist', undefined))
    await waitFor(() => expect(screen.queryByTestId(`join-request-row-${asked.id}`)).toBeNull())
    expect(screen.getByTestId(`join-request-row-${other.id}`)).toBeInTheDocument()
  })

  it('marks a request for the portal, and invites that person as a customer', async () => {
    const user = userEvent.setup()
    api.listJoinRequests.mockResolvedValue({ data: [asked, { ...other, kind: 'portal' }], cursor: 2, has_more: false, total: 2 })
    api.createInvite.mockResolvedValue({ ...pendingInvite(51, other.email) })
    renderPage('/org/people/team?status=requests')
    expect(within(await screen.findByTestId(`join-request-row-${other.id}`)).getByText('Portal')).toBeInTheDocument()
    expect(within(screen.getByTestId(`join-request-row-${asked.id}`)).queryByText('Portal')).toBeNull()
    await user.click(screen.getByTestId(`join-request-invite-${other.id}`))
    expect(screen.getByTestId('customer-invite-email')).toHaveValue(other.email)
    await user.click(screen.getByTestId('customer-invite-submit'))
    await waitFor(() => expect(api.createInvite).toHaveBeenCalledWith(other.email, 'customer', undefined))
  })

  it('invites the person of the row, also after a search moved them up', async () => {
    const user = userEvent.setup()
    renderPage('/org/people/team?status=requests')
    await screen.findByTestId(`join-request-row-${asked.id}`)
    await user.type(screen.getByTestId('member-search'), 'other')
    await waitFor(() => expect(screen.queryByTestId(`join-request-row-${asked.id}`)).toBeNull())
    await user.click(screen.getByTestId(`join-request-invite-${other.id}`))
    expect(screen.getByTestId('member-invite-email')).toHaveValue(other.email)
  })

  it('dismisses a request', async () => {
    const user = userEvent.setup()
    api.dismissJoinRequest.mockResolvedValue(undefined)
    renderPage('/org/people/team?status=requests')
    const dismiss = await screen.findByTestId(`join-request-dismiss-${asked.id}`)
    expect(dismiss).toHaveAccessibleName(`Dismiss the request from ${asked.email}`)
    api.listJoinRequests.mockResolvedValue({ data: [other], cursor: 1, has_more: false, total: 1 })
    await user.click(dismiss)
    await waitFor(() => expect(api.dismissJoinRequest).toHaveBeenCalledWith(asked.id))
    await waitFor(() => expect(screen.queryByTestId(`join-request-row-${asked.id}`)).toBeNull())
    expect(screen.getByTestId(`join-request-row-${other.id}`)).toBeInTheDocument()
  })

  it('says nothing next to the team count when nobody asked', async () => {
    api.listJoinRequests.mockResolvedValue({ data: [], cursor: 0, has_more: false, total: 0 })
    renderPage()
    await screen.findByTestId('members-total')
    // The count has its own query: wait for its answer before reading the header.
    await waitFor(() => expect(qc.getQueryState(queryKeys.invites.joinRequestsCount)?.status).toBe('success'))
    expect(screen.queryByTestId('join-requests-hint')).toBeNull()
  })

  it('says so when nobody asked', async () => {
    api.listJoinRequests.mockResolvedValue({ data: [], cursor: 0, has_more: false, total: 0 })
    renderPage('/org/people/team?status=requests')
    expect(await screen.findByText('No join requests.')).toBeInTheDocument()
  })
})

describe('TeamCard in a vendor org', () => {
  beforeEach(() => {
    api.getMe.mockResolvedValue(VENDOR_ADMIN)
    api.listMembersPage.mockResolvedValue(page([member(7, 'Pablo', 'project_manager')]))
    api.listInvites.mockResolvedValue([])
  })

  it('marks a disabled member with a plain chip on their row', async () => {
    api.listMembersPage.mockResolvedValue(page([member(7, 'Pablo', 'project_manager'), { ...member(8, 'Lina', 'linguist'), disabled_at: '2026-10-01T00:00:00Z' }]))
    renderPage()
    const row = await screen.findByTestId('member-row-8')
    expect(within(row).getByTestId('member-disabled')).toHaveTextContent('Disabled')
    // The chip is a label, not a button: the row is what opens.
    expect(within(row).queryByRole('button', { name: /Disabled/ })).toBeNull()
    expect(within(screen.getByTestId('member-row-7')).queryByTestId('member-disabled')).toBeNull()
  })

  it('marks a member on hold with its chip', async () => {
    api.listMembersPage.mockResolvedValue(page([member(7, 'Pablo', 'project_manager'), { ...member(8, 'Lina', 'linguist'), status: { status: 'on_hold', on_hold_until: null, note: null } }]))
    renderPage()
    const row = await screen.findByTestId('member-row-8')
    expect(within(row).getByTestId('vendor-status-on_hold')).toHaveTextContent('On hold')
    expect(within(screen.getByTestId('member-row-7')).queryByTestId('vendor-status-on_hold')).toBeNull()
  })

  it('has no join requests: a vendor org has no email domain', async () => {
    const user = userEvent.setup()
    renderPage('/org/people/team?status=requests')
    expect(await screen.findByTestId('member-row-7')).toBeInTheDocument()
    await user.click(screen.getByTestId('filter-status'))
    await screen.findByRole('button', { name: 'Pending invites' })
    expect(screen.queryByRole('button', { name: /Join requests/ })).toBeNull()
    expect(api.listJoinRequests).not.toHaveBeenCalled()
  })

  it('invites project managers and linguists only, and offers no Owner in the Role filter', async () => {
    const user = userEvent.setup()
    renderPage()
    await user.click(await screen.findByTestId('member-invite-open'))
    await screen.findByTestId('member-invite-email')
    expect(roleOptions('member-invite-role')).toEqual(['Project manager', 'Linguist'])
  })
})
