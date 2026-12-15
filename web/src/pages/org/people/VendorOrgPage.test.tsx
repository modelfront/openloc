import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)
vi.mock('../OrgPageFrame', async () => (await import('@/test/people-page-mock')).orgFrameMock)
vi.mock('./TeamPage', async () => (await import('@/test/people-page-mock')).peopleCardsMock)
vi.mock('./VendorsPage', async () => (await import('@/test/people-page-mock')).peopleCardsMock)
vi.mock('./CustomersListPage', async (importOriginal) => ({
  ...(await importOriginal<object>()), ...(await import('@/test/people-page-mock')).peopleCardsMock,
}))

const api = vi.hoisted(() => ({
  getVendorOrg: vi.fn(),
  setVendorStatus: vi.fn(),
  setVendorLimits: vi.fn(),
  enableVendorAdmin: vi.fn(),
  listStepDefinitions: vi.fn(),
  listLabels: vi.fn(),
}))
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))

import { toast } from 'sonner'
import { ApiError, type VendorOrg } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import VendorOrgPage from './VendorOrgPage'
import { vendorOrg } from './vendor-test-fixtures'

const ACME = vendorOrg({
  admins: [
    { user_id: 41, email: 'vera@acme.test', disabled: false, offboarded: false, archived: false, email_changed: false },
    { user_id: 42, email: 'idle@acme.test', disabled: true, offboarded: false, archived: false, email_changed: false },
    { user_id: 43, email: 'gone@acme.test', disabled: true, offboarded: true, archived: false, email_changed: false },
    { user_id: 44, email: 'moved@acme.test', disabled: true, offboarded: false, archived: false, email_changed: true },
    { user_id: 45, email: 'archived@acme.test', disabled: true, offboarded: false, archived: true, email_changed: false },
  ],
})

function renderPage(org: VendorOrg = ACME, id = org.id) {
  api.getVendorOrg.mockResolvedValue(org)
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[`/org/people/vendors/${id}`]}>
        <Routes>
          <Route path="/org/people/vendors" element={<p data-testid="vendors-list" />} />
          <Route path="/org/people/vendors/:vendorId" element={<VendorOrgPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return qc
}

beforeEach(() => {
  Object.values(api).forEach(f => f.mockReset())
  api.setVendorStatus.mockResolvedValue({ returned_tasks: 3, cleared_defaults: 1 })
  api.setVendorLimits.mockResolvedValue({ steps: [{ id: 5, name: 'Review' }], domains: [] })
  api.enableVendorAdmin.mockResolvedValue({ status: 'ok' })
  api.listStepDefinitions.mockResolvedValue([{ id: 5, name: 'Review', step_type: 'human' }])
  api.listLabels.mockResolvedValue([])
})

