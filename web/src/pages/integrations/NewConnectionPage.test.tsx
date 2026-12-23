import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { TooltipProvider } from '@/components/ui/tooltip'
import type { Connection, Connector } from '@/api'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }))
vi.mock('@/api', async () => ({
  ...await vi.importActual<typeof import('@/api')>('@/api'),
  listLanguages: vi.fn(async () => [{ code: 'en', name: 'English' }, { code: 'de', name: 'German' }]),
  listTemplates: vi.fn(async () => [{ id: 4, name: 'Docs template' }]),
  createConnection: vi.fn(),
}))
vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)
vi.mock('./useIntegrations', () => ({
  useCanWriteIntegrations: () => true,
  useConnectors: () => ({ data: [CONNECTOR], isLoading: false, error: null }),
}))

import { createConnection } from '@/api'
import NewConnectionPage from './NewConnectionPage'
import { readSignInDraft, RESUME_SIGN_IN, saveSignInDraft } from './sign-in-draft'

const LOGIN = 'https://login.example.com'
const CONNECTOR = {
  id: 'acme', name: 'Acme', capabilities: ['cms_connector'], config: [], allowed_hosts: [], needs_base_url: false,
  settings: [{ key: 'token', label: 'Access token', secret: true }],
  sign_in: { logins: [{ label: 'Production', url: LOGIN }], key_field: '' },
} as unknown as Connector

const VALUES = {
  name: 'Kept', token: '', license_key: '', base_url: '', config: {}, template_id: '4',
  source_language: 'en', target_languages: ['de'], sync_interval_minutes: '60',
}

function setup(state?: unknown) {
  saveSignInDraft({ from: '/integrations/connections/new?ext=acme', extId: 'acme', form: { login: LOGIN, values: VALUES } })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter initialEntries={[{ pathname: '/integrations/connections/new', search: '?ext=acme', state }]}>
        <TooltipProvider>
          <Routes>
            <Route path="/integrations/connections/new" element={<NewConnectionPage />} />
            <Route path="/integrations/connections/7" element={<p>the connection</p>} />
          </Routes>
        </TooltipProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('NewConnectionPage', () => {
  beforeEach(() => vi.clearAllMocks())
  afterEach(cleanup)

  it('is filled in again only when it is opened from Try again', () => {
    setup()
    expect(screen.getByTestId('connection-name')).toHaveValue('')
    cleanup()
    setup(RESUME_SIGN_IN)
    expect(screen.getByTestId('connection-name')).toHaveValue('Kept')
  })

  it('forgets the unfinished sign-in once a key connection is made', async () => {
    vi.mocked(createConnection).mockResolvedValue({ id: 7, name: 'Kept' } as Connection)
    setup(RESUME_SIGN_IN)
    await screen.findByRole('option', { name: 'Docs template' })
    fireEvent.click(screen.getByRole('radio', { name: 'Access token' }))
    fireEvent.change(screen.getByTestId('connection-token'), { target: { value: 'k' } })
    fireEvent.click(screen.getByTestId('connection-submit'))
    expect(await screen.findByText('the connection')).toBeInTheDocument()
    await waitFor(() => expect(readSignInDraft()).toBeNull())
  })
})
