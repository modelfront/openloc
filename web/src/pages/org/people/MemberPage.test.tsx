import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
// The roles picker is the real MultiCombobox: its rules live in what each
// click hands to onChange. The single pickers stay native selects.
vi.mock('@/components/ui/combobox', async (importOriginal) => ({
  ...(await import('@/test/combobox-mock')).comboboxSelectMock,
  MultiCombobox: (await importOriginal<typeof import('@/components/ui/combobox')>()).MultiCombobox,
}))
vi.mock('../OrgPageFrame', async () => (await import('@/test/people-page-mock')).orgFrameMock)
vi.mock('./TeamPage', async () => (await import('@/test/people-page-mock')).peopleCardsMock)
vi.mock('./VendorsPage', async () => (await import('@/test/people-page-mock')).peopleCardsMock)
vi.mock('./CustomersListPage', async (importOriginal) => ({
  ...(await importOriginal<object>()), ...(await import('@/test/people-page-mock')).peopleCardsMock,
}))

const api = vi.hoisted(() => ({
  getMember: vi.fn(),
  getMe: vi.fn(),
  listLanguages: vi.fn(),
  listUserLanguagePairs: vi.fn(),
  replaceUserLanguagePairs: vi.fn(),
  updateMemberRoles: vi.fn(),
  disableMember: vi.fn(),
  enableMember: vi.fn(),
  setMemberStatus: vi.fn(),
  resetMemberTwoStep: vi.fn(),
}))
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))

import { toast } from 'sonner'
import { ApiError, type MemberPageItem } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import MemberPage from './MemberPage'
import { MemberAccess } from './MemberAccess'

function member(over: Partial<MemberPageItem> = {}): MemberPageItem {
  const role = over.role ?? 'project_manager'
  return {
    id: 7, name: 'Dana', email: 'dana@example.com', role, roles: [role], created_at: '2026-10-01T00:00:00Z',
    language_pairs: [], disabled_at: null, disabled_reason: null, previous_email: null, two_step_enabled: false, limits: { steps: [], domains: [] },
    portal_human: null, joined_via: null, status: { status: 'active', on_hold_until: null, note: null }, ...over,
  }
}
const dana = member()
const ari = member({ id: 8, name: 'Ari', email: 'ari@example.com', role: 'admin' })
const disabled = (m: MemberPageItem, reason: MemberPageItem['disabled_reason'] = 'offboarded', more: Partial<MemberPageItem> = {}) =>
  ({ ...m, disabled_at: '2026-10-01T00:00:00Z', disabled_reason: reason, ...more })

const twoRows = [
  { source_lang: 'en', target_lang: 'de', row_group: 0 },
  { source_lang: 'fr', target_lang: 'de', row_group: 1 },
]

const newClient = () => new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })

/** The member as stored: Disable and Enable change it, and the page reloads it. */
function serve(m: MemberPageItem) {
  let stored = m
  api.getMember.mockImplementation(async () => stored)
  api.disableMember.mockImplementation(async () => {
    stored = disabled(stored)
    return { returned_tasks: 1 }
  })
  api.enableMember.mockImplementation(async () => {
    stored = { ...stored, disabled_at: null, disabled_reason: null }
    return { status: 'ok' }
  })
}

