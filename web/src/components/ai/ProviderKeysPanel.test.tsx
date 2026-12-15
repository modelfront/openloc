import { describe, it, expect, vi, beforeEach } from 'vitest'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { toast } from 'sonner'
import type { AIConnection, AIKeyPurpose, AIProviderId, AIVendorStatus, AIVendorToken } from '../../api'
import { ApiError } from '../../api/request'
import { ProviderKeysPanel } from './ProviderKeysPanel'
import { queryKeys } from '../../lib/query-keys'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }))

const createVendorToken = vi.fn()
const updateVendorToken = vi.fn()
const createAIConnection = vi.fn()
const updateAIConnection = vi.fn()
const listKeylessEngines = vi.fn()
const attachKeyToEngines = vi.fn()
const listEnginesUsingKey = vi.fn()
vi.mock('../../api', async () => ({
  // No Store Terms to accept here (ConnectionKeys.test.tsx covers them).
  getStoreTermsStatus: vi.fn(), storeTermsPending: () => false,
  // The error toast checks what kind of error it got.
  ApiError: (await vi.importActual<typeof import('../../api/request')>('../../api/request')).ApiError,
  createVendorToken: (...a: unknown[]) => createVendorToken(...a),
  updateVendorToken: (...a: unknown[]) => updateVendorToken(...a),
  deleteVendorToken: vi.fn(),
  createAIConnection: (...a: unknown[]) => createAIConnection(...a),
  updateAIConnection: (...a: unknown[]) => updateAIConnection(...a),
  listKeylessEngines: (...a: unknown[]) => listKeylessEngines(...a),
  attachKeyToEngines: (...a: unknown[]) => attachKeyToEngines(...a),
  listEnginesUsingKey: (...a: unknown[]) => listEnginesUsingKey(...a),
  uploadExtension: vi.fn(),
}))

const key = (id: number, connection_id: number, purpose: AIKeyPurpose = 'engine', name = `key-${id}`): AIVendorToken =>
  ({ id, name, key_last4: 'a1b2', connection_id, purpose, has_license_key: false, created_at: '2026-01-01' })
const connection = (id: number, provider: string, base_url = ''): AIConnection =>
  ({ id, provider: provider as AIProviderId, name: provider, base_url, token_count: 1, created_at: '2026-01-01', deployments: [], models: [] })
const TOKEN_SETTING = { key: 'token', label: 'API token', secret: true }
// A built-in provider's manifest settings: a key and an endpoint.
const KEY_SETTINGS = [{ key: 'token', label: 'API key', secret: true }, { key: 'base_url', label: 'Endpoint' }]
const vendor = (provider: string, over: Partial<AIVendorStatus> = {}): AIVendorStatus =>
  ({ provider: provider as AIProviderId, display_name: provider, settings: KEY_SETTINGS, connected: false, tokens: [], connections: [], models: [], ...over })

const extensionVendor = (settings: object[], over: Partial<AIVendorStatus> = {}) => vendor('ext:mockqe', {
  display_name: 'Mock QE',
  extension: {
    id: 'mockqe', version: '1.0.0', capabilities: ['qe', 'ape'], tier: 'verified',
    settings: settings as NonNullable<AIVendorStatus['extension']>['settings'],
    allowed_hosts: ['api.example.com', '{settings.base_url}'],
  },
  settings: settings as AIVendorStatus['settings'],
  ...over,
})

function renderPanel({ provider = 'openai', purpose = 'engine', vendor: v = vendor(provider), canWrite = true }: {
  provider?: string; purpose?: AIKeyPurpose; vendor?: AIVendorStatus; canWrite?: boolean
} = {}) {
  const onEscape = vi.fn()
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <div onKeyDown={e => { if (e.key === 'Escape') onEscape() }}>
        <ProviderKeysPanel provider={provider as AIProviderId} purpose={purpose} vendor={v}
          installed={new Set()} canWrite={canWrite} />
      </div>
    </QueryClientProvider>,
  )
  return { onEscape, qc, user: userEvent.setup(), panel: screen.getByTestId('ai-connection-panel') }
}

async function openKeyForm(args: Parameters<typeof renderPanel>[0] = {}) {
  const r = renderPanel(args)
  await r.user.click(screen.getByTestId('ai-token-add'))
  return { ...r, form: await screen.findByTestId('ai-token-form') }
}

