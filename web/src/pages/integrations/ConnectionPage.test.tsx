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
    ...actual, getMe: vi.fn(), getConnection: vi.fn(), listConnectors: vi.fn(), syncConnection: vi.fn(),
    listConnectionRuns: vi.fn(), listConnectionItems: vi.fn(),
  }
})

import { getConnection, getMe, listConnectors, syncConnection } from '@/api'
import ConnectionPage from './ConnectionPage'

const CONNECTION: Connection = {
  id: 7, ext_id: 'github', name: 'Docs site', has_token: true, key_last4: 'ab12', has_license_key: false, base_url: '',
  config: {}, template_id: 4, source_language: 'en', target_languages: ['de'], sync_interval_minutes: 60,
  next_sync_at: null, last_sync_at: null, last_error: '', available: true, created_at: '', updated_at: '',
}

function setup() {
  vi.mocked(getMe).mockResolvedValue({ role: 'project_manager' } as Awaited<ReturnType<typeof getMe>>)
  vi.mocked(getConnection).mockResolvedValue(CONNECTION)
  vi.mocked(listConnectors).mockResolvedValue([])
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
