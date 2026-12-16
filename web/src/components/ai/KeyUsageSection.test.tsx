import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { KeyUsageSection } from './KeyUsageSection'
import type { AIKeyMonthUsage, AIVendorToken } from '../../api'

const getAIKeyUsage = vi.fn()
vi.mock('../../api', () => ({
  getAIKeyUsage: (...args: unknown[]) => getAIKeyUsage(...args),
}))

const token: AIVendorToken = {
  id: 7, name: 'Prod', key_last4: 'abcd', connection_id: 1, purpose: 'engine', has_license_key: false,
  created_at: '2026-08-01T00:00:00Z',
}

const month: AIKeyMonthUsage = {
  token_id: 7, month: '2026-12', input_tokens: 5300, output_tokens: 1530,
  tokens_limit: 2_000_000, model_limits: [],
  models: [
    { model: 'claude-opus-5-5', purpose: 'mt', input_tokens: 5000, output_tokens: 1500, calls: 2 },
    { model: 'claude-haiku-5-5', purpose: 'qe_ape', input_tokens: 300, output_tokens: 30, calls: 1 },
    { model: 'claude-sonnet-5-5', purpose: 'assistant', input_tokens: 0, output_tokens: 0, calls: 1 },
  ],
}

function renderSection() {
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })}>
      <KeyUsageSection provider="claude" token={token} keys={[token]} onKeyChange={() => {}} />
    </QueryClientProvider>,
  )
}

describe('KeyUsageSection', () => {
  beforeEach(() => {
    getAIKeyUsage.mockReset().mockResolvedValue(month)
  })

  it('lists the month per model and use, input and output together, against the limit', async () => {
    renderSection()
    const opus = await screen.findByTestId('key-usage-claude-opus-5-5-mt')
    expect(within(opus).getAllByTestId('integration-type').map(c => c.textContent)).toEqual(['MT'])
    expect(within(opus).getByText((6500).toLocaleString())).toBeInTheDocument()
    const haiku = screen.getByTestId('key-usage-claude-haiku-5-5-qe_ape')
    expect(within(haiku).getAllByTestId('integration-type').map(c => c.textContent)).toEqual(['QE', 'APE'])
    expect(within(haiku).getByText((330).toLocaleString())).toBeInTheDocument()
    expect(within(screen.getByTestId('key-usage-claude-sonnet-5-5-assistant')).getAllByTestId('integration-type').map(c => c.textContent)).toEqual(['Assistant'])
    expect(screen.getByTestId('key-usage-tokens')).toHaveTextContent(`${(6830).toLocaleString()} of ${(2_000_000).toLocaleString()}`)
    expect(getAIKeyUsage).toHaveBeenCalledWith('claude', 7, expect.stringMatching(/^\d{4}-\d{2}$/))
  })

  it('reads its heading as one sentence: Usage of key <key> in <month>', async () => {
    renderSection()
    const heading = (await screen.findByRole('button', { name: 'Key' })).parentElement!
    expect(heading).toContainElement(screen.getByRole('button', { name: 'Month' }))
    expect(heading).toHaveTextContent(/^Usage of key\s*Prod\s*in\s*\w+ \d{4}$/)
  })

  it('shows the month without a limit when the key has none', async () => {
    getAIKeyUsage.mockReset().mockResolvedValue({ ...month, tokens_limit: null })
    renderSection()
    const total = await screen.findByTestId('key-usage-tokens')
    expect(total).toHaveTextContent((6830).toLocaleString())
    expect(total).not.toHaveTextContent(' of ')
    expect(screen.queryByRole('progressbar')).not.toBeInTheDocument()
  })
})