beforeEach(() => {
  vi.clearAllMocks()
  createVendorToken.mockResolvedValue(key(1, 7))
  updateVendorToken.mockResolvedValue(key(1, 7))
  createAIConnection.mockResolvedValue(connection(7, 'openai'))
  updateAIConnection.mockResolvedValue(connection(7, 'openai'))
  listKeylessEngines.mockResolvedValue([])
  attachKeyToEngines.mockResolvedValue({ attached: 1 })
  listEnginesUsingKey.mockResolvedValue([])
})

describe('ProviderKeysPanel endpoint', () => {
  it('offers the endpoint field on a catalogued provider, and only that field', () => {
    renderPanel({ vendor: vendor('openai', { connections: [connection(7, 'openai')] }) })
    const form = screen.getByTestId('ai-connection-form')
    expect(within(form).getAllByRole('textbox')).toHaveLength(1)
    expect(within(form).getByTestId('ai-connection-base-url')).toBeInTheDocument()
  })

  it('puts the endpoint after the keys, under its own heading', () => {
    const { panel } = renderPanel({ vendor: vendor('openai', { connections: [connection(7, 'openai')], tokens: [key(1, 7)] }) })
    const endpoint = within(panel).getByTestId('ai-connection-endpoint')
    expect(endpoint.firstElementChild).toHaveTextContent(/^Endpoint$/)
    expect(endpoint).toContainElement(screen.getByTestId('ai-connection-form'))
    const keys = within(panel).getByTestId('ai-tokens')
    expect(keys.compareDocumentPosition(endpoint) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(endpoint).not.toContainElement(keys)
    // A provider with a public default has nothing to save before its first key.
    expect(within(panel).getByTestId('ai-token-add')).not.toHaveAttribute('aria-disabled')
  })

  it('gives an extension without a base_url setting a keys-only panel, with its key label', async () => {
    const { user, panel } = renderPanel({
      provider: 'ext:mockqe',
      vendor: extensionVendor([TOKEN_SETTING], { tokens: [key(5, 9)], connections: [connection(9, 'ext:mockqe')] }),
    })
    expect(within(panel).queryByTestId('ai-connection-base-url')).not.toBeInTheDocument()
    expect(within(panel).queryByTestId('ai-connection-endpoint')).not.toBeInTheDocument()
    expect(within(panel).getByTestId('ai-token-row-5')).toBeInTheDocument()
    await user.click(within(panel).getByTestId('ai-token-add'))
    expect(within(await screen.findByTestId('ai-token-form')).getByText('API token')).toBeInTheDocument()
  })

  it('prefills an extension endpoint with its manifest default', () => {
    renderPanel({
      provider: 'ext:mockqe',
      vendor: extensionVendor([TOKEN_SETTING, { key: 'base_url', label: 'Endpoint', default: 'https://api.example.com' }]),
    })
    const form = screen.getByTestId('ai-connection-form')
    expect(within(form).getByText('Endpoint')).toBeInTheDocument()
    expect(within(form).getByTestId('ai-connection-base-url')).toHaveValue('https://api.example.com')
  })

  it('submits the endpoint on Enter', async () => {
    const { user } = renderPanel({ vendor: vendor('openai', { connections: [connection(7, 'openai')] }) })
    await user.click(screen.getByTestId('ai-connection-base-url'))
    await user.keyboard('https://gw.example.com{Enter}')
    await waitFor(() => expect(updateAIConnection).toHaveBeenCalled())
    expect(updateAIConnection.mock.calls[0]).toEqual(['openai', 7, { base_url: 'https://gw.example.com' }])
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Endpoint saved'))
  })

  // Update saves the endpoint and nothing else, and keeps the stored value
  // it was edited from.
  it('sends only the endpoint on Update, and keeps the panel open', async () => {
    const azure = 'https://acme.openai.azure.com/openai'
    const { user } = renderPanel({ vendor: vendor('openai', { connections: [connection(7, 'openai', azure)] }) })
    const field = screen.getByTestId('ai-connection-base-url')
    expect(field).toHaveValue(azure)
    await user.type(field, '/v1')
    await user.click(screen.getByRole('button', { name: 'Update' }))
    await waitFor(() => expect(updateAIConnection).toHaveBeenCalled())
    expect(updateAIConnection.mock.calls[0][2]).toEqual({ base_url: `${azure}/v1` })
    expect(createAIConnection).not.toHaveBeenCalled()
    expect(screen.getByTestId('ai-connection-panel')).toBeInTheDocument()
  })

  // The chat's model list comes from the same endpoint, so it reloads too.
  it('reloads the chat model list after the endpoint is saved', async () => {
    const { user, qc } = renderPanel({ vendor: vendor('openai', { connections: [connection(7, 'openai')] }) })
    qc.setQueryData(queryKeys.chat.models, [])
    await user.type(screen.getByTestId('ai-connection-base-url'), 'https://gw.example.com')
    await user.click(screen.getByRole('button', { name: 'Update' }))
    await waitFor(() => expect(updateAIConnection).toHaveBeenCalled())
    await vi.waitFor(() => expect(qc.getQueryState(queryKeys.chat.models)?.isInvalidated).toBe(true))
  })

  it('creates the connection against the panel provider when the endpoint is saved first', async () => {
    const { user } = renderPanel({ provider: 'claude', vendor: vendor('claude') })
    await user.type(screen.getByTestId('ai-connection-base-url'), 'https://gw.example.com/')
    await user.click(screen.getByRole('button', { name: 'Update' }))
    await waitFor(() => expect(createAIConnection).toHaveBeenCalled())
    expect(createAIConnection.mock.calls[0]).toEqual(['claude', { base_url: 'https://gw.example.com/' }])
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Endpoint saved'))
  })

  it('says the save failed when the endpoint is refused', async () => {
    updateAIConnection.mockRejectedValue(new Error('boom'))
    const { user } = renderPanel({ vendor: vendor('openai', { connections: [connection(7, 'openai')] }) })
    await user.type(screen.getByTestId('ai-connection-base-url'), 'https://gw.example.com')
    await user.click(screen.getByRole('button', { name: 'Update' }))
    await waitFor(() => expect(toast.error).toHaveBeenCalled())
    expect(vi.mocked(toast.error).mock.calls[0][0]).toMatch(/^Save failed/)
    expect(toast.success).not.toHaveBeenCalled()
  })

  // The panel has nothing to close: Escape goes on to the page.
  it('leaves Escape alone', async () => {
    const { user, onEscape } = renderPanel({ vendor: vendor('openai', { connections: [connection(7, 'openai')] }) })
    screen.getByTestId('ai-connection-base-url').focus()
    await user.keyboard('{Escape}')
    expect(onEscape).toHaveBeenCalledTimes(1)
    expect(screen.getByTestId('ai-connection-panel')).toBeInTheDocument()
  })
})

describe('ProviderKeysPanel keys', () => {
  // The provider has two endpoints and keys of both purposes: each block lists
  // only its own connection's keys, and only the panel's purpose.
  it('lists each connection its own keys, of the panel purpose only', () => {
    const v = vendor('azure', {
      connections: [connection(10, 'azure', 'https://eu.example.com'), connection(20, 'azure', 'https://us.example.com')],
      tokens: [key(1, 10, 'engine', 'eu-engine'), key(2, 10, 'assistant', 'eu-chat'), key(3, 20, 'engine', 'us-engine')],
    })
    renderPanel({ provider: 'azure', purpose: 'engine', vendor: v })
    const blocks = screen.getAllByTestId('ai-tokens')
    expect(blocks).toHaveLength(2)
    expect(within(blocks[0]).getByTestId('ai-token-row-1')).toHaveTextContent('eu-engine')
    expect(within(blocks[0]).queryByTestId('ai-token-row-3')).not.toBeInTheDocument()
    expect(within(blocks[1]).getByTestId('ai-token-row-3')).toHaveTextContent('us-engine')
    expect(screen.queryByTestId('ai-token-row-2')).not.toBeInTheDocument()
  })

  it('lists only assistant keys in an assistant panel', () => {
    renderPanel({
      provider: 'claude', purpose: 'assistant',
      vendor: vendor('claude', { connections: [connection(8, 'claude')], tokens: [key(1, 8, 'engine'), key(2, 8, 'assistant')] }),
    })
    expect(screen.getByTestId('ai-token-row-2')).toBeInTheDocument()
    expect(screen.queryByTestId('ai-token-row-1')).not.toBeInTheDocument()
  })

  it('shows the keys list and Add key for a provider with no connection', () => {
    const { panel } = renderPanel({ provider: 'claude', vendor: vendor('claude') })
    expect(within(panel).getByText('No API keys yet.')).toBeInTheDocument()
    expect(within(panel).getByTestId('ai-token-add')).not.toHaveAttribute('aria-disabled')
  })

  // The connection is plumbing: the first key creates it, and a second key on
  // the same panel reuses it before the provider list catches up.
  it('creates the connection implicitly with the first key, and reuses it for the second', async () => {
    createAIConnection.mockResolvedValue(connection(42, 'claude'))
    const { user, form } = await openKeyForm({ provider: 'claude', vendor: vendor('claude') })
    await user.type(within(form).getByPlaceholderText('sk-…'), 'sk-secret')
    await user.click(within(form).getByRole('button', { name: 'Add' }))

    await waitFor(() => expect(createVendorToken).toHaveBeenCalled())
    expect(createAIConnection).toHaveBeenCalledWith('claude', {})
    expect(createVendorToken.mock.calls[0][0]).toBe('claude')
    expect(createVendorToken.mock.calls[0][1]).toMatchObject({ api_key: 'sk-secret', connection_id: 42 })

    await user.click(await screen.findByTestId('ai-token-add'))
    const again = await screen.findByTestId('ai-token-form')
    await user.type(within(again).getByPlaceholderText('sk-…'), 'sk-second')
    await user.click(within(again).getByRole('button', { name: 'Add' }))
    await waitFor(() => expect(createVendorToken).toHaveBeenCalledTimes(2))
    expect(createAIConnection).toHaveBeenCalledTimes(1)
    expect(createVendorToken.mock.calls[1][1]).toMatchObject({ connection_id: 42 })
  })

  it('attaches a new key to the panel connection without asking which', async () => {
    const { user, form } = await openKeyForm({ provider: 'claude', vendor: vendor('claude', { connections: [connection(8, 'claude')] }) })
    expect(within(form).getAllByRole('textbox')).toHaveLength(1)
    await user.type(within(form).getByPlaceholderText('sk-…'), 'sk-secret')
    await user.click(within(form).getByRole('button', { name: 'Add' }))
    await waitFor(() => expect(createVendorToken).toHaveBeenCalled())
    expect(createAIConnection).not.toHaveBeenCalled()
    expect(createVendorToken.mock.calls[0][1]).toMatchObject({ connection_id: 8 })
  })

  it.each<AIKeyPurpose>(['engine', 'assistant'])('creates a key in a %s panel with that purpose', async purpose => {
    const { user, form } = await openKeyForm({ provider: 'claude', purpose, vendor: vendor('claude', { connections: [connection(8, 'claude')] }) })
    await user.type(within(form).getByPlaceholderText('sk-…'), 'sk-secret')
    await user.click(within(form).getByRole('button', { name: 'Add' }))
    await waitFor(() => expect(createVendorToken).toHaveBeenCalled())
    expect(createVendorToken.mock.calls[0][1]).toMatchObject({ purpose })
  })

  it('adds an extension key against its ext: provider', async () => {
    createAIConnection.mockResolvedValue(connection(9, 'ext:mockqe'))
    const { user, form } = await openKeyForm({ provider: 'ext:mockqe', vendor: extensionVendor([TOKEN_SETTING]) })
    await user.type(within(form).getByTestId('ai-token-api-key'), 'secret-key')
    await user.click(within(form).getByRole('button', { name: 'Add' }))
    await waitFor(() => expect(createVendorToken).toHaveBeenCalled())
    expect(createAIConnection.mock.calls[0][0]).toBe('ext:mockqe')
    expect(createVendorToken.mock.calls[0][0]).toBe('ext:mockqe')
    expect(createVendorToken.mock.calls[0][1]).toMatchObject({ api_key: 'secret-key', connection_id: 9 })
  })

  it('shows the stored key hint when editing a key', async () => {
    const { user } = renderPanel({ vendor: vendor('openai', { connections: [connection(7, 'openai')], tokens: [key(1, 7, 'engine', 'prod')] }) })
    await user.click(screen.getByText('prod'))
    expect(within(await screen.findByTestId('ai-token-form')).getByPlaceholderText(/a1b2$/)).toBeInTheDocument()
  })

  // Managers see the keys, never a control that changes them.
  it('is read-only without write access', () => {
    const { panel } = renderPanel({
      canWrite: false,
      vendor: vendor('openai', { connections: [connection(7, 'openai')], tokens: [key(1, 7, 'engine', 'prod')] }),
    })
    expect(within(panel).getByTestId('ai-token-row-1')).toHaveTextContent('prod')
    expect(within(panel).queryByTestId('ai-connection-form')).not.toBeInTheDocument()
    expect(within(panel).queryByTestId('ai-connection-endpoint')).not.toBeInTheDocument()
    expect(within(panel).queryByTestId('ai-token-add')).not.toBeInTheDocument()
    expect(within(panel).queryByRole('button', { name: 'Remove' })).not.toBeInTheDocument()
  })
})

// A refused key is the form's problem: the error goes under the field the
// server named, the form stays open, and no toast repeats it.
describe('ProviderKeysPanel key form errors', () => {
  const apiError = (status: number, message: string, field?: string) =>
    new ApiError(status, message, { error: { code: 'x', message, ...(field ? { field } : {}) } })
  const fieldOf = (form: HTMLElement, label: RegExp) => within(form).getByText(label, { selector: 'label' }).parentElement

  async function submitKey(name?: string) {
    const r = await openKeyForm({ vendor: vendor('openai') })
    if (name) await r.user.type(within(r.form).getByPlaceholderText('Default'), name)
    await r.user.type(within(r.form).getByPlaceholderText('sk-…'), 'sk-bad')
    await r.user.click(within(r.form).getByRole('button', { name: 'Add' }))
    return r
  }

  it('shows a rejected key under the API key field', async () => {
    const msg = 'OpenAI rejected this API key. Check that you copied the whole key.'
    createVendorToken.mockRejectedValue(apiError(400, msg, 'api_key'))
    const { form } = await submitKey()
    const err = await within(form).findByText(msg)
    expect(fieldOf(form, /^API key/)).toContainElement(err)
    expect(screen.getByTestId('ai-token-form')).toBeInTheDocument()
    expect(toast.error).not.toHaveBeenCalled()
  })

  it('shows a taken name under the Name field', async () => {
    const msg = 'A key named "Default" already exists for OpenAI. Choose another name.'
    createVendorToken.mockRejectedValue(apiError(409, msg, 'name'))
    const { form } = await submitKey('Default')
    const err = await within(form).findByText(msg)
    expect(fieldOf(form, /^Name/)).toContainElement(err)
    expect(fieldOf(form, /^API key/)).not.toContainElement(err)
    expect(toast.error).not.toHaveBeenCalled()
  })

  it('shows an error with no field above the buttons', async () => {
    createVendorToken.mockRejectedValue(apiError(500, 'failed to create token'))
    const { form } = await submitKey()
    expect(await within(form).findByRole('alert')).toHaveTextContent('failed to create token')
    expect(toast.error).not.toHaveBeenCalled()
  })

  it('drops the old error when the form opens again', async () => {
    const msg = 'OpenAI rejected this API key. Check that you copied the whole key.'
    createVendorToken.mockRejectedValue(apiError(400, msg, 'api_key'))
    const { user, form } = await submitKey()
    await within(form).findByText(msg)
    await user.click(within(form).getByRole('button', { name: 'Cancel' }))
    await user.click(await screen.findByTestId('ai-token-add'))
    expect(within(await screen.findByTestId('ai-token-form')).queryByText(msg)).not.toBeInTheDocument()
  })

  it('shows an edit error under its field', async () => {
    const msg = 'A key named "staging" already exists for OpenAI. Choose another name.'
    updateVendorToken.mockRejectedValue(apiError(409, msg, 'name'))
    const { user } = renderPanel({ vendor: vendor('openai', { connections: [connection(7, 'openai')], tokens: [key(1, 7, 'engine', 'prod')] }) })
    await user.click(screen.getByTestId('ai-token-row-1'))
    const form = await screen.findByTestId('ai-token-form')
    await user.clear(within(form).getByPlaceholderText('Default'))
    await user.type(within(form).getByPlaceholderText('Default'), 'staging')
    await user.click(within(form).getByRole('button', { name: 'Update' }))
    expect(fieldOf(form, /^Name/)).toContainElement(await within(form).findByText(msg))
    expect(toast.error).not.toHaveBeenCalled()
  })
})

// A new engine key is offered to the provider's engines that have none; an
// assistant key runs no engine, so it is offered nothing.
describe('ProviderKeysPanel engines without a key', () => {
  async function addKey(purpose: AIKeyPurpose) {
    const { user, form } = await openKeyForm({ purpose, vendor: vendor('openai') })
    await user.type(within(form).getByPlaceholderText('sk-…'), 'sk-new')
    await user.click(within(form).getByRole('button', { name: 'Add' }))
    return user
  }

  it('offers an engine key to keyless engines and sends only the ticked ones', async () => {
    listKeylessEngines.mockResolvedValue([
      { kind: 'ai', id: 5, name: 'Reviewer', fits: true },
      { kind: 'mt', id: 9, name: 'GPT translation', fits: true },
      { kind: 'ai', id: 6, name: 'Old reviewer', fits: false, reason: 'This key cannot use gpt-3.' },
    ])
    const user = await addKey('engine')
    const dialog = await screen.findByTestId('attach-key-dialog')
    expect(within(dialog).getByText('3 engines have no API key')).toBeInTheDocument()
    expect(listKeylessEngines).toHaveBeenCalledWith('openai', 1)
    const stale = within(dialog).getByTestId('attach-key-engine-ai:6')
    expect(stale).toBeDisabled()
    expect(stale).not.toBeChecked()
    expect(stale.closest('label')).toHaveTextContent('This key cannot use gpt-3.')
    expect(within(dialog).getByTestId('attach-key-engine-ai:5')).toBeChecked()

    await user.click(within(dialog).getByTestId('attach-key-engine-mt:9'))
    await user.click(within(dialog).getByRole('button', { name: 'Use this key' }))
    await waitFor(() => expect(attachKeyToEngines).toHaveBeenCalledWith('openai', 1, { mt_engine_ids: [], ai_engine_ids: [5] }))
    await waitFor(() => expect(screen.queryByTestId('attach-key-dialog')).not.toBeInTheDocument())
  })

  it('stays closed when every engine has a key', async () => {
    await addKey('engine')
    await waitFor(() => expect(listKeylessEngines).toHaveBeenCalled())
    await act(async () => { await listKeylessEngines.mock.results[0].value })
    expect(screen.queryByTestId('attach-key-dialog')).not.toBeInTheDocument()
    expect(attachKeyToEngines).not.toHaveBeenCalled()
  })

  it('offers nothing after an assistant key', async () => {
    listKeylessEngines.mockResolvedValue([{ kind: 'ai', id: 5, name: 'Reviewer', fits: true }])
    await addKey('assistant')
    await waitFor(() => expect(createVendorToken).toHaveBeenCalled())
    // The key form closes once the key is saved; by then the offer would be open.
    await waitFor(() => expect(screen.queryByTestId('ai-token-form')).not.toBeInTheDocument())
    expect(screen.queryByTestId('attach-key-dialog')).not.toBeInTheDocument()
    expect(listKeylessEngines).not.toHaveBeenCalled()
  })
})

describe('ProviderKeysPanel key removal', () => {
  const withKey = (purpose: AIKeyPurpose) => ({
    purpose, vendor: vendor('openai', { connections: [connection(7, 'openai')], tokens: [key(1, 7, purpose, 'prod')] }),
  })

  it('names the engines an engine key serves before it is removed', async () => {
    listEnginesUsingKey.mockResolvedValue([
      { kind: 'ai', id: 5, name: 'Reviewer', fits: true },
      { kind: 'mt', id: 9, name: 'GPT translation', fits: true },
    ])
    const { user } = renderPanel(withKey('engine'))
    await user.click(within(screen.getByTestId('ai-token-row-1')).getByRole('button', { name: 'Remove' }))
    expect(await screen.findByText('2 engines use this key and will stop working until they get another one:')).toBeInTheDocument()
    const list = screen.getByTestId('delete-key-engines')
    expect(within(list).getAllByRole('listitem').map(li => li.textContent)).toEqual(['Reviewer', 'GPT translation'])
    expect(listEnginesUsingKey).toHaveBeenCalledWith('openai', 1)
  })

  it('names at most three engines and counts the rest', async () => {
    listEnginesUsingKey.mockResolvedValue(['A', 'B', 'C', 'D', 'E'].map((name, i) => ({ kind: 'ai', id: i + 1, name, fits: true })))
    const { user } = renderPanel(withKey('engine'))
    await user.click(within(screen.getByTestId('ai-token-row-1')).getByRole('button', { name: 'Remove' }))
    expect(await screen.findByText('5 engines use this key and will stop working until they get another one:')).toBeInTheDocument()
    expect(within(screen.getByTestId('delete-key-engines')).getAllByRole('listitem').map(li => li.textContent))
      .toEqual(['A', 'B', 'C', 'and 2 more'])
    expect(screen.getByText('Their settings and routes are kept.')).toBeInTheDocument()
  })

  it('does not look up engines for an assistant key', async () => {
    const { user } = renderPanel(withKey('assistant'))
    await user.click(within(screen.getByTestId('ai-token-row-1')).getByRole('button', { name: 'Remove' }))
    expect(await screen.findByText('Remove key "prod"?')).toBeInTheDocument()
    expect(listEnginesUsingKey).not.toHaveBeenCalled()
    expect(screen.queryByTestId('delete-key-engines')).not.toBeInTheDocument()
  })
})
