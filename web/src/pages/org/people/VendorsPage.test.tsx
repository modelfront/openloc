import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import type { Invite, UserProfile, VendorOrg } from '@/api'
import { chipSurfaceClass } from '@/components/ui/chip'
import { Where } from '@/test/router'
import { vendorOrg } from './vendor-test-fixtures'
import { VendorsCard } from './VendorsPage'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

const api = vi.hoisted(() => ({
  getMe: vi.fn(),
  listVendorOrgs: vi.fn(),
  getVendorOrgFacets: vi.fn(),
  listInvites: vi.fn(),
  listAcceptedInvites: vi.fn(),
  createInvite: vi.fn(),
  listLanguages: vi.fn(),
}))
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))

const CUSTOMER_OWNER: Partial<UserProfile> = { id: 1, role: 'owner', tenant_kind: 'customer', tenant_name: 'Example Org' }

const admin = (user_id: number, email: string, more: Partial<VendorOrg['admins'][number]> = {}) =>
  ({ user_id, email, disabled: false, offboarded: false, archived: false, email_changed: false, ...more })
const ACME = vendorOrg({
  admins: [admin(41, 'vera@acme.test'), admin(42, 'max@acme.test')],
  language_pairs: [{ source_lang: 'en', target_lang: 'de' }, { source_lang: 'en', target_lang: 'fr' }],
})
const vendorPage = (data: VendorOrg[], total = data.length) => ({ data, cursor: data.length, has_more: false, total })

const vendorInvite = (id: number, accepted: boolean): Invite => ({
  id, tenant_id: 1, email: `boss${id}@vendor.com`, role: 'admin', kind: 'vendor_org', vendor_org_name: `Vendor ${id}`, invited_by: 1,
  accepted_at: accepted ? '2026-10-20T00:00:00Z' : null, expires_at: '2026-12-31T00:00:00Z', created_at: '2026-10-01T00:00:00Z',
})

function renderPage(url = '/org/people/vendors') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[url]}>
        <Routes>
          <Route path="/org/people/vendors" element={<VendorsCard />} />
        </Routes>
        <Where path />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  Object.values(api).forEach(f => f.mockReset())
  api.getMe.mockResolvedValue(CUSTOMER_OWNER)
  api.listVendorOrgs.mockResolvedValue(vendorPage([]))
  api.getVendorOrgFacets.mockResolvedValue({ sources: [], targets: [] })
  api.listInvites.mockResolvedValue([])
  api.listAcceptedInvites.mockResolvedValue({ data: [], cursor: 0, has_more: false, total: 0 })
  api.listLanguages.mockResolvedValue([])
})