function renderPage({ m = dana, vendor = false, qc = newClient() }: { m?: MemberPageItem; vendor?: boolean; qc?: QueryClient } = {}) {
  serve(m)
  if (vendor) api.getMe.mockResolvedValue({ ...ME, tenant_kind: 'vendor' })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[`/org/people/team/${m.id}`]}>
        <Routes>
          <Route path="/org/people/team/:userId" element={<MemberPage />} />
          <Route path="/org/people/team" element={<p data-testid="team-list" />} />
          <Route path="/org/people" element={<p data-testid="people-page" />} />
          <Route path="/org/people/customers/:userId" element={<p data-testid="customer-page" />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const ME = { id: 1, email: 'admin@example.com', name: 'Admin', role: 'admin', needs_org_selection: false }
const viewer = (role: string, more: object = {}) => api.getMe.mockResolvedValue({ ...ME, role, ...more })

const saveButton = () => screen.getByTestId('member-save')
const TEAM_ROLES = ['owner', 'admin', 'project_manager', 'linguist']
const rolesPicker = () => screen.getByTestId('member-roles')
const roleOption = (role: string) => screen.getByTestId(`member-roles-option-${role}`)
type User = ReturnType<typeof userEvent.setup>
/** Runs `act` with the roles list open, then closes it again. */
async function withRolesOpen<T>(user: User, act: () => Promise<T> | T): Promise<T> {
  await user.click(rolesPicker())
  await screen.findByTestId('member-roles-option-linguist')
  const result = await act()
  await user.click(rolesPicker())
  await waitFor(() => expect(screen.queryByTestId('member-roles-option-linguist')).toBeNull())
  return result
}
/** Clicks the role rows in order, as a person would. */
const clickRoles = (user: User, ...roles: string[]) =>
  withRolesOpen(user, async () => { for (const r of roles) await user.click(roleOption(r)) })
/** The roles the picker shows as picked. */
const pickedRoles = (user: User) => withRolesOpen(user, () =>
  TEAM_ROLES.filter(r => screen.queryByTestId(`member-roles-option-${r}`)?.getAttribute('data-checked') === 'true'))
const offeredRoles = (user: User) => withRolesOpen(user, () =>
  TEAM_ROLES.filter(r => screen.queryByTestId(`member-roles-option-${r}`)))
/** The page is in, with its pairs. */
const loaded = () => screen.findByTestId('pair-row-1')

beforeEach(() => {
  Object.values(api).forEach(f => f.mockReset())
  vi.mocked(toast.success).mockReset()
  vi.mocked(toast.error).mockReset()
  api.listLanguages.mockResolvedValue([{ code: 'en', name: 'English' }, { code: 'de', name: 'German' }, { code: 'fr', name: 'French' }])
  api.listUserLanguagePairs.mockResolvedValue(twoRows)
  api.replaceUserLanguagePairs.mockImplementation(async (_id: number, pairs: unknown) => pairs)
  api.updateMemberRoles.mockResolvedValue({ status: 'ok', role: 'admin', roles: ['admin'] })
  api.setMemberStatus.mockResolvedValue({ returned_tasks: 1 })
  viewer('admin')
})

describe('MemberPage', () => {
  it('names the member in a dialog over the People page, with their email and Save', async () => {
    renderPage()
    const dialog = await screen.findByRole('dialog', { name: 'Dana' })
    expect(within(dialog).getByText('dana@example.com')).toBeInTheDocument()
    expect(within(dialog).getByTestId('member-save')).toHaveTextContent('Save')
    // Save sits in the footer, apart from the close button in the corner.
    expect(within(dialog).getByTestId('member-save').closest('[data-slot="dialog-footer"]')).not.toBeNull()
    expect(screen.getByTestId('people-team-card')).toBeInTheDocument()
  })

  it('stays open while a save runs', async () => {
    const user = userEvent.setup()
    api.updateMemberRoles.mockReturnValue(new Promise(() => {}))
    renderPage()
    await loaded()
    await clickRoles(user, 'linguist')
    await user.click(saveButton())
    await user.keyboard('{Escape}')
    expect(screen.getByRole('dialog', { name: 'Dana' })).toBeInTheDocument()
  })

  it('says so for an id that is no member, with a way back', async () => {
    api.getMember.mockRejectedValue(new ApiError(404, 'not found'))
    render(
      <QueryClientProvider client={newClient()}>
        <MemoryRouter initialEntries={['/org/people/team/99']}>
          <Routes><Route path="/org/people/team/:userId" element={<MemberPage />} /></Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    expect(await screen.findByText(/This person is not a member of the organization\./)).toBeInTheDocument()
    expect(screen.getByRole('dialog', { name: 'Not found' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Back to the team' })).toHaveAttribute('href', '/org/people/team')
  })

  it("opens a customer's own page for a customer's id", async () => {
    renderPage({ m: member({ role: 'customer' }) })
    expect(await screen.findByTestId('customer-page')).toBeInTheDocument()
  })
})

describe('MemberPage roles', () => {
  it('offers the team roles only, never Customer', async () => {
    const user = userEvent.setup()
    renderPage()
    await loaded()
    expect(await offeredRoles(user)).toEqual(['owner', 'admin', 'project_manager', 'linguist'])
  })

  it('in a vendor org offers Admin, Project manager and Linguist', async () => {
    const user = userEvent.setup()
    renderPage({ vendor: true })
    await loaded()
    await waitFor(() => expect(api.getMe).toHaveBeenCalled())
    expect(await offeredRoles(user)).toEqual(['admin', 'project_manager', 'linguist'])
  })

  it('says Linguist can be added to any other role', async () => {
    renderPage()
    await loaded()
    expect(screen.getByText('Linguist can be added to any other role.')).toBeInTheDocument()
  })

  it('adds Linguist to a Project manager, and saves both roles', async () => {
    const user = userEvent.setup()
    renderPage()
    await loaded()
    expect(await pickedRoles(user)).toEqual(['project_manager'])
    await clickRoles(user, 'linguist')
    expect(await pickedRoles(user)).toEqual(['project_manager', 'linguist'])
    await user.click(saveButton())
    await waitFor(() => expect(api.updateMemberRoles).toHaveBeenCalledWith(7, ['project_manager', 'linguist']))
    expect(toast.success).toHaveBeenCalledWith('Dana is now Project manager and Linguist.')
  })

  it('picking Admin while Project manager is picked replaces it, and keeps Linguist', async () => {
    const user = userEvent.setup()
    renderPage({ m: member({ roles: ['project_manager', 'linguist'] }) })
    await loaded()
    await clickRoles(user, 'admin')
    expect(await pickedRoles(user)).toEqual(['admin', 'linguist'])
    await user.click(saveButton())
    await waitFor(() => expect(api.updateMemberRoles).toHaveBeenCalledWith(7, ['admin', 'linguist']))
  })

  it('keeps the last role: removing it changes nothing', async () => {
    const user = userEvent.setup()
    renderPage()
    await loaded()
    await clickRoles(user, 'project_manager')
    expect(await pickedRoles(user)).toEqual(['project_manager'])
    expect(saveButton()).toHaveAttribute('aria-disabled', 'true')
  })

  it('gives a linguist a management role next to Linguist', async () => {
    const user = userEvent.setup()
    renderPage({ m: member({ role: 'linguist' }) })
    await loaded()
    await clickRoles(user, 'admin')
    await user.click(saveButton())
    await waitFor(() => expect(api.updateMemberRoles).toHaveBeenCalledWith(7, ['admin', 'linguist']))
  })

  it('shows saved roles picked, and saves Linguist alone once the management role is removed', async () => {
    const user = userEvent.setup()
    renderPage({ m: member({ roles: ['project_manager', 'linguist'] }) })
    await loaded()
    expect(await pickedRoles(user)).toEqual(['project_manager', 'linguist'])
    expect(saveButton()).toHaveAttribute('aria-disabled', 'true')
    await clickRoles(user, 'project_manager')
    expect(await pickedRoles(user)).toEqual(['linguist'])
    await user.click(saveButton())
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Change to linguist' }))
    await waitFor(() => expect(api.updateMemberRoles).toHaveBeenCalledWith(7, ['linguist']))
  })

  it('hides the language pairs, steps and domains for an owner or admin alone', async () => {
    const user = userEvent.setup()
    renderPage({ m: ari })
    await screen.findByTestId('member-roles')
    await waitFor(() => expect(api.getMe).toHaveBeenCalled())
    expect(screen.queryByRole('heading', { name: 'Language pairs' })).toBeNull()
    // Translating too brings them back.
    await clickRoles(user, 'linguist')
    expect(await screen.findByRole('heading', { name: 'Language pairs' })).toBeInTheDocument()
  })
})

describe('MemberPage — two-step sign-in', () => {
  const withTwoStep = (m: MemberPageItem) => ({ ...m, two_step_enabled: true })

  it('resets it after a confirm that says what happens, and then offers it no more', async () => {
    const user = userEvent.setup()
    renderPage({ m: withTwoStep(dana) })
    api.resetMemberTwoStep.mockImplementation(async () => { api.getMember.mockResolvedValue(dana) })
    await user.click(await screen.findByTestId('two-step-reset'))
    const confirm = await screen.findByRole('alertdialog')
    expect(confirm).toHaveTextContent('Reset two-step sign-in for Dana?')
    expect(confirm).toHaveTextContent('Their password alone will sign them in.')
    expect(api.resetMemberTwoStep).not.toHaveBeenCalled()
    await user.click(within(confirm).getByRole('button', { name: 'Reset' }))

    await waitFor(() => expect(api.resetMemberTwoStep).toHaveBeenCalledWith(7))
    await waitFor(() => expect(screen.queryByTestId('member-two-step')).toBeNull())
    expect(toast.success).toHaveBeenCalledWith('Two-step sign-in is off for Dana. We sent them an email.')
  })

  it('shows why the server refuses, and keeps the button', async () => {
    const user = userEvent.setup()
    renderPage({ m: withTwoStep(dana) })
    api.resetMemberTwoStep.mockRejectedValue(new ApiError(409, 'Ask the server administrator.'))
    await user.click(await screen.findByTestId('two-step-reset'))
    await user.click(await screen.findByTestId('two-step-reset-confirm'))
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith('Could not reset two-step sign-in: Ask the server administrator.'))
    expect(screen.getByTestId('two-step-reset')).toBeInTheDocument()
  })

  it('is offered only while it is on, and only for a role below yours', async () => {
    const off = renderPage()
    // Disable access shows under the same rank rule, so the viewer is known.
    await screen.findByTestId('member-disable')
    expect(screen.queryByTestId('member-two-step')).toBeNull()
    off.unmount()

    const equal = renderPage({ m: withTwoStep(ari) })
    await screen.findByTestId('member-roles')
    await waitFor(() => expect(api.getMe).toHaveBeenCalled())
    expect(screen.queryByTestId('member-two-step')).toBeNull()
    equal.unmount()

    viewer('owner')
    renderPage({ m: withTwoStep(ari) })
    expect(await screen.findByTestId('two-step-reset')).toBeInTheDocument()
  })
})

describe('MemberPage — disabling access', () => {
  it('offers Disable access only for a role below yours in an ordinary org', async () => {
    const { unmount } = renderPage()
    expect(await screen.findByTestId('member-disable')).toBeInTheDocument()
    unmount()

    const second = renderPage({ m: ari })
    await screen.findByTestId('member-roles')
    await waitFor(() => expect(api.getMe).toHaveBeenCalled())
    expect(screen.queryByTestId('member-disable')).toBeNull()
    second.unmount()

    viewer('owner')
    renderPage({ m: ari })
    expect(await screen.findByTestId('member-disable')).toBeInTheDocument()
  })

  it('lets a vendor admin set the status of another admin, in place of Disable access', async () => {
    renderPage({ vendor: true, m: ari })
    expect(await screen.findByTestId('member-status-picker')).toBeInTheDocument()
    expect(screen.queryByTestId('member-disable')).toBeNull()
  })

  it('shows no Status outside a vendor org', async () => {
    renderPage()
    await screen.findByTestId('member-disable')
    expect(screen.queryByTestId('member-status-current')).toBeNull()
  })

  it('offers nothing to a project manager', async () => {
    viewer('project_manager')
    renderPage({ m: disabled(member({ role: 'linguist' })) })
    expect(await screen.findByTestId('member-access-disabled')).toBeInTheDocument()
    await waitFor(() => expect(api.getMe).toHaveBeenCalled())
    expect(screen.queryByRole('button', { name: /^Enable / })).toBeNull()
    expect(screen.queryByTestId('member-disable')).toBeNull()
  })

  it('hides Enable for a disabled member you do not outrank', async () => {
    renderPage({ m: disabled(ari) })
    expect(await screen.findByTestId('member-access-disabled')).toBeInTheDocument()
    await waitFor(() => expect(api.getMe).toHaveBeenCalled())
    expect(screen.queryByRole('button', { name: /^Enable / })).toBeNull()
  })

  it('shows Enable for a disabled member you outrank', async () => {
    viewer('owner')
    renderPage({ m: disabled(ari) })
    expect(await screen.findByRole('button', { name: /^Enable / })).toBeInTheDocument()
  })

  it('locks the roles of a disabled member you do not outrank, and says why', async () => {
    renderPage({ m: disabled(ari) })
    await waitFor(() => expect(rolesPicker()).toBeDisabled())
    expect(screen.getByTestId('member-access-disabled')).toHaveTextContent('Only someone whose role is above theirs can enable them or change their role.')
  })

  it('lets an admin enable an admin whose own email change disabled them, and shows the previous email', async () => {
    renderPage({ m: disabled(ari, 'email_changed', { previous_email: 'ari@old.example.com' }) })
    expect(await screen.findByRole('button', { name: /^Enable / })).toBeInTheDocument()
    expect(screen.getByTestId('member-previous-email')).toHaveTextContent('ari@old.example.com')
    expect(screen.getByTestId('member-new-email')).toHaveTextContent('ari@example.com')
    expect(screen.getByTestId('member-access-disabled')).toHaveTextContent('They changed their sign-in email.')
  })

  it('lets only an owner enable an owner whose own email change disabled them', async () => {
    const owner = disabled(member({ id: 9, name: 'Ola', email: 'ola@example.com', role: 'owner' }), 'email_changed')
    const { unmount } = renderPage({ m: owner })
    expect(await screen.findByTestId('member-access-disabled')).toBeInTheDocument()
    // The viewer's role decides, so wait until it is known.
    await waitFor(() => expect(screen.getByTestId('member-access-disabled')).toHaveTextContent('Only an owner can enable an owner.'))
    expect(screen.queryByRole('button', { name: /^Enable / })).toBeNull()
    unmount()

    // An owner viewing the same member gets Enable, so the admin's missing
    // button is the rule, not a page still loading.
    viewer('owner')
    renderPage({ m: owner })
    expect(await screen.findByRole('button', { name: /^Enable / })).toBeInTheDocument()
  })

  it('offers a disabled member only the roles below yours', async () => {
    const user = userEvent.setup()
    renderPage({ m: disabled(member({ role: 'linguist' })) })
    await screen.findByTestId('member-access-disabled')
    await waitFor(() => expect(api.getMe).toHaveBeenCalled())
    expect(rolesPicker()).toBeEnabled()
    const off = await withRolesOpen(user, () => TEAM_ROLES.filter(r => roleOption(r).getAttribute('aria-disabled') === 'true'))
    expect(off).toEqual(['owner', 'admin'])
    // A blocked row does not pick.
    await clickRoles(user, 'admin')
    expect(await pickedRoles(user)).toEqual(['linguist'])
    expect(screen.queryByTestId('member-role-locked')).toBeNull()
  })

  it('offers an enabled member every team role', async () => {
    const user = userEvent.setup()
    renderPage({ m: member({ role: 'linguist' }) })
    await loaded()
    await waitFor(() => expect(api.getMe).toHaveBeenCalled())
    const off = await withRolesOpen(user, () => TEAM_ROLES.filter(r => roleOption(r).getAttribute('aria-disabled') === 'true'))
    expect(off).toEqual([])
  })

  it('describes what disabling does in an ordinary org', async () => {
    const user = userEvent.setup()
    renderPage()
    await user.click(await screen.findByTestId('member-disable'))
    expect(screen.getByRole('alertdialog')).toHaveTextContent('Their open tasks become unassigned.')
  })

  it('speaks of the portal and past projects for a customer', async () => {
    const user = userEvent.setup()
    const customer = member({ role: 'customer' })
    render(<QueryClientProvider client={newClient()}><MemberAccess member={customer} vendor={false} /></QueryClientProvider>)
    expect(await screen.findByText(/stop this customer from using the portal at once/)).toHaveTextContent(
      'Disable access to stop this customer from using the portal at once, for example when they leave. Their account and past projects stay.')
    await user.click(screen.getByTestId('member-disable'))
    expect(screen.getByRole('alertdialog')).toHaveTextContent(
      'Dana loses access to this organization now. Their open tasks become unassigned. Their account and past projects stay, and you can enable them again.')
  })

  it('hides Disable access on your own page', async () => {
    api.getMe.mockResolvedValue({ ...ME, id: dana.id, tenant_kind: 'vendor' })
    renderPage()
    await loaded()
    await waitFor(() => expect(api.getMe).toHaveBeenCalled())
    expect(screen.queryByTestId('member-disable')).toBeNull()
    expect(screen.queryByTestId('member-status-current')).toBeNull()
  })

  it('disables after the confirm and then says an admin turned the access off', async () => {
    const user = userEvent.setup()
    renderPage()
    await user.click(await screen.findByTestId('member-disable'))
    expect(api.disableMember).not.toHaveBeenCalled()
    await user.click(screen.getByTestId('member-disable-confirm'))

    await waitFor(() => expect(api.disableMember).toHaveBeenCalledWith(dana.id))
    expect(await screen.findByTestId('member-access-disabled')).toHaveTextContent('An admin turned this access off.')
    expect(toast.success).toHaveBeenCalledWith('Dana can no longer use this organization. 1 task went back to the queue.')
    expect(screen.queryByTestId('member-disable')).toBeNull()
  })

  it("in a vendor org, the page's Save disables after the confirm, then goes back to the team", async () => {
    const user = userEvent.setup()
    renderPage({ vendor: true })
    await user.click(await screen.findByTestId('member-status-picker-disabled'))
    await user.type(screen.getByTestId('member-status-note'), 'left the agency')
    await user.click(saveButton())
    expect(api.setMemberStatus).not.toHaveBeenCalled()
    await user.click(screen.getByTestId('member-save-confirm'))

    await waitFor(() => expect(api.setMemberStatus).toHaveBeenCalledWith(dana.id, { status: 'disabled', note: 'left the agency' }))
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Dana is now disabled. 1 open task went back to the queue.'))
    expect(await screen.findByTestId('team-list')).toBeInTheDocument()
    expect(api.disableMember).not.toHaveBeenCalled()
  })

  it('in a vendor org, saves a role and a status together with one Save', async () => {
    const user = userEvent.setup()
    api.setMemberStatus.mockResolvedValue({ returned_tasks: 0 })
    renderPage({ vendor: true })
    await loaded()
    await user.click(await screen.findByTestId('member-status-picker-on_hold'))
    await clickRoles(user, 'admin')
    await user.click(saveButton())

    expect(await screen.findByTestId('team-list')).toBeInTheDocument()
    expect(api.updateMemberRoles).toHaveBeenCalledWith(7, ['admin'])
    expect(api.setMemberStatus).toHaveBeenCalledWith(7, { status: 'on_hold', note: null, on_hold_until: null })
    expect(toast.success).toHaveBeenCalledWith('Dana is now Admin. Dana is now on hold.')
  })

  it('reloads the lists a disable changes: pickers, tasks, workflows, projects', async () => {
    const user = userEvent.setup()
    const qc = newClient()
    const invalidate = vi.spyOn(qc, 'invalidateQueries')
    renderPage({ qc })
    await user.click(await screen.findByTestId('member-disable'))
    await user.click(screen.getByTestId('member-disable-confirm'))
    await screen.findByTestId('member-access-disabled')
    for (const queryKey of [queryKeys.members.all, queryKeys.usersByPair.all, queryKeys.assignCandidates.all, queryKeys.tasks.all, queryKeys.workflows.all, queryKeys.projects.all]) {
      expect(invalidate).toHaveBeenCalledWith({ queryKey })
    }
  })

  it('enables, and the page shows the access back on', async () => {
    const user = userEvent.setup()
    const qc = newClient()
    const invalidate = vi.spyOn(qc, 'invalidateQueries')
    renderPage({ m: disabled(dana), qc })
    await user.click(await screen.findByRole('button', { name: /^Enable / }))
    await waitFor(() => expect(api.enableMember).toHaveBeenCalledWith(dana.id))
    await waitFor(() => expect(screen.queryByTestId('member-access-disabled')).toBeNull())
    expect(invalidate).toHaveBeenCalledWith({ queryKey: queryKeys.usersByPair.all })
  })

  it('in a vendor org, gives access back by picking Active, and reloads the "nobody can take" warning', async () => {
    const user = userEvent.setup()
    const qc = newClient()
    const invalidate = vi.spyOn(qc, 'invalidateQueries')
    api.setMemberStatus.mockResolvedValue({ returned_tasks: 0 })
    renderPage({ vendor: true, m: disabled(dana, 'offboarded', { status: { status: 'disabled', on_hold_until: null, note: null } }), qc })
    // The picker shows once the viewer is known, which is when Enable would.
    const active = await screen.findByTestId('member-status-picker-active')
    expect(screen.queryByRole('button', { name: /^Enable / })).toBeNull()
    expect(screen.getByTestId('member-status-current')).toHaveTextContent('Disabled')
    await user.click(active)
    await user.click(saveButton())
    await waitFor(() => expect(api.setMemberStatus).toHaveBeenCalledWith(dana.id, { status: 'active', note: null }))
    await waitFor(() => expect(invalidate).toHaveBeenCalledWith({ queryKey: queryKeys.vendorWork.all }))
    expect(await screen.findByTestId('team-list')).toBeInTheDocument()
  })

  it('drops a picked role that disabling makes unavailable, and keeps one it allows', async () => {
    const user = userEvent.setup()
    const { unmount } = renderPage()
    await loaded()
    await clickRoles(user, 'admin')
    await user.click(screen.getByTestId('member-disable'))
    await user.click(screen.getByTestId('member-disable-confirm'))
    await screen.findByTestId('member-access-disabled')
    expect(await pickedRoles(user)).toEqual(['project_manager'])
    unmount()

    renderPage()
    await loaded()
    await clickRoles(user, 'linguist', 'project_manager')
    await user.click(screen.getByTestId('member-disable'))
    await user.click(screen.getByTestId('member-disable-confirm'))
    await screen.findByTestId('member-access-disabled')
    expect(await pickedRoles(user)).toEqual(['linguist'])
  })

  it('says why the access is off: 90 days unused, or an admin', async () => {
    const { unmount } = renderPage({ vendor: true, m: disabled(dana, 'inactive') })
    expect(await screen.findByTestId('member-access-disabled')).toHaveTextContent('90 days')
    unmount()
    renderPage({ vendor: true, m: disabled(dana, 'offboarded') })
    expect(await screen.findByTestId('member-access-disabled')).toHaveTextContent('An admin turned this access off.')
  })

  it('says when an admin archived the member', async () => {
    renderPage({ vendor: true, m: disabled(dana, 'archived', { status: { status: 'archived', on_hold_until: null, note: null } }) })
    expect(await screen.findByTestId('member-access-disabled')).toHaveTextContent('An admin archived this member: the work together ended.')
    expect(screen.getByTestId('member-status-current')).toHaveTextContent('Archived')
  })
})

describe('MemberPage saving', () => {
  it('keeps Save disabled until the roles or the pairs change', async () => {
    const user = userEvent.setup()
    renderPage()
    await loaded()

    expect(saveButton()).toHaveAttribute('aria-disabled', 'true')
    await user.click(saveButton())
    expect(api.updateMemberRoles).not.toHaveBeenCalled()
    expect(api.replaceUserLanguagePairs).not.toHaveBeenCalled()

    await clickRoles(user, 'admin')
    expect(saveButton()).not.toHaveAttribute('aria-disabled')
    await clickRoles(user, 'project_manager')
    expect(saveButton()).toHaveAttribute('aria-disabled', 'true')
  })

  it('saves a role change alone without touching the pairs, then goes back to the team', async () => {
    const user = userEvent.setup()
    renderPage()
    await loaded()

    await clickRoles(user, 'admin')
    await user.click(saveButton())

    expect(await screen.findByTestId('team-list')).toBeInTheDocument()
    expect(api.updateMemberRoles).toHaveBeenCalledWith(7, ['admin'])
    expect(api.replaceUserLanguagePairs).not.toHaveBeenCalled()
    expect(toast.success).toHaveBeenCalledWith('Dana is now Admin.')
  })

  it('saves the roles and the pairs together with one Save', async () => {
    const user = userEvent.setup()
    renderPage()
    await loaded()

    await clickRoles(user, 'linguist')
    await user.click(screen.getByRole('button', { name: 'Remove row 2' }))
    await user.click(saveButton())

    expect(await screen.findByTestId('team-list')).toBeInTheDocument()
    expect(api.updateMemberRoles).toHaveBeenCalledWith(7, ['project_manager', 'linguist'])
    expect(api.replaceUserLanguagePairs).toHaveBeenCalledWith(7, [{ source_lang: 'en', target_lang: 'de', row_group: 0 }])
    expect(toast.success).toHaveBeenCalledWith('Dana is now Project manager and Linguist. Language pairs saved.')
  })

  it('reloads the member after a saved role and stays when the pairs then fail', async () => {
    api.replaceUserLanguagePairs.mockRejectedValue(new Error('server unavailable'))
    const user = userEvent.setup()
    const qc = newClient()
    const invalidate = vi.spyOn(qc, 'invalidateQueries')
    renderPage({ qc })
    await loaded()

    await clickRoles(user, 'linguist')
    await user.click(screen.getByRole('button', { name: 'Remove row 2' }))
    await user.click(saveButton())

    await waitFor(() => expect(toast.error).toHaveBeenCalled())
    expect(api.updateMemberRoles).toHaveBeenCalledWith(7, ['project_manager', 'linguist'])
    expect(invalidate).toHaveBeenCalledWith({ queryKey: queryKeys.members.all })
    expect(screen.queryByTestId('team-list')).toBeNull()
    expect(screen.getByTestId('member-page')).toBeInTheDocument()
  })

  it('asks before switching a member down to linguist', async () => {
    const user = userEvent.setup()
    renderPage()
    await loaded()

    await clickRoles(user, 'linguist', 'project_manager')
    await user.click(saveButton())

    const confirm = await screen.findByRole('alertdialog')
    expect(confirm).toHaveTextContent('Change role to Linguist?')
    expect(confirm).toHaveTextContent('see only the tasks assigned to them')
    expect(api.updateMemberRoles).not.toHaveBeenCalled()

    await user.click(within(confirm).getByRole('button', { name: 'Change to linguist' }))
    await waitFor(() => expect(api.updateMemberRoles).toHaveBeenCalledWith(7, ['linguist']))
  })

  it('asks before removing every pair', async () => {
    const user = userEvent.setup()
    renderPage()
    await loaded()

    await user.click(screen.getByRole('button', { name: 'Remove row 2' }))
    await user.click(screen.getByRole('button', { name: 'Remove row 1' }))
    await user.click(saveButton())

    const confirm = await screen.findByRole('alertdialog')
    expect(confirm).toHaveTextContent('Remove all language pairs for Dana?')
    expect(api.replaceUserLanguagePairs).not.toHaveBeenCalled()

    await user.click(within(confirm).getByRole('button', { name: 'Remove all' }))
    await waitFor(() => expect(api.replaceUserLanguagePairs).toHaveBeenCalledWith(7, []))
  })
})

describe('MemberPage while the saved pairs are not loaded', () => {
  it('a failed load shows Retry, and a role change saves without erasing the pairs', async () => {
    api.listUserLanguagePairs.mockRejectedValue(new Error('server unavailable'))
    const user = userEvent.setup()
    renderPage()

    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent("Couldn't load the language pairs: server unavailable")
    expect(within(alert).getByRole('button', { name: 'Retry' })).toBeInTheDocument()
    expect(screen.queryByTestId('pair-row-0')).not.toBeInTheDocument()

    await clickRoles(user, 'admin')
    await user.click(saveButton())
    await waitFor(() => expect(api.updateMemberRoles).toHaveBeenCalledWith(7, ['admin']))
    expect(api.replaceUserLanguagePairs).not.toHaveBeenCalled()
  })

  it('Retry that succeeds shows the saved pairs', async () => {
    api.listUserLanguagePairs
      .mockRejectedValueOnce(new Error('server unavailable'))
      .mockResolvedValue(twoRows)
    const user = userEvent.setup()
    renderPage()

    await user.click(await screen.findByRole('button', { name: 'Retry' }))

    expect(await screen.findByText('2 pairs:')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('a role change while the pairs are loading saves only the role', async () => {
    api.listUserLanguagePairs.mockReturnValue(new Promise(() => {}))
    const user = userEvent.setup()
    renderPage()

    await screen.findByText('Loading…')
    await clickRoles(user, 'admin')
    await user.click(saveButton())

    await waitFor(() => expect(api.updateMemberRoles).toHaveBeenCalledWith(7, ['admin']))
    expect(api.replaceUserLanguagePairs).not.toHaveBeenCalled()
  })
})