describe('VendorOrgPage', () => {
  it('names the vendor in a dialog over the People page and reads it by its id', async () => {
    renderPage()
    expect(await screen.findByRole('dialog', { name: 'Acme Vendors' })).toBeInTheDocument()
    expect(screen.getByTestId('people-team-card')).toBeInTheDocument()
    expect(api.getVendorOrg).toHaveBeenCalledWith(4)
    for (const title of ['Admins', 'AI access', 'File access', 'Steps and domains', 'Status']) {
      expect(screen.getByRole('heading', { name: title })).toBeInTheDocument()
    }
  })

  it('says so for a vendor that is not one of yours, with a way back', async () => {
    api.getVendorOrg.mockRejectedValue(new ApiError(404, 'not found'))
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/org/people/vendors/99']}>
          <Routes><Route path="/org/people/vendors/:vendorId" element={<VendorOrgPage />} /></Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    expect(await screen.findByText(/This vendor is not one of yours\./)).toBeInTheDocument()
    expect(screen.getByRole('dialog', { name: 'Not found' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Back to the vendors' })).toHaveAttribute('href', '/org/people/vendors')
  })

  it('offers Enable on an idle admin, not on one the vendor disabled itself', async () => {
    const user = userEvent.setup()
    renderPage()
    await user.click(await screen.findByRole('button', { name: 'Enable idle@acme.test' }))
    await waitFor(() => expect(api.enableVendorAdmin).toHaveBeenCalledWith(4, 42))
    expect(screen.queryByRole('button', { name: 'Enable gone@acme.test' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Enable vera@acme.test' })).toBeNull()
    expect(screen.getByTestId('vendor-dialog-admin-offboarded-43')).toHaveTextContent('Disabled by the vendor')
    // No chip on the admins: Enable marks the disabled ones.
    expect(within(screen.getByTestId('vendor-dialog-admin-42')).queryByTestId('member-disabled')).toBeNull()
  })

  it('offers no Enable on an admin who changed their own email: the vendor enables them', async () => {
    renderPage()
    expect(await screen.findByTestId('vendor-dialog-admin-email-changed-44')).toHaveTextContent('Changed their email; the vendor enables them')
    expect(screen.queryByRole('button', { name: 'Enable moved@acme.test' })).toBeNull()
  })

  it('offers no Enable on an admin the vendor archived', async () => {
    renderPage()
    expect(await screen.findByTestId('vendor-dialog-admin-archived-45')).toHaveTextContent('Archived by the vendor')
    expect(screen.queryByRole('button', { name: 'Enable archived@acme.test' })).toBeNull()
  })

  it("shows the vendor's stored comment switch", async () => {
    renderPage({ ...ACME, linguist_comments: true })
    expect(await screen.findByRole('switch', { name: 'Comments from linguists' })).toBeChecked()
  })

  it('has one Save, with nothing to save until something changes', async () => {
    renderPage()
    expect(await screen.findByTestId('vendor-org-save')).toHaveAttribute('aria-disabled', 'true')
    expect(screen.getAllByRole('button', { name: 'Save' })).toHaveLength(1)
  })

  it('disables the vendor after the confirm, with no note needed, says what came back and goes back to the list', async () => {
    const user = userEvent.setup()
    renderPage()
    expect(await screen.findByTestId('vendor-org-status-current')).toHaveTextContent('Active')
    await user.click(screen.getByTestId('vendor-org-status-picker-disabled'))
    await user.click(screen.getByTestId('vendor-org-save'))
    expect(api.setVendorStatus).not.toHaveBeenCalled()
    await user.click(screen.getByTestId('vendor-org-save-confirm'))
    await waitFor(() => expect(api.setVendorStatus).toHaveBeenCalledWith(4, { status: 'disabled', note: null }))
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith(
      'Acme Vendors is now disabled. 3 open tasks went back to you. 1 workflow step no longer default to it.',
    ))
    expect(await screen.findByTestId('vendors-list')).toBeInTheDocument()
  })

  it('puts the vendor on hold without a confirm, with no time to disable it by default', async () => {
    const user = userEvent.setup()
    api.setVendorStatus.mockResolvedValue({ returned_tasks: 0, cleared_defaults: 0 })
    renderPage()
    await user.click(await screen.findByTestId('vendor-org-status-picker-on_hold'))
    expect(screen.getByTestId('vendor-org-status-until')).toHaveTextContent('Stays on hold')
    await user.click(screen.getByTestId('vendor-org-save'))
    await waitFor(() => expect(api.setVendorStatus).toHaveBeenCalledWith(4, { status: 'on_hold', note: null, on_hold_until: null }))
  })

  it('shows a disabled vendor with its status chip and note, and gives access back by picking Active', async () => {
    const user = userEvent.setup()
    api.setVendorStatus.mockResolvedValue({ returned_tasks: 0, cleared_defaults: 0 })
    renderPage({ ...ACME, disabled_at: '2026-11-18T10:00:00Z', status: { status: 'disabled', on_hold_until: null, note: 'security incident' } })
    expect(await screen.findByTestId('vendor-org-status-current')).toHaveTextContent('Disabled')
    expect(screen.getByTestId('vendor-org-status-current')).toHaveTextContent('security incident')
    expect(screen.getByTestId('vendor-org-status-chip')).toHaveTextContent('Disabled')

    await user.click(screen.getByTestId('vendor-org-status-picker-active'))
    expect(screen.queryByTestId('vendor-org-status-note')).toBeNull()
    await user.click(screen.getByTestId('vendor-org-save'))
    await waitFor(() => expect(api.setVendorStatus).toHaveBeenCalledWith(4, { status: 'active', note: null }))
  })

  it('stays open while a save runs', async () => {
    const user = userEvent.setup()
    api.setVendorLimits.mockReturnValue(new Promise(() => {}))
    renderPage()
    await user.type(await screen.findByTestId('vendor-org-steps'), '5')
    await user.click(screen.getByTestId('vendor-org-save'))
    await user.keyboard('{Escape}')
    expect(screen.getByRole('dialog', { name: 'Acme Vendors' })).toBeInTheDocument()
  })

  it('saves the steps and the status together with one Save', async () => {
    const user = userEvent.setup()
    api.setVendorStatus.mockResolvedValue({ returned_tasks: 0, cleared_defaults: 0 })
    renderPage()
    await user.type(await screen.findByTestId('vendor-org-steps'), '5')
    await user.click(screen.getByTestId('vendor-org-status-picker-on_hold'))
    await user.click(screen.getByTestId('vendor-org-save'))

    expect(await screen.findByTestId('vendors-list')).toBeInTheDocument()
    expect(api.setVendorLimits).toHaveBeenCalledWith(4, { step_definition_ids: [5], domain_value_ids: [] })
    expect(api.setVendorStatus).toHaveBeenCalledWith(4, { status: 'on_hold', note: null, on_hold_until: null })
    expect(toast.success).toHaveBeenCalledWith('Steps and domains saved. Acme Vendors is now on hold.')
  })

  it('says the steps were saved and reloads the list when the status then fails, and stays open', async () => {
    const user = userEvent.setup()
    api.setVendorStatus.mockRejectedValue(new Error('on_hold_until must be in the future'))
    const qc = renderPage()
    const invalidate = vi.spyOn(qc, 'invalidateQueries')
    await user.type(await screen.findByTestId('vendor-org-steps'), '5')
    await user.click(screen.getByTestId('vendor-org-status-picker-on_hold'))
    await user.click(screen.getByTestId('vendor-org-save'))

    await waitFor(() => expect(toast.error).toHaveBeenCalledWith('Failed to save the vendor: on_hold_until must be in the future'))
    expect(toast.success).toHaveBeenCalledWith('Steps and domains saved.')
    expect(invalidate).toHaveBeenCalledWith({ queryKey: queryKeys.vendorOrgs.all })
    expect(screen.getByTestId('vendor-org-page')).toBeInTheDocument()
  })
})
