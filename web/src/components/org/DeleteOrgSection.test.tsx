import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, cleanup, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { UserProfile } from '../../api'
import { queryKeys } from '@/lib/query-keys'
import { DeleteOrgSection } from './DeleteOrgSection'

const api = vi.hoisted(() => ({ getMe: vi.fn(), deleteCurrentOrg: vi.fn() }))
vi.mock('../../api', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))

const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }))
vi.mock('sonner', () => ({ toast }))

const assign = vi.fn()
const owner: UserProfile = {
  id: 1, email: 'test@test.com', name: 'Owner', needs_org_selection: false,
  tenant_id: 7, tenant_name: 'Acme', tenant_kind: 'customer', role: 'owner',
}

function renderSection(me: UserProfile) {
  api.getMe.mockResolvedValue(me)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <DeleteOrgSection />
    </QueryClientProvider>,
  )
  return client
}

beforeEach(() => {
  api.getMe.mockReset()
  api.deleteCurrentOrg.mockReset().mockResolvedValue(undefined)
  toast.error.mockReset()
  assign.mockReset()
  vi.stubGlobal('location', { ...window.location, assign })
})
afterEach(() => { cleanup(); vi.unstubAllGlobals() })

describe('DeleteOrgSection', () => {
  it('asks the owner first, then deletes the org and goes to the org picker', async () => {
    renderSection(owner)
    await userEvent.click(await screen.findByRole('button', { name: 'Delete organization' }))

    const dialog = await screen.findByRole('alertdialog')
    expect(dialog).toHaveTextContent('Acme and everything in it is deleted')
    expect(dialog).toHaveTextContent('Its test organization and its vendor organizations are deleted with it. ' +
      'People who belong to no other organization lose their accounts too. You cannot undo this.')
    expect(api.deleteCurrentOrg).not.toHaveBeenCalled()

    await userEvent.click(screen.getByRole('button', { name: 'Delete organization' }))
    await waitFor(() => expect(assign).toHaveBeenCalledWith('/select-org'))
    expect(api.deleteCurrentOrg).toHaveBeenCalledTimes(1)
  })

  it('deletes nothing when the owner cancels', async () => {
    renderSection(owner)
    await userEvent.click(await screen.findByRole('button', { name: 'Delete organization' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
    expect(api.deleteCurrentOrg).not.toHaveBeenCalled()
  })

  it('stays on the page and shows the server’s refusal', async () => {
    api.deleteCurrentOrg.mockRejectedValue(new Error('forbidden'))
    renderSection(owner)
    await userEvent.click(await screen.findByRole('button', { name: 'Delete organization' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Delete organization' }))
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith(expect.stringContaining('Could not delete the organization')))
    expect(assign).not.toHaveBeenCalled()
  })

  it('shows even when the org is read-only', async () => {
    renderSection({ ...owner, shared_access: { state: 'expired' } })
    expect(await screen.findByRole('button', { name: 'Delete organization' })).toBeEnabled()
  })

  it.each<[string, Partial<UserProfile>]>([
    ['an admin', { role: 'admin' }],
    ['a project manager', { role: 'project_manager' }],
    ['the Playground', { demo: true }],
    ['a test organization', { test_of: 3 }],
    ['a vendor organization', { tenant_kind: 'vendor' }],
    ['an operator viewing the org', { impersonating: true }],
  ])('is hidden for %s', async (_, change) => {
    const client = renderSection({ ...owner, ...change })
    // The profile is in, so "not shown" is not just "not loaded yet".
    await waitFor(() => expect(client.getQueryData(queryKeys.auth.me)).toBeDefined())
    expect(screen.queryByRole('heading', { name: 'Delete organization' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Delete organization' })).not.toBeInTheDocument()
  })
})