describe('VendorsCard list', () => {
  it('lists the vendor orgs: admins and languages', async () => {
    api.listVendorOrgs.mockResolvedValue(vendorPage([ACME]))
    renderPage()
    const row = await screen.findByTestId('vendor-org-row-4')
    expect(row).toHaveTextContent('Acme Vendors')
    expect(within(row).getAllByTestId('vendor-admin-4').map(e => e.textContent)).toEqual(['vera@acme.test', 'max@acme.test'])
    expect(within(row).getByTestId('vendor-pairs-4')).toHaveTextContent(/en.*de, fr/)
  })

  it('marks each disabled admin of a vendor, the active one first', async () => {
    api.listVendorOrgs.mockResolvedValue(vendorPage([{ ...ACME, admins: [
      admin(42, 'max@acme.test', { disabled: true }), admin(43, 'ida@acme.test', { disabled: true }), admin(41, 'vera@acme.test'),
    ] }]))
    renderPage()
    const row = await screen.findByTestId('vendor-org-row-4')
    const lines = within(row).getAllByTestId('vendor-admin-row-4')
    expect(lines.map(l => within(l).getByTestId('vendor-admin-4').textContent)).toEqual(['vera@acme.test', 'max@acme.test', 'ida@acme.test'])
    expect(lines.map(l => within(l).queryByTestId('member-disabled') !== null)).toEqual([false, true, true])
    expect(within(row).getByTestId('vendor-status-4')).toHaveTextContent('Active')
  })

  it('shows a vendor this org turned off as Disabled, its row not dimmed; its admins keep their own chips', async () => {
    api.listVendorOrgs.mockResolvedValue(vendorPage([
      { ...ACME, disabled_at: '2026-11-19T10:00:00Z', status: { status: 'disabled', on_hold_until: null, note: 'contract ended' },
        admins: [admin(41, 'vera@acme.test'), admin(42, 'max@acme.test', { disabled: true })] },
      { ...ACME, id: 5, name: 'Beta Vendors' },
    ]))
    renderPage()
    const row = await screen.findByTestId('vendor-org-row-4')
    expect(within(row).getByTestId('vendor-status-4')).toHaveTextContent('Disabled')
    const lines = within(row).getAllByTestId('vendor-admin-row-4')
    expect(lines.map(l => within(l).queryByTestId('member-disabled') !== null)).toEqual([false, true])
    // The Status chip says it: the row looks like any other.
    expect(row).not.toHaveClass(chipSurfaceClass('yellow').split(' ')[0])
    expect(within(screen.getByTestId('vendor-org-row-5')).getByTestId('vendor-status-5')).toHaveTextContent('Active')
  })

  it('leaves archived vendors out until the Vendor status filter asks for them, in its own URL param', async () => {
    const user = userEvent.setup()
    api.listVendorOrgs.mockResolvedValue(vendorPage([ACME]))
    renderPage()
    await screen.findByTestId('vendor-org-row-4')
    expect(api.listVendorOrgs).toHaveBeenCalledWith(expect.not.objectContaining({ status: expect.anything() }), 0, expect.any(Number))
    // The heading counts every vendor, archived ones too.
    expect(api.listVendorOrgs).toHaveBeenCalledWith({ status: 'all' }, 0, 1)
    await user.click(screen.getByTestId('vendor-filter-status'))
    await user.click(await screen.findByTestId('vendor-filter-status-archived'))
    await waitFor(() => expect(api.listVendorOrgs).toHaveBeenCalledWith(expect.objectContaining({ status: 'archived' }), 0, expect.any(Number)))
    expect(screen.getByTestId('where')).toHaveTextContent('vstate=archived')
  })

  it('counts archived vendors in the heading, and says where they are when only they exist', async () => {
    api.listVendorOrgs.mockImplementation((filters: { status?: string }) =>
      Promise.resolve(filters?.status === 'all' ? vendorPage([ACME, ACME, ACME].map((v, i) => ({ ...v, id: 10 + i }))) : vendorPage([])))
    renderPage()
    expect(await screen.findByText('Every vendor is archived. Set Vendor status to Archived to see them.')).toBeInTheDocument()
    expect(await screen.findByText(/^3 vendors/)).toBeInTheDocument()
  })

  it('marks an admin the vendor archived with the Archived chip', async () => {
    api.listVendorOrgs.mockResolvedValue(vendorPage([
      { ...ACME, admins: [admin(41, 'vera@acme.test'), admin(42, 'max@acme.test', { disabled: true, archived: true })] },
    ]))
    renderPage()
    const row = await screen.findByTestId('vendor-org-row-4')
    const lines = within(row).getAllByTestId('vendor-admin-row-4')
    expect(lines.map(l => within(l).queryByTestId('vendor-status-archived') !== null)).toEqual([false, true])
    expect(within(lines[1]).queryByTestId('member-disabled')).toBeNull()
  })

  it("shows each of a vendor's switches as an icon, on or off", async () => {
    api.listVendorOrgs.mockResolvedValue(vendorPage([
      { ...ACME, linguist_comments: true },
      { ...ACME, id: 5, name: 'Beta Vendors', ai_access: { mcp: false, assistant: false, edits: true }, online_only: true, linguist_comments: false },
    ]))
    renderPage()
    const states = async (id: number) => {
      const icons = within(await screen.findByTestId(`vendor-switches-${id}`)).getAllByTestId(/^vendor-switch-/)
      return icons.map(i => [i.dataset.testid!.replace(/^vendor-switch-|-\d+$/g, ''), i.dataset.state])
    }
    expect(await states(4)).toEqual([['mcp', 'on'], ['assistant', 'on'], ['edits', 'on'], ['online_only', 'off'], ['linguist_comments', 'on']])
    expect(await states(5)).toEqual([['mcp', 'off'], ['assistant', 'off'], ['edits', 'off'], ['online_only', 'on'], ['linguist_comments', 'off']])
  })

  it('marks an admin the vendor itself disabled as offboarded', async () => {
    api.listVendorOrgs.mockResolvedValue(vendorPage([{ ...ACME, admins: [admin(41, 'vera@acme.test'), admin(44, 'ola@acme.test', { disabled: true, offboarded: true })] }]))
    renderPage()
    const [, ola] = within(await screen.findByTestId('vendor-org-row-4')).getAllByTestId('vendor-admin-row-4')
    expect(within(ola).getByTestId('member-offboarded')).toBeInTheDocument()
    expect(within(ola).queryByTestId('member-disabled')).toBeNull()
  })

  it('says so when there are no vendors', async () => {
    renderPage()
    expect(await screen.findByText(/No vendors yet/)).toBeInTheDocument()
  })

  it('searches vendors as you type', async () => {
    const user = userEvent.setup()
    renderPage()
    await user.type(await screen.findByTestId('vendor-search'), 'acme')
    await waitFor(() => expect(api.listVendorOrgs).toHaveBeenLastCalledWith({ q: 'acme' }, 0, 10))
  })

  it('reads its filters and page from the URL, and clears them', async () => {
    const user = userEvent.setup()
    api.listVendorOrgs.mockResolvedValue(vendorPage([ACME], 40))
    renderPage('/org/people/vendors?vsource=en&vtarget=de&vpage=2')
    await waitFor(() => expect(api.listVendorOrgs).toHaveBeenCalledWith({ source: 'en', target: 'de' }, 10, 10))
    await user.click(await screen.findByTestId('vendor-filter-clear'))
    await waitFor(() => expect(api.listVendorOrgs).toHaveBeenLastCalledWith({}, 0, 10))
  })
})

