import { describe, it, expect, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

const getMe = vi.fn()
vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api')
  return { ...actual, getMe: () => getMe(),
    getAuthConfig: () => Promise.resolve({ google_enabled: false, microsoft_enabled: false, dev_login_enabled: false, hosting_region: 'eu' }) }
})

import AwaitingApproval from './AwaitingApproval'

function renderPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={['/awaiting-approval']}>
        <Routes>
          <Route path="/awaiting-approval" element={<AwaitingApproval />} />
          <Route path="/free-trial" element={<p>trial page</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('AwaitingApproval', () => {
  it('sends the owner of a new organization to start its trial', async () => {
    getMe.mockResolvedValue({
      id: 1, email: 'ana@acme.test', name: 'Ana', needs_org_selection: false, tenant_id: 4, role: 'owner',
      tenant_name: 'Acme', tenant_kind: 'customer', org_pending: true, tenant_status: 'pending', trial_waiting: true,
    })
    renderPage()
    expect(await screen.findByText('trial page')).toBeInTheDocument()
  })

  it('tells a disabled vendor member why, and offers their other orgs', async () => {
    getMe.mockResolvedValue({
      id: 1, email: 'lina@acme.test', name: 'Lina', needs_org_selection: false, tenant_id: 3,
      tenant_name: 'Acme Vendors', tenant_kind: 'vendor', org_pending: false, tenant_status: 'approved',
      membership_disabled: true,
    })
    renderPage()
    expect(await screen.findByRole('heading', { name: 'Your access to Acme Vendors is disabled' })).toBeInTheDocument()
    expect(screen.getByText(/Ask an admin of Acme Vendors to\s+enable it/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Open another organization' })).toHaveAttribute('href', '/select-org')
    expect(screen.queryByText(/under review/)).toBeNull()
  })

  it('sends a disabled member of an ordinary org to an owner or admin, without the 90-day rule', async () => {
    getMe.mockResolvedValue({
      id: 1, email: 'ana@acme.test', name: 'Ana', needs_org_selection: false, tenant_id: 4,
      tenant_name: 'Acme', tenant_kind: 'customer', org_pending: false, tenant_status: 'approved',
      membership_disabled: true,
    })
    renderPage()
    expect(await screen.findByRole('heading', { name: 'Your access to Acme is disabled' })).toBeInTheDocument()
    expect(screen.getByText(/Ask an owner or admin of Acme to\s+enable it/)).toBeInTheDocument()
    expect(screen.queryByText(/90 days/)).toBeNull()
  })

  it('tells a vendor member that the client org is not active, and offers their other orgs', async () => {
    getMe.mockResolvedValue({
      id: 1, email: 'lina@acme.test', name: 'Lina', needs_org_selection: false, tenant_id: 3,
      tenant_name: 'Acme Vendors', tenant_kind: 'vendor', org_pending: true, tenant_status: 'client_inactive',
    })
    renderPage()
    expect(await screen.findByRole('heading', { name: 'Acme Vendors is not available' })).toBeInTheDocument()
    expect(screen.getByText(/The organization this vendor works for is not active right now/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Open another organization' })).toHaveAttribute('href', '/select-org')
    expect(screen.getByRole('button', { name: 'Switch account' })).toBeInTheDocument()
    expect(screen.queryByText(/under review/)).toBeNull()
  })

  it('tells a member of a vendor its client turned off, and offers their other orgs', async () => {
    getMe.mockResolvedValue({
      id: 1, email: 'lina@acme.test', name: 'Lina', needs_org_selection: false, tenant_id: 3,
      tenant_name: 'Acme Vendors', tenant_kind: 'vendor', org_pending: true, tenant_status: 'vendor_disabled',
    })
    renderPage()
    expect(await screen.findByRole('heading', { name: 'Acme Vendors is not available' })).toBeInTheDocument()
    expect(screen.getByText(/has turned off its access/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Open another organization' })).toHaveAttribute('href', '/select-org')
    expect(screen.queryByText(/not active right now/)).toBeNull()
  })

  it('shows the Store\'s reason when a company had its trial', async () => {
    getMe.mockResolvedValue({
      id: 1, email: 'ana@acme.test', name: 'Ana', needs_org_selection: false, tenant_id: 4,
      tenant_name: 'Acme', tenant_kind: 'customer', org_pending: true, tenant_status: 'pending',
      shared_access: { state: 'trial_refused', reason: 'Your company already had its trial.' },
    })
    renderPage()
    expect(await screen.findByRole('heading', { name: 'No new trial for Acme' })).toBeInTheDocument()
    expect(screen.getByTestId('trial-refused')).toHaveTextContent('Your company already had its trial.')
    expect(screen.getByText('This page updates after you buy managed hosting.')).toBeInTheDocument()
    // The same frame as the trial page the owner comes from.
    expect(screen.getByRole('link', { name: 'OpenLoc' })).toHaveAttribute('href', 'https://openloc.com')
    expect(await screen.findByTestId('hosting-region')).toHaveTextContent('Your data is stored in the EU data region.')
    expect(screen.getByText('ana@acme.test')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Sign out' })).toBeNull()
    expect(screen.queryByText(/under review/)).toBeNull()
  })
})
