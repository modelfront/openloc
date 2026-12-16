import { describe, it, expect, vi } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { ConnectionKeys } from './ConnectionKeys'
import { queryKeys } from '../../lib/query-keys'
import type { AIKeyUsage, AIModel, AIVendorToken, StoreTermsStatus } from '../../api'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

const createVendorToken = vi.fn()
const deleteVendorToken = vi.fn()
const getStoreTermsStatus = vi.fn()
const listAIKeyUsage = vi.fn(() => Promise.resolve([] as AIKeyUsage[]))
const setAIKeyLimit = vi.fn()
vi.mock('../../api', async () => ({
  listAIKeyUsage: () => listAIKeyUsage(),
  setAIKeyLimit: (...args: unknown[]) => setAIKeyLimit(...args),
  storeTermsPending: (await vi.importActual<typeof import('../../api/storeTerms')>('../../api/storeTerms')).storeTermsPending,
  getStoreTermsStatus: () => getStoreTermsStatus(),
  createVendorToken: (...args: unknown[]) => createVendorToken(...args),
  deleteVendorToken: (...args: unknown[]) => deleteVendorToken(...args),
  listEnginesUsingKey: () => Promise.resolve([]),
  listKeylessEngines: () => Promise.resolve([]),
  attachKeyToEngines: vi.fn(),
}))

const token: AIVendorToken = {
  id: 7, name: 'Prod', key_last4: 'abcd', connection_id: 1, purpose: 'engine', has_license_key: false,
  created_at: '2026-08-01T00:00:00Z',
}

function renderKeys(qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } }), models: AIModel[] = []) {
  return render(
    <QueryClientProvider client={qc}>
      <ConnectionKeys provider="openai" entries={[{ provider: 'openai', token }]} models={models} ensureConnectionId={() => Promise.resolve(1)} onShowUsage={() => {}} />
    </QueryClientProvider>,
  )
}

describe('ConnectionKeys key row', () => {
  it('shows the key name without the key\'s last four characters', () => {
    renderKeys()
    const row = screen.getByTestId('ai-token-row-7')
    expect(row).toHaveTextContent('Prod')
    expect(row).not.toHaveTextContent('abcd')
  })

  it('is not clickable: a click on it opens no key form', async () => {
    const user = userEvent.setup()
    renderKeys()
    const row = screen.getByTestId('ai-token-row-7')
    expect(row).not.toHaveAttribute('role', 'button')
    await user.click(row)
    expect(screen.queryByTestId('ai-token-form')).toBeNull()
  })
})

