import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest'
import { render, screen, cleanup, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { Connection } from '@/api'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }))
vi.mock('@/api', async () => {
  const actual = await vi.importActual<typeof import('@/api')>('@/api')
  return {
    ...actual, getMe: vi.fn(), getConnection: vi.fn(), listConnectors: vi.fn(), syncConnection: vi.fn(), startSignIn: vi.fn(),
    listConnectionRuns: vi.fn(), listConnectionItems: vi.fn(),
  }
})

import { getConnection, getMe, listConnectors, startSignIn, syncConnection, type Connector } from '@/api'
import ConnectionPage from './ConnectionPage'

const CONNECTION: Connection = {
  id: 7, ext_id: 'github', name: 'Docs site', has_token: true, key_last4: 'ab12', has_license_key: false, base_url: '',
  config: {}, template_id: 4, source_language: 'en', target_languages: ['de'], sync_interval_minutes: 60,
  next_sync_at: null, last_sync_at: null, last_error: '', auth_kind: 'key', sign_in_lost: false, available: true, created_at: '', updated_at: '',
}

function setup({ role = 'project_manager', connection = CONNECTION, connectors = [] }: { role?: string; connection?: Connection; connectors?: Connector[] } = {}) {
  vi.mocked(getMe).mockResolvedValue({ role } as Awaited<ReturnType<typeof getMe>>)
  vi.mocked(getConnection).mockResolvedValue(connection)
  vi.mocked(listConnectors).mockResolvedValue(connectors)
  vi.mocked(syncConnection).mockResolvedValue({ status: 'queued' })
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={['/integrations/connections/7']}>
        <Routes>
          <Route path="/integrations/connections/:connectionId" element={<ConnectionPage tab="settings" />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('ConnectionPage sync', () => {
  beforeEach(() => vi.clearAllMocks())
  afterEach(cleanup)

  it('Sync now syncs only what changed', async () => {
    setup()
    await userEvent.click(await screen.findByTestId('connection-sync'))
    await waitFor(() => expect(syncConnection).toHaveBeenCalledWith(7, { all: false }))
  })

  it('Sync all files again asks first, then syncs every file', async () => {
    setup()
    await userEvent.click(await screen.findByTestId('connection-sync-menu'))
    await userEvent.click(await screen.findByTestId('connection-sync-all'))
    expect(screen.getByText('Sync all files again?')).toBeInTheDocument()
    expect(syncConnection).not.toHaveBeenCalled()
    await userEvent.click(screen.getByTestId('connection-sync-all-confirm'))
    await waitFor(() => expect(syncConnection).toHaveBeenCalledWith(7, { all: true }))
  })

  it('Sync all files again does nothing when cancelled', async () => {
    setup()
    await userEvent.click(await screen.findByTestId('connection-sync-menu'))
    await userEvent.click(await screen.findByTestId('connection-sync-all'))
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(syncConnection).not.toHaveBeenCalled()
  })
})

describe('ConnectionPage with a lost sign-in', () => {
  afterEach(() => { cleanup(); vi.unstubAllGlobals() })

  it('lets an owner sign in again', async () => {
    const assign = vi.fn()
    vi.stubGlobal('location', { ...window.location, assign })
    setup({ role: 'owner', connection: { ...CONNECTION, auth_kind: 'sign_in', sign_in_lost: true, last_error: 'Sign in again.' }, connectors: [{
      id: 'github', name: 'GitHub', settings: [], config: [], allowed_hosts: [], capabilities: ['cms_connector'],
      sign_in: { logins: [{ label: 'Production', url: 'https://login.example.com' }], key_field: '' },
    } as unknown as Connector] })
    vi.mocked(startSignIn).mockResolvedValue({ url: 'https://login.example.com/authorize' })
    await userEvent.click(await screen.findByTestId('connection-sign-in-again'))
    expect(vi.mocked(startSignIn).mock.calls[0][0]).toEqual({ connection_id: 7 })
    await waitFor(() => expect(assign).toHaveBeenCalledWith('https://login.example.com/authorize'))
    expect(screen.queryByTestId('connection-last-error')).not.toBeInTheDocument()
  })
})
