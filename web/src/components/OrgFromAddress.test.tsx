import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Navigate, Route, Routes } from 'react-router-dom'
import type { Org, UserProfile } from '@/api'
import { Where } from '@/test/router'
import { OrgFromAddress } from './OrgFromAddress'

const api = vi.hoisted(() => ({ getMe: vi.fn(), listOrgs: vi.fn(), selectOrg: vi.fn() }))
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))

const org = (tenant_id: number, disabled_at: string | null = null): Org => ({
  tenant_id, tenant_name: `Org ${tenant_id}`, tenant_slug: `org-${tenant_id}`, role: 'owner', tenant_kind: 'customer',
  client_org_name: null, disabled_at, disabled_reason: null,
})
const ME: Partial<UserProfile> = { id: 1, tenant_id: 1, role: 'owner' }

const replace = vi.fn()
const realLocation = window.location

// The page the person's role in the current org may not open sends them
// away, as /org/people does for a linguist.
function renderAt(url: string, { pageRedirects = false } = {}) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[url]}>
    <OrgFromAddress>
      <Routes>
        <Route path="/org/people" element={pageRedirects ? <Navigate to="/" replace /> : <p data-testid="people-page" />} />
        <Route path="*" element={<p data-testid="other-page" />} />
      </Routes>
    </OrgFromAddress>
    <Where path />
  </MemoryRouter></QueryClientProvider>)
}

beforeEach(() => {
  Object.values(api).forEach(f => f.mockReset())
  api.getMe.mockResolvedValue(ME)
  api.listOrgs.mockResolvedValue([org(1), org(2), org(3, '2026-12-01T00:00:00Z')])
  api.selectOrg.mockResolvedValue({ token: 't' })
  replace.mockReset()
  Object.defineProperty(window, 'location', {
    configurable: true,
    value: { ...realLocation, href: 'http://localhost/org/people?status=requests&org=2', replace },
  })
})
afterEach(() => {
  Object.defineProperty(window, 'location', { configurable: true, value: realLocation })
})

describe('OrgFromAddress', () => {
  it('enters the org a link names and reloads the same page there', async () => {
    renderAt('/org/people?status=requests&org=2')
    await waitFor(() => expect(api.selectOrg).toHaveBeenCalledWith(2))
    await waitFor(() => expect(replace).toHaveBeenCalledWith('/org/people?status=requests'))
  })

  it("keeps the address until it has entered the org, when the current org's page would send the person away", async () => {
    api.getMe.mockResolvedValue({ ...ME, role: 'linguist' })
    renderAt('/org/people?status=requests&org=2', { pageRedirects: true })
    expect(screen.queryByTestId('other-page')).toBeNull()
    await waitFor(() => expect(replace).toHaveBeenCalledWith('/org/people?status=requests'))
    expect(screen.getByTestId('where')).toHaveTextContent('org=2')
  })

  it('drops the parameter and shows the page when it cannot read the orgs', async () => {
    api.listOrgs.mockRejectedValue(new Error('offline'))
    renderAt('/org/people?status=requests&org=2')
    expect(await screen.findByTestId('people-page')).toBeInTheDocument()
    expect(api.selectOrg).not.toHaveBeenCalled()
  })

  it('shows the page once the parameter is dropped', async () => {
    renderAt('/org/people?status=requests&org=1')
    expect(await screen.findByTestId('people-page')).toBeInTheDocument()
  })

  it('only drops the parameter when the person is in that org already', async () => {
    renderAt('/org/people?status=requests&org=1')
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent(/^\/org\/people\?status=requests$/))
    expect(api.selectOrg).not.toHaveBeenCalled()
  })

  it('ignores an org that is not theirs, or where their access is off', async () => {
    for (const id of [9, 3]) {
      renderAt(`/org/people?status=requests&org=${id}`)
    }
    await waitFor(() => expect(screen.getAllByTestId('where').map(w => w.textContent)).toEqual(['/org/people?status=requests', '/org/people?status=requests']))
    expect(api.selectOrg).not.toHaveBeenCalled()
  })

  it('does nothing on an address without the parameter', async () => {
    renderAt('/org/people')
    await Promise.resolve()
    expect(api.getMe).not.toHaveBeenCalled()
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/org\/people$/)
  })
})
