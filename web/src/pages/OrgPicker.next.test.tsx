import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { Org } from '../api'

const org = (id: number, name: string): Org => ({
  tenant_id: id, tenant_name: name, tenant_slug: name.toLowerCase(), role: 'linguist', tenant_kind: 'customer',
  client_org_name: null, disabled_at: null, disabled_reason: null,
})

const state = { orgs: [] as Org[], needsOrg: true }
const selectOrg = vi.fn()

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api')
  return {
    ...actual,
    listOrgs: () => Promise.resolve(state.orgs),
    getMe: () => Promise.resolve({ id: 1, email: 'me@example.com', name: 'Me', needs_org_selection: state.needsOrg }),
    getAuthConfig: () => Promise.resolve({ google_enabled: false, microsoft_enabled: false, dev_login_enabled: false }),
    selectOrg: (id: number) => selectOrg(id),
  }
})

import OrgPicker from './OrgPicker'

const location = { href: '', origin: 'http://localhost', replace: vi.fn(), assign: vi.fn((to: string) => { location.href = to }) }

function renderAt(url: string) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[url]}><OrgPicker /></MemoryRouter>
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  location.href = ''
  location.replace.mockReset()
  selectOrg.mockReset().mockResolvedValue({})
  vi.stubGlobal('location', location)
})
afterEach(() => vi.unstubAllGlobals())

describe('OrgPicker with ?next=', () => {
  it('goes straight to next when an org is entered already', async () => {
    state.orgs = [org(1, 'Acme'), org(2, 'Other')]
    state.needsOrg = false
    renderAt('/select-org?next=%2Fprojects')
    await waitFor(() => expect(location.replace).toHaveBeenCalledWith('/projects'))
    expect(selectOrg).not.toHaveBeenCalled()
  })

  it('enters the only org and opens next', async () => {
    state.orgs = [org(1, 'Acme')]
    state.needsOrg = true
    renderAt('/select-org?next=%2Fprojects')
    await waitFor(() => expect(location.href).toBe('/projects'))
    expect(selectOrg).toHaveBeenCalledWith(1)
  })

  it('still asks which org when there are several', async () => {
    state.orgs = [org(1, 'Acme'), org(2, 'Other')]
    state.needsOrg = true
    renderAt('/select-org?next=%2Fprojects')
    expect(await screen.findByText('Other')).toBeInTheDocument()
    expect(selectOrg).not.toHaveBeenCalled()
    expect(location.replace).not.toHaveBeenCalled()
  })

  it('shows the picker to switch orgs when no page is named', async () => {
    state.orgs = [org(1, 'Acme'), org(2, 'Other')]
    state.needsOrg = false
    renderAt('/select-org')
    expect(await screen.findByText('Other')).toBeInTheDocument()
    expect(location.replace).not.toHaveBeenCalled()
  })

  it('does not enter a single org whose access is off', async () => {
    state.orgs = [{ ...org(1, 'Acme'), disabled_at: '2026-11-01T00:00:00Z', disabled_reason: 'inactive' }]
    state.needsOrg = true
    renderAt('/select-org?next=%2Fprojects')
    expect(await screen.findByText('Acme')).toBeInTheDocument()
    expect(selectOrg).not.toHaveBeenCalled()
    expect(location.href).toBe('')
  })

  it('shows the list when entering the only org fails', async () => {
    state.orgs = [org(1, 'Acme')]
    state.needsOrg = true
    selectOrg.mockRejectedValue(new Error('boom'))
    renderAt('/select-org?next=%2Fprojects')
    expect(await screen.findByText('Acme')).toBeInTheDocument()
    expect(selectOrg).toHaveBeenCalledTimes(1)
    expect(location.href).toBe('')
  })
})
