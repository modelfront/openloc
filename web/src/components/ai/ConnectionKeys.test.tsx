import { describe, it, expect, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { ConnectionKeys } from './ConnectionKeys'
import { queryKeys } from '../../lib/query-keys'
import type { AIVendorToken, StoreTermsStatus } from '../../api'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

const createVendorToken = vi.fn()
const updateVendorToken = vi.fn()
const deleteVendorToken = vi.fn()
const getStoreTermsStatus = vi.fn()
vi.mock('../../api', async () => ({
  storeTermsPending: (await vi.importActual<typeof import('../../api/storeTerms')>('../../api/storeTerms')).storeTermsPending,
  getStoreTermsStatus: () => getStoreTermsStatus(),
  createVendorToken: (...args: unknown[]) => createVendorToken(...args),
  updateVendorToken: (...args: unknown[]) => updateVendorToken(...args),
  deleteVendorToken: (...args: unknown[]) => deleteVendorToken(...args),
  listEnginesUsingKey: () => Promise.resolve([]),
  listKeylessEngines: () => Promise.resolve([]),
  attachKeyToEngines: vi.fn(),
}))

const token: AIVendorToken = {
  id: 7, name: 'Prod', key_last4: 'abcd', connection_id: 1, purpose: 'engine', has_license_key: false,
  created_at: '2026-08-01T00:00:00Z',
}

function renderKeys(qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })) {
  return render(
    <QueryClientProvider client={qc}>
      <ConnectionKeys provider="openai" entries={[{ provider: 'openai', token }]} ensureConnectionId={() => Promise.resolve(1)} />
    </QueryClientProvider>,
  )
}

// Re-query each time: the button is remounted when its disabled reason comes or goes.
const update = () => screen.getByRole('button', { name: 'Update' })

describe('ConnectionKeys key editor', () => {
  it('Update is disabled until a field changes', async () => {
    updateVendorToken.mockResolvedValue(token)
    const user = userEvent.setup()
    renderKeys()
    await user.click(screen.getByTestId('ai-token-row-7'))

    expect(update()).toHaveAttribute('aria-disabled', 'true')
    await user.click(update())
    expect(updateVendorToken).not.toHaveBeenCalled()

    await user.type(screen.getByTestId('ai-token-api-key'), 'sk-new')
    expect(update()).not.toHaveAttribute('aria-disabled')
    await user.click(update())
    expect(updateVendorToken).toHaveBeenCalledWith('openai', 7, { name: 'Prod', api_key: 'sk-new' })
  })

  it.each<[string, (user: ReturnType<typeof userEvent.setup>) => Promise<void>]>([
    ['adding', async user => {
      await user.click(screen.getByTestId('ai-token-add'))
      await user.type(screen.getAllByTestId('ai-token-api-key')[0], 'sk-new')
      await user.click(screen.getByRole('button', { name: 'Add' }))
    }],
    ['updating', async user => {
      await user.click(screen.getByTestId('ai-token-row-7'))
      await user.type(screen.getByTestId('ai-token-api-key'), 'sk-new')
      await user.click(update())
    }],
    ['removing', async user => {
      await user.click(screen.getByRole('button', { name: 'Remove' }))
      await user.click(await screen.findByRole('button', { name: 'Delete' }))
    }],
  ])('%s a key reloads the chat model list', async (_what, act) => {
    createVendorToken.mockResolvedValue({ ...token, id: 8 })
    updateVendorToken.mockResolvedValue(token)
    deleteVendorToken.mockResolvedValue(undefined)
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
    qc.setQueryData(queryKeys.chat.models, [])
    const user = userEvent.setup()
    renderKeys(qc)
    await act(user)

    await vi.waitFor(() => expect(qc.getQueryState(queryKeys.chat.models)?.isInvalidated).toBe(true))
  })
})

