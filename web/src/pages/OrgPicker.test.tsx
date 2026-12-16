import { describe, it, expect, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { Org } from '../api'

const ORGS: Org[] = [
  { tenant_id: 1, tenant_name: 'Example Org', tenant_slug: 'example-org', role: 'owner', tenant_kind: 'customer', client_org_name: null, disabled_at: null, disabled_reason: null },
  { tenant_id: 2, tenant_name: 'Acme Vendors', tenant_slug: 'acme-vendors', role: 'admin', tenant_kind: 'vendor', client_org_name: 'Example Org', disabled_at: null, disabled_reason: null },
  { tenant_id: 3, tenant_name: 'Quiet Vendors', tenant_slug: 'quiet-vendors', role: 'linguist', tenant_kind: 'vendor', client_org_name: 'Example Org', disabled_at: '2026-10-01T00:00:00Z', disabled_reason: 'inactive' },
  { tenant_id: 4, tenant_name: 'Moved Org', tenant_slug: 'moved-org', role: 'admin', tenant_kind: 'customer', client_org_name: null, disabled_at: '2026-11-01T00:00:00Z', disabled_reason: 'email_changed' },
]

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api')
  return {
    ...actual,
    listOrgs: () => Promise.resolve(ORGS),
    getMe: () => Promise.resolve({ id: 1, email: 'me@example.com', name: 'Me', needs_org_selection: true }),
    getAuthConfig: () => Promise.resolve({ google_enabled: false, microsoft_enabled: false, dev_login_enabled: false, hosting_region: 'eu' }),
  }
})

import OrgPicker from './OrgPicker'

function Address() {
  const { pathname, search } = useLocation()
  return <div data-testid="address">{pathname + search}</div>
}

describe('OrgPicker', () => {
  it('says which client a vendor org works for, and nothing extra on other orgs', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter><OrgPicker /></MemoryRouter>
      </QueryClientProvider>,
    )
    expect(await screen.findByTestId('org-vendor-for-2')).toHaveTextContent('Vendor for Example Org')
    expect(await screen.findByTestId('hosting-region')).toHaveTextContent('You’re on EU hosting. Your data is stored in the EU.')
    expect(screen.getByTestId('org-vendor-for-2').closest('button')).toHaveTextContent('Acme Vendors')
    expect(screen.queryByTestId('org-vendor-for-1')).toBeNull()
    expect(screen.getAllByText(/^Vendor for/)).toHaveLength(2)
    // Each vendor org carries the Vendor chip; the customer org does not.
    expect(screen.getAllByTestId('org-kind-vendor')).toHaveLength(2)
    expect(screen.getByText('Example Org').closest('button')).not.toContainElement(screen.getAllByTestId('org-kind-vendor')[0])
    expect(screen.getByTestId('org-vendor-for-2').closest('button')).toContainElement(screen.getAllByTestId('org-kind-vendor')[0])
  })

  it('shows a disabled membership as disabled, and it cannot be entered', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter><OrgPicker /></MemoryRouter>
      </QueryClientProvider>,
    )
    const note = await screen.findByTestId('org-disabled-3')
    expect(note).toHaveTextContent('Ask its admin to enable your access')
    const card = note.closest('button')!
    expect(card).toBeDisabled()
    expect(card).toHaveTextContent('Disabled')
    expect(screen.getByTestId('org-vendor-for-2').closest('button')).toBeEnabled()
    expect(screen.queryByTestId('org-disabled-2')).toBeNull()
  })

  it('says why each disabled org is closed, by the reason', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(<QueryClientProvider client={qc}><MemoryRouter><OrgPicker /></MemoryRouter></QueryClientProvider>)
    expect(await screen.findByTestId('org-disabled-3')).toHaveTextContent('Not used for 90 days.')
    expect(screen.getByTestId('org-disabled-4')).toHaveTextContent('Ask an owner or admin to enable your access.')
    expect(screen.getByTestId('org-disabled-4').closest('button')).toBeDisabled()
    expect(screen.getByTestId('org-disabled-4').closest('button')).toContainElement(screen.getByTestId('member-email-changed'))
  })

  it('shows the email with Change sign-in email, and after a change no extra notice', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={['/select-org?email_changed=1']}><OrgPicker /></MemoryRouter></QueryClientProvider>)
    expect(await screen.findByTestId('org-picker-email')).toHaveTextContent('me@example.com')
    expect(screen.getByTestId('org-picker-change-email')).toHaveTextContent('Change sign-in email')
    expect(screen.getAllByText('Ask an owner or admin to enable your access.')).toHaveLength(1)
    expect(document.querySelector('[data-slot="alert"]')).toBeNull()
  })

  it('says why a Google or Microsoft email change was refused, and drops the code from the address', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={['/select-org?email_change_error=email_change_blocked']}><OrgPicker /><Address /></MemoryRouter></QueryClientProvider>)
    expect(await screen.findByTestId('email-change-error')).toHaveTextContent('Someone else in each of your organizations must be able to enable you first.')
    await waitFor(() => expect(screen.getByTestId('address')).toHaveTextContent(/^\/select-org$/))
  })
})
