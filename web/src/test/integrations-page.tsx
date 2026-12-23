// The Integrations page under test: its fixtures, and a render over mocked
// API calls. A test file using it mocks `@/api` itself, with `getMe`,
// `listConnectors`, `listConnections`, `listAIVendors`, `listMTEngineCatalog`
// and `getAppStoreCatalog` as `vi.fn()`.
import { expect, vi } from 'vitest'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  getAppStoreCatalog, getMe, listAIVendors, listConnections, listConnectors, listMTEngineCatalog,
  type AIVendorStatus, type AppStoreCatalog, type Connection, type Extension, type StoreApp,
} from '@/api'
import { IntegrationsPage } from '@/pages/IntegrationsPage'

export const BUILT_IN_IDS = ['openai', 'openai-assistant', 'claude', 'claude-assistant', 'azure', 'azure-assistant', 'gemini', 'gemini-assistant', 'langdock', 'langdock-assistant', 'deepl', 'google']

export const GITHUB: Extension = {
  id: 'github', name: 'GitHub', version: '1.0.0', provider: 'ext:github', capabilities: ['cms_connector'],
  settings: [{ key: 'token', label: 'Access token', secret: true }], allowed_hosts: ['api.github.com'],
  config: [], tier: 'verified', created_at: '', updated_at: '',
}
export const GITEA: Extension = { ...GITHUB, id: 'gitea', name: 'Gitea', provider: 'ext:gitea', tier: 'sideloaded' }
export const CONNECTION: Connection = {
  id: 7, ext_id: 'github', name: 'Docs site', has_token: true, key_last4: 'ab12', has_license_key: false, base_url: '',
  config: {}, template_id: 4, source_language: 'en', target_languages: ['de'], sync_interval_minutes: 60,
  next_sync_at: null, last_sync_at: null, last_error: '', auth_kind: 'key', sign_in_lost: false, available: true, created_at: '', updated_at: '',
}
export const ACME: AIVendorStatus = {
  provider: 'ext:acme', display_name: 'Acme QE', settings: [], connected: false, tokens: [], connections: [], models: [],
  extension: { id: 'acme', version: '1.0.0', capabilities: ['qe', 'ape'], settings: [], allowed_hosts: [], tier: 'verified' },
}
export const DEEPL: AIVendorStatus = {
  provider: 'deepl', display_name: 'DeepL', settings: [], connected: true, connections: [], models: [],
  tokens: [{ id: 1, name: 'k', key_last4: 'a1b2', connection_id: 8, purpose: 'engine', has_license_key: false, created_at: '' }],
}
export const FRESH: StoreApp = {
  id: 'fresh', name: 'Fresh QE', summary: 'Scores translations.', description: '', developer: 'Example Ltd', tier: 'verified',
  capabilities: ['qe'], version: '1.0.0', updated_at: '', update_available: false, needs_newer_openloc: false,
}
export const NOT_CONNECTED: AppStoreCatalog = { state: 'not_connected', message: 'Ask your platform admin to connect the Store.', sdk_level: 1, apps: [] }
export const connected = (...apps: StoreApp[]): AppStoreCatalog => ({ state: 'connected', sdk_level: 1, apps })

/** A content connector in the Store that the organization has not added. */
export const ZENDESK: StoreApp = { ...FRESH, id: 'zendesk', name: 'Zendesk', summary: 'Syncs help center articles.', capabilities: ['cms_connector'] }

/** One of each kind: built-in with and without a key, extensions of every trust level, store integrations. */
export const EVERYTHING = { connectors: [GITHUB, GITEA], vendors: [ACME, DEEPL], catalog: connected(FRESH, ZENDESK) }
/** How many rows EVERYTHING lists. */
export const EVERYTHING_COUNT = BUILT_IN_IDS.length + 5

function Where() {
  const { pathname, search } = useLocation()
  return <output data-testid="location">{pathname}{search}</output>
}

export function setupIntegrationsPage({ at = '/integrations', role = 'owner', instanceAdmin = false,
  connectors = [] as Extension[], connections = [] as Connection[], vendors = [] as AIVendorStatus[],
  catalog = NOT_CONNECTED, catalogError = undefined as Error | undefined } = {}) {
  vi.mocked(getMe).mockResolvedValue({ role, is_instance_admin: instanceAdmin } as Awaited<ReturnType<typeof getMe>>)
  vi.mocked(listConnectors).mockResolvedValue(connectors)
  vi.mocked(listConnections).mockResolvedValue(connections)
  vi.mocked(listAIVendors).mockResolvedValue(vendors)
  vi.mocked(listMTEngineCatalog).mockResolvedValue([])
  if (catalogError) vi.mocked(getAppStoreCatalog).mockRejectedValue(catalogError)
  else vi.mocked(getAppStoreCatalog).mockResolvedValue(catalog)
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[at]}>
        <Where />
        <Routes>
          <Route path="/integrations" element={<IntegrationsPage />} />
          <Route path="/integrations/:integrationId" element={<p>Integration page</p>} />
          <Route path="/integrations-store" element={<p>OpenLoc Integration Store settings</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return userEvent.setup()
}

/** The path and query the page is at. */
export const location = () => screen.getByTestId('location').textContent

export const rowIds = async () => (await screen.findAllByTestId('integration-row')).map(r => r.dataset.integration)
/** A row by its stable id: names also appear in chips. */
export const row = async (id: string) =>
  (await screen.findAllByTestId('integration-row')).find(r => r.dataset.integration === id)!

/**
 * Resolves once the page knows who the user is. Owner/admin controls are
 * hidden or disabled until then, so a test of what a project manager does not
 * get waits for this first.
 */
export async function userKnown() {
  await waitFor(() => expect(vi.mocked(getMe).mock.results.length).toBeGreaterThan(0))
  await vi.mocked(getMe).mock.results[0].value
  await act(async () => { await Promise.resolve() })
}

/**
 * The New integration button, once the user is known to be an owner or
 * admin. Until then it is disabled with a reason, through `aria-disabled`.
 */
export async function newIntegrationButton() {
  await waitFor(() => expect(screen.getByTestId('integration-new')).not.toHaveAttribute('aria-disabled'))
  return screen.getByTestId('integration-new')
}