describe('ConnectionKeys license key', () => {
  const extToken: AIVendorToken = { ...token, has_license_key: true }
  function renderExt(licenseKeyLabel?: string) {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
    return render(
      <QueryClientProvider client={qc}>
        <ConnectionKeys provider="ext:acme" licenseKeyLabel={licenseKeyLabel}
          entries={[{ provider: 'ext:acme', token: extToken }]} ensureConnectionId={() => Promise.resolve(1)} />
      </QueryClientProvider>,
    )
  }

  it('has no license key field when the extension does not ask for one', async () => {
    const user = userEvent.setup()
    renderExt()
    await user.click(screen.getByTestId('ai-token-row-7'))
    expect(screen.queryByTestId('ai-token-license-key')).toBeNull()
  })

  it('sends a typed license key; a blank field keeps the saved one', async () => {
    updateVendorToken.mockReset().mockResolvedValue(extToken)
    const user = userEvent.setup()
    renderExt('Acme license')
    await user.click(screen.getByTestId('ai-token-row-7'))
    expect(screen.getByText('Acme license (blank keeps current)')).toBeInTheDocument()

    await user.type(screen.getByTestId('ai-token-license-key'), ' lic-9 ')
    await user.click(update())
    expect(updateVendorToken).toHaveBeenCalledWith('ext:acme', 7, { name: 'Prod', api_key: '', license_key: 'lic-9' })
  })

  it('leaves license_key out when only the name changes', async () => {
    updateVendorToken.mockReset().mockResolvedValue(extToken)
    const user = userEvent.setup()
    renderExt('Acme license')
    await user.click(screen.getByTestId('ai-token-row-7'))
    await user.type(screen.getByPlaceholderText('Default'), '2')
    await user.click(update())
    expect(updateVendorToken).toHaveBeenCalledWith('ext:acme', 7, { name: 'Prod2', api_key: '' })
  })
})

describe('ConnectionKeys Store Terms', () => {
  const pending: StoreTermsStatus = {
    shipped: true, accepted: false, sign_in_required: false, trial_waiting: false, version: '1', markdown: '# Store Terms', preinstalled: ['deepl'], papers: [],
  }
  function renderProvider(provider: 'deepl' | 'openai') {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
    return render(
      <QueryClientProvider client={qc}>
        <ConnectionKeys provider={provider} entries={[]} ensureConnectionId={() => Promise.resolve(1)} />
      </QueryClientProvider>,
    )
  }

  it('the first key for a pre-installed integration needs the box ticked and sends the yes', async () => {
    getStoreTermsStatus.mockResolvedValue(pending)
    createVendorToken.mockReset().mockResolvedValue({ ...token, id: 9 })
    const user = userEvent.setup()
    renderProvider('deepl')
    await user.click(screen.getByTestId('ai-token-add'))
    expect(await screen.findByText('Store Terms')).toBeInTheDocument()
    await user.type(screen.getByTestId('ai-token-api-key'), 'dk-1')

    expect(screen.getByRole('button', { name: 'Add' })).toHaveAttribute('aria-disabled', 'true')
    await user.click(screen.getByRole('button', { name: 'Add' }))
    expect(createVendorToken).not.toHaveBeenCalled()

    await user.click(screen.getByTestId('store-terms-accept'))
    await user.click(screen.getByRole('button', { name: 'Add' }))
    await vi.waitFor(() => expect(createVendorToken).toHaveBeenCalledWith('deepl',
      { name: 'Default', api_key: 'dk-1', accept_store_terms: true, connection_id: 1, purpose: 'engine' }))
  })

  it('asks nothing for a provider that is not pre-installed, or once accepted', async () => {
    for (const [provider, status] of [['openai', pending], ['deepl', { ...pending, accepted: true, preinstalled: [] }]] as const) {
      getStoreTermsStatus.mockResolvedValue(status)
      createVendorToken.mockReset().mockResolvedValue({ ...token, id: 9 })
      const user = userEvent.setup()
      const view = renderProvider(provider)
      await user.click(screen.getByTestId('ai-token-add'))
      await vi.waitFor(() => expect(getStoreTermsStatus).toHaveBeenCalled())
      await user.type(screen.getByTestId('ai-token-api-key'), 'k-1')
      await user.click(screen.getByRole('button', { name: 'Add' }))
      await vi.waitFor(() => expect(createVendorToken).toHaveBeenCalledWith(provider,
        { name: 'Default', api_key: 'k-1', connection_id: 1, purpose: 'engine' }))
      expect(screen.queryByTestId('store-terms-accept')).toBeNull()
      view.unmount()
    }
  })
})
