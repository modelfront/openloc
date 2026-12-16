import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import PlatformOrgs from './PlatformOrgs'
import { listPlatformOrgs, listPlatformOrgMembers, deletePlatformOrg, type PlatformOrg } from '../api'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock('../api', async importOriginal => ({
  ...(await importOriginal<typeof import('../api')>()),
  listPlatformOrgs: vi.fn(),
  listPlatformOrgMembers: vi.fn(),
  deletePlatformOrg: vi.fn(),
}))
vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)

const acme = {
  tenant_id: 7,
  name: 'Acme Translations',
  domain: 'example.com',
  owner_name: 'Test Owner',
  owner_email: 'test@test.com',
  status: 'approved',
  kind: 'customer',
  is_self: false,
} as unknown as PlatformOrg

function renderPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <PlatformOrgs />
    </QueryClientProvider>,
  )
}

beforeEach(() => { vi.clearAllMocks() })

describe('PlatformOrgs list load', () => {
  it('a failed load shows the error with a Retry that reloads the list', async () => {
    vi.mocked(listPlatformOrgs)
      .mockRejectedValueOnce(new Error('server unavailable'))
      .mockResolvedValue([acme])
    renderPage()

    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent("Couldn't load the organizations: server unavailable")
    expect(screen.queryByText('No organizations yet.')).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))

    expect(await screen.findByText('Acme Translations')).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument())
    expect(listPlatformOrgs).toHaveBeenCalledTimes(2)
  })

  it('an empty list shows the empty state and no error', async () => {
    vi.mocked(listPlatformOrgs).mockResolvedValue([])
    renderPage()

    expect(await screen.findByText('No organizations yet.')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})

describe('PlatformOrgs Log in as', () => {
  const own = { ...acme, tenant_id: 8, name: 'Own Org', is_self: true } as PlatformOrg
  const pending = { ...acme, tenant_id: 9, name: 'Pending Org', status: 'pending' } as PlatformOrg

  beforeEach(() => {
    vi.mocked(listPlatformOrgMembers).mockResolvedValue([
      { id: 2, name: 'Lin Guist', email: 'lin@example.com', role: 'linguist', disabled: false, two_step_enabled: false },
    ])
  })

  // One button per approved org, the operator's own included; a pending org has none.
  it('offers Log in as on approved orgs only', async () => {
    vi.mocked(listPlatformOrgs).mockResolvedValue([acme, own, pending])
    renderPage()
    await screen.findByText('Pending Org')
    expect(screen.getAllByRole('button', { name: 'Log in as' })).toHaveLength(2)
    expect(screen.getByRole('button', { name: 'Approve' })).toBeInTheDocument()
  })

  it('marks an org whose owner has not started its trial, instead of pending, with Reject but no Approve', async () => {
    vi.mocked(listPlatformOrgs).mockResolvedValue([{ ...pending, trial_waiting: true }])
    renderPage()
    expect(await screen.findByText('Trial not started')).toBeInTheDocument()
    expect(screen.queryByText('pending')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Reject' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Approve' })).not.toBeInTheDocument()
  })

  it('lists Yourself in another org but only the members in your own', async () => {
    vi.mocked(listPlatformOrgs).mockResolvedValue([acme, own])
    renderPage()
    await screen.findByText('Own Org')
    const [acmeButton, ownButton] = screen.getAllByRole('button', { name: 'Log in as' })

    fireEvent.click(acmeButton)
    await screen.findByRole('option', { name: /Lin Guist/ })
    expect(screen.getByRole('option', { name: /Yourself/ })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('option', { name: /Yourself/ })).not.toBeInTheDocument())

    fireEvent.click(ownButton)
    await screen.findByRole('option', { name: /Lin Guist/ })
    expect(screen.queryByRole('option', { name: /Yourself/ })).not.toBeInTheDocument()
  })
})

describe('PlatformOrgs Delete', () => {
  const disabled = { ...acme, tenant_id: 10, name: 'Disabled Org', status: 'suspended' } as PlatformOrg
  const rejected = { ...acme, tenant_id: 11, name: 'Rejected Org', status: 'rejected' } as PlatformOrg
  const pending = { ...acme, tenant_id: 12, name: 'Pending Org', status: 'pending' } as PlatformOrg
  const ownDisabled = { ...disabled, tenant_id: 13, name: 'Own Org', is_self: true } as PlatformOrg
  const vendor = { ...disabled, tenant_id: 14, name: 'Vendor Org', kind: 'vendor' } as PlatformOrg

  // Only a disabled or rejected customer org that is not the operator's own.
  it('offers Delete on disabled and rejected customer orgs only', async () => {
    vi.mocked(listPlatformOrgs).mockResolvedValue([acme, disabled, rejected, pending, ownDisabled, vendor])
    renderPage()
    await screen.findByText('Vendor Org')
    const deletes = screen.getAllByRole('button', { name: /^Delete / })
    expect(deletes.map(b => b.getAttribute('aria-label'))).toEqual(['Delete Disabled Org', 'Delete Rejected Org'])
  })

  it('offers no Delete when no org is disabled or rejected', async () => {
    vi.mocked(listPlatformOrgs).mockResolvedValue([acme, pending])
    renderPage()
    await screen.findByText('Pending Org')
    expect(screen.queryByRole('button', { name: /^Delete / })).not.toBeInTheDocument()
  })

  it('asks first, then deletes the org and reloads the list', async () => {
    vi.mocked(listPlatformOrgs).mockResolvedValue([disabled])
    vi.mocked(deletePlatformOrg).mockResolvedValue({ tenant_id: 10, status: 'deleting', people: 0 })
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'Delete Disabled Org' }))

    const dialog = await screen.findByRole('alertdialog')
    expect(dialog).toHaveTextContent('Delete organization?')
    expect(dialog).toHaveTextContent(
      "Disabled Org and everything in it is deleted: projects, files, translation memories, term bases and people's access. " +
      'Its test organization and its vendor organizations are deleted with it. ' +
      'People who belong to no other organization lose their accounts too. You cannot undo this.',
    )
    expect(deletePlatformOrg).not.toHaveBeenCalled()
    expect(within(dialog).queryByRole('checkbox')).not.toBeInTheDocument()

    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete' }))
    await waitFor(() => expect(vi.mocked(deletePlatformOrg).mock.calls[0]).toEqual([10]))
    await waitFor(() => expect(listPlatformOrgs).toHaveBeenCalledTimes(2))
  })
})