describe('VendorsCard Show filter', () => {
  it('shows the pending vendor invites with the vendor name, without the language filters', async () => {
    const user = userEvent.setup()
    api.listInvites.mockResolvedValue([vendorInvite(21, false)])
    renderPage()
    await user.click(await screen.findByTestId('filter-status'))
    await user.click(await screen.findByRole('button', { name: 'Pending invites' }))
    const row = await screen.findByTestId('org-invite-row-21')
    expect(api.listInvites).toHaveBeenCalledWith({ status: 'pending', group: 'vendor' })
    expect(within(row).getByText('Vendor 21')).toBeInTheDocument()
    expect(within(row).getByText('Vendor org admin')).toBeInTheDocument()
    expect(screen.queryByTestId('vendor-filter-source')).toBeNull()
    expect(screen.queryByTestId('vendor-pages')).toBeNull()
  })

  it('shows the accepted vendor invites, searched by the same box', async () => {
    const user = userEvent.setup()
    api.listAcceptedInvites.mockResolvedValue({ data: [vendorInvite(22, true)], cursor: 1, has_more: false, total: 1 })
    renderPage('/org/people/vendors?vstatus=accepted')
    const row = await screen.findByTestId('org-invite-accepted-22')
    expect(within(row).getByText('Vendor org admin')).toBeInTheDocument()
    expect(within(row).queryByText('Admin')).toBeNull()
    await user.type(screen.getByTestId('vendor-search'), 'boss')
    await waitFor(() => expect(api.listAcceptedInvites).toHaveBeenLastCalledWith('boss', 0, 10, 'vendor'))
    expect(api.listVendorOrgs).not.toHaveBeenCalled()
  })
})

describe('VendorsCard invite', () => {
  it('puts Invite vendor in the Vendors header with the mail icon', async () => {
    renderPage()
    const vendors = (await screen.findByRole('heading', { name: 'Vendors' })).closest('section')!
    const open = within(vendors).getByTestId('vendor-invite-open')
    expect(open.querySelector('.lucide-mail')).not.toBeNull()
    expect(open.querySelector('.lucide-languages')).toBeNull()
  })

  it('invites a vendor org by name and admin email, with no role to pick', async () => {
    const user = userEvent.setup()
    api.createInvite.mockResolvedValue({})
    renderPage()
    await user.click(await screen.findByRole('button', { name: 'Invite vendor' }))
    const email = screen.getByTestId('vendor-invite-email')
    expect(email.closest('form')!.querySelector('[data-slot="combobox-trigger"], select')).toBeNull()
    await user.type(screen.getByTestId('vendor-invite-org-name'), 'Acme Translations')
    await user.type(email, ' boss@vendor.com ')
    await user.click(screen.getByTestId('vendor-invite-submit'))
    await waitFor(() => expect(api.createInvite).toHaveBeenCalledWith('boss@vendor.com', 'admin', 'Acme Translations'))
  })
})