describe('ConnectionKeys key changes', () => {
  it.each<[string, (user: ReturnType<typeof userEvent.setup>) => Promise<void>]>([
    ['adding', async user => {
      await user.click(screen.getByTestId('ai-token-add'))
      await user.type(screen.getAllByTestId('ai-token-api-key')[0], 'sk-new')
      await user.click(screen.getByRole('button', { name: 'Add' }))
    }],
    ['removing', async user => {
      await user.click(screen.getByRole('button', { name: 'Remove' }))
      await user.click(await screen.findByRole('button', { name: 'Delete' }))
    }],
  ])('%s a key reloads the chat model list', async (_what, act) => {
    createVendorToken.mockResolvedValue({ ...token, id: 8 })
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
    await user.click(screen.getByTestId('ai-token-add'))
    expect(screen.queryByTestId('ai-token-license-key')).toBeNull()
  })

  it('sends a typed license key with a new key, and leaves it out when blank', async () => {
    createVendorToken.mockReset().mockResolvedValue({ ...extToken, id: 8 })
    const user = userEvent.setup()
    renderExt('Acme license')
    await user.click(screen.getByTestId('ai-token-add'))
    expect(screen.getByText('Acme license')).toBeInTheDocument()
    await user.type(screen.getByTestId('ai-token-api-key'), 'sk-1')
    await user.type(screen.getByTestId('ai-token-license-key'), ' lic-9 ')
    await user.click(screen.getByRole('button', { name: 'Add' }))
    expect(createVendorToken).toHaveBeenCalledWith('ext:acme', expect.objectContaining({ api_key: 'sk-1', license_key: 'lic-9' }))

    createVendorToken.mockClear()
    await user.click(await screen.findByTestId('ai-token-add'))
    await user.type(screen.getByTestId('ai-token-api-key'), 'sk-2')
    await user.click(screen.getByRole('button', { name: 'Add' }))
    expect(createVendorToken).toHaveBeenCalledWith('ext:acme', expect.not.objectContaining({ license_key: expect.anything() }))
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

describe('ConnectionKeys usage and limits', () => {
  // Input and output count together against the one limit.
  const usage = (input: number, limit: number | null, output = 0): AIKeyUsage => ({
    token_id: 7, input_tokens: input, output_tokens: output, tokens_limit: limit, model_limits: [],
  })

  it.each<[string, AIKeyUsage, string]>([
    ['no limit', usage(9_000_000, null), 'No limit'],
    ['under 80%', usage(100, 1000, 20), '12% of limit'],
    ['at 80%', usage(500, 1000, 300), '80% of limit'],
    ['at the limit', usage(600, 1000, 400), 'Limit reached'],
  ])('shows the limit chip of a key %s', async (_what, u, chip) => {
    listAIKeyUsage.mockResolvedValueOnce([u])
    renderKeys()
    expect(await screen.findByTestId('ai-token-limit-7')).toHaveTextContent(chip)
  })

  it('the chip\'s tooltip names each model on from the provider\'s list, else by its id', async () => {
    listAIKeyUsage.mockResolvedValueOnce([{ ...usage(0, null), model_limits: [
      { model: 'gpt-5', tokens_limit: 1000, tokens: 250 }, { model: 'gpt-old', tokens_limit: null, tokens: 40 }] }])
    renderKeys(undefined, [{ id: 'gpt-5', label: 'GPT-5', params: [] }])
    await userEvent.hover(await screen.findByTestId('ai-token-limit-7'))
    const hint = await screen.findByTestId('key-limit-breakdown')
    expect(hint).toHaveTextContent(`GPT-5250 of ${(1000).toLocaleString()} (25%)`)
    expect(hint).not.toHaveTextContent('gpt-5')
    expect(hint).toHaveTextContent('gpt-old40, no limit')
  })

  it('the chip opens the limit form in the key\'s row, not the key editor; Save sends the one limit', async () => {
    listAIKeyUsage.mockResolvedValue([usage(10, 1000)])
    setAIKeyLimit.mockResolvedValue(undefined)
    const user = userEvent.setup()
    renderKeys()
    await user.click(await screen.findByTestId('ai-token-limit-7'))
    const row = screen.getByTestId('ai-token-row-7')
    const input = within(row).getByTestId('key-limit-input')
    expect(input).toHaveValue('1000')
    // The row grows: the key's line stays whole, and the form sits under it in the same row.
    const chip = within(row).getByTestId('ai-token-limit-7')
    expect(within(row).getByRole('button', { name: 'Remove' })).toBeInTheDocument()
    expect(chip.compareDocumentPosition(input) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(within(row).getByTestId('ai-token-limit-panel-7')).toContainElement(input)
    // While the form is open, a click on the key's name does not open the key editor.
    await user.click(within(row).getByText('Prod'))
    expect(screen.queryByTestId('ai-token-form')).not.toBeInTheDocument()

    // Digits only; Enter saves.
    await user.clear(input)
    await user.type(input, 'ab25,0e0x{Enter}')
    expect(setAIKeyLimit).toHaveBeenCalledWith('openai', 7, { tokens_limit: 2500 })
    expect(screen.queryByTestId('ai-token-form')).not.toBeInTheDocument()
    await waitFor(() => expect(screen.queryByTestId('key-limit-input')).not.toBeInTheDocument())
  })

  it('a second click on the chip closes the limit form and leaves the plain row', async () => {
    listAIKeyUsage.mockResolvedValue([usage(10, 1000)])
    const user = userEvent.setup()
    renderKeys()
    await user.click(await screen.findByTestId('ai-token-limit-7'))
    expect(screen.getByTestId('key-limit-input')).toBeInTheDocument()
    await user.click(screen.getByTestId('ai-token-limit-7'))
    expect(screen.queryByTestId('key-limit-input')).not.toBeInTheDocument()
    expect(screen.queryByTestId('ai-token-limit-panel-7')).not.toBeInTheDocument()
  })

  it('several keys keep their limit forms open at once; saving one closes only that one', async () => {
    const backup: AIVendorToken = { ...token, id: 8, name: 'Backup' }
    listAIKeyUsage.mockResolvedValue([usage(10, 1000), { ...usage(20, 2000), token_id: 8 }])
    setAIKeyLimit.mockClear().mockResolvedValue(undefined)
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
        <ConnectionKeys provider="openai" entries={[{ provider: 'openai', token }, { provider: 'openai', token: backup }]}
          ensureConnectionId={() => Promise.resolve(1)} />
      </QueryClientProvider>,
    )
    await user.click(await screen.findByTestId('ai-token-limit-7'))
    await user.click(screen.getByTestId('ai-token-limit-8'))
    const prod = screen.getByTestId('ai-token-row-7')
    const back = screen.getByTestId('ai-token-row-8')
    expect(within(prod).getByTestId('key-limit-input')).toHaveValue('1000')
    expect(within(back).getByTestId('key-limit-input')).toHaveValue('2000')

    await user.clear(within(back).getByTestId('key-limit-input'))
    await user.type(within(back).getByTestId('key-limit-input'), '3000{Enter}')
    expect(setAIKeyLimit).toHaveBeenCalledWith('openai', 8, { tokens_limit: 3000 })
    await waitFor(() => expect(within(back).queryByTestId('key-limit-input')).not.toBeInTheDocument())
    expect(within(prod).getByTestId('key-limit-input')).toHaveValue('1000')
  })

  it('an empty limit saves as no limit; 0 is refused in the row', async () => {
    listAIKeyUsage.mockResolvedValue([usage(10, 1000)])
    setAIKeyLimit.mockClear().mockResolvedValue(undefined)
    const user = userEvent.setup()
    renderKeys()
    await user.click(await screen.findByTestId('ai-token-limit-7'))
    const input = screen.getByTestId('key-limit-input')
    await user.clear(input)
    await user.type(input, '0')
    expect(screen.getByRole('alert')).toHaveTextContent('Enter a whole number above 0, or leave it empty.')
    await user.click(screen.getByTestId('key-limit-save'))
    expect(setAIKeyLimit).not.toHaveBeenCalled()

    await user.clear(input)
    await user.click(screen.getByTestId('key-limit-save'))
    expect(setAIKeyLimit).toHaveBeenCalledWith('openai', 7, { tokens_limit: null })
  })

  it('Escape closes the limit form unsaved', async () => {
    listAIKeyUsage.mockResolvedValue([usage(10, 1000)])
    setAIKeyLimit.mockClear()
    const user = userEvent.setup()
    renderKeys()
    await user.click(await screen.findByTestId('ai-token-limit-7'))
    await user.type(screen.getByTestId('key-limit-input'), '5{Escape}')
    expect(screen.queryByTestId('key-limit-input')).not.toBeInTheDocument()
    expect(screen.getByTestId('ai-token-limit-7')).toBeInTheDocument()
    expect(setAIKeyLimit).not.toHaveBeenCalled()
  })

  it('the chart button shows the key\'s usage, without opening the key editor', async () => {
    listAIKeyUsage.mockResolvedValueOnce([usage(10, 1000)])
    const onShowUsage = vi.fn()
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <ConnectionKeys provider="openai" entries={[{ provider: 'openai', token }]} ensureConnectionId={() => Promise.resolve(1)} onShowUsage={onShowUsage} />
      </QueryClientProvider>,
    )
    await user.click(await screen.findByTestId('ai-token-usage-7'))
    expect(onShowUsage).toHaveBeenCalledWith(7)
    expect(screen.queryByTestId('ai-token-form')).not.toBeInTheDocument()
  })

  it('shows no usage for a reader who may not see it, and does not ask for it', async () => {
    listAIKeyUsage.mockClear()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <ConnectionKeys provider="openai" entries={[{ provider: 'openai', token }]} ensureConnectionId={() => Promise.resolve(1)} readOnly />
      </QueryClientProvider>,
    )
    expect(screen.getByTestId('ai-token-row-7')).toBeInTheDocument()
    expect(screen.queryByTestId('ai-token-usage-7')).not.toBeInTheDocument()
    expect(listAIKeyUsage).not.toHaveBeenCalled()
  })
})
