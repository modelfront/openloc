import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { AIKeyMonthUsage, AIKeyUsage, AIModel } from '../../api'
import { KeyLimitChip, KeyLimitForm } from './KeyLimit'

const setAIKeyLimit = vi.fn()
const getAIKeyUsage = vi.fn()
vi.mock('../../api', () => ({
  setAIKeyLimit: (...a: unknown[]) => setAIKeyLimit(...a),
  getAIKeyUsage: (...a: unknown[]) => getAIKeyUsage(...a),
}))
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

const models: AIModel[] = [
  { id: 'claude-opus-5-5', label: 'Claude Opus 5.5', params: [] },
  { id: 'claude-haiku-5-5', label: 'Claude Haiku 5.5', params: [] },
]

const base: AIKeyUsage = { token_id: 7, input_tokens: 0, output_tokens: 0, tokens_limit: null, model_limits: [] }

function month(rows: { model: string; tokens: number }[]): AIKeyMonthUsage {
  return {
    ...base, month: '2026-12',
    models: rows.map(r => ({ model: r.model, purpose: 'mt', input_tokens: r.tokens, output_tokens: 0, calls: 1 })),
  }
}

function renderForm(usage: AIKeyUsage, onDone = vi.fn()) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <KeyLimitForm provider="claude" usage={usage} models={models} onDone={onDone} />
    </QueryClientProvider>,
  )
  return { onDone }
}

const modelRow = (model: string) => {
  const row = screen.getAllByRole('listitem').find(li => li.getAttribute('data-model') === model)
  if (!row) throw new Error(`no row for ${model}`)
  return row
}

beforeEach(() => {
  setAIKeyLimit.mockReset().mockResolvedValue(undefined)
  getAIKeyUsage.mockReset().mockResolvedValue(month([]))
})

describe('KeyLimitForm one limit', () => {
  it('a disabled Save says why in its tooltip', async () => {
    const user = userEvent.setup()
    renderForm(base)
    await user.hover(screen.getByTestId('key-limit-save'))
    // The tooltip's own text, not the error line beside the field, which can say the same.
    const tooltip = () => document.querySelector('[data-slot="tooltip-content"]')
    await waitFor(() => expect(tooltip()).toHaveTextContent('Nothing has changed yet.'))
    await user.unhover(screen.getByTestId('key-limit-save'))

    await user.type(screen.getByTestId('key-limit-input'), '0')
    await user.hover(screen.getByTestId('key-limit-save'))
    await waitFor(() => expect(tooltip()).toHaveTextContent('Enter a whole number above 0, or leave it empty.'))
    expect(setAIKeyLimit).not.toHaveBeenCalled()
  })
})

describe('KeyLimitForm per model', () => {
  const tooltip = () => document.querySelector('[data-slot="tooltip-content"]')

  it('lists every model off; a ticked model saves with no limit when empty, or with the number typed', async () => {
    getAIKeyUsage.mockResolvedValue(month([{ model: 'claude-sonnet-4', tokens: 1234 }]))
    const user = userEvent.setup()
    const { onDone } = renderForm(base)
    await user.click(screen.getByTestId('key-limit-mode-model'))

    // The provider's models, and a model this key used this month that the
    // provider no longer lists.
    await waitFor(() => expect(screen.getAllByRole('listitem')).toHaveLength(3))
    for (const model of ['claude-opus-5-5', 'claude-haiku-5-5', 'claude-sonnet-4']) {
      const row = modelRow(model)
      expect(within(row).getByRole('checkbox')).not.toBeChecked()
      expect(within(row).queryByRole('textbox')).toBeNull()
      expect(row).toHaveTextContent('Off')
    }
    expect(modelRow('claude-opus-5-5')).toHaveTextContent('Claude Opus 5.5')
    expect(modelRow('claude-sonnet-4')).toHaveTextContent('1,234 used this month')
    // Nothing ticked: a key that may call no model is refused.
    await user.hover(screen.getByTestId('key-limit-save'))
    await waitFor(() => expect(tooltip()).toHaveTextContent('Tick at least one model, or pick One limit.'))
    await user.unhover(screen.getByTestId('key-limit-save'))

    const opus = modelRow('claude-opus-5-5')
    await user.click(within(opus).getByRole('checkbox'))
    expect(within(opus).getByRole('textbox')).toHaveFocus()
    expect(within(opus).getByRole('textbox')).toHaveAttribute('placeholder', 'No limit')
    const haiku = modelRow('claude-haiku-5-5')
    await user.click(within(haiku).getByRole('checkbox'))
    const field = within(haiku).getByRole('textbox')
    // A limit of 0 is refused, and Save says for which model.
    await user.type(field, '0')
    await user.click(screen.getByTestId('key-limit-save'))
    expect(setAIKeyLimit).not.toHaveBeenCalled()
    await user.hover(screen.getByTestId('key-limit-save'))
    await waitFor(() => expect(tooltip()).toHaveTextContent('Enter a whole number above 0 for Claude Haiku 5.5, or leave it empty for no limit.'))
    await user.clear(field)
    await user.type(field, '50000')
    await user.click(screen.getByTestId('key-limit-save'))

    // opus on with no limit, haiku on with 50000, sonnet off (left out).
    await waitFor(() => expect(setAIKeyLimit).toHaveBeenCalledWith('claude', 7, {
      model_limits: [{ model: 'claude-opus-5-5', tokens_limit: null }, { model: 'claude-haiku-5-5', tokens_limit: 50000 }],
    }))
    await waitFor(() => expect(onDone).toHaveBeenCalled())
  })

  it('opens in Per model with the saved models ticked; switching to One limit saves the one limit', async () => {
    const user = userEvent.setup()
    renderForm({ ...base, model_limits: [
      { model: 'claude-haiku-5-5', tokens_limit: 9000, tokens: 10 }, { model: 'claude-opus-5-5', tokens_limit: null, tokens: 0 }] })
    expect(screen.getByTestId('key-limit-mode-model')).toHaveAttribute('aria-checked', 'true')
    const haiku = modelRow('claude-haiku-5-5')
    expect(within(haiku).getByRole('checkbox')).toBeChecked()
    expect(within(haiku).getByRole('textbox')).toHaveValue('9000')
    const opus = modelRow('claude-opus-5-5')
    expect(within(opus).getByRole('checkbox')).toBeChecked()
    expect(within(opus).getByRole('textbox')).toHaveValue('')

    await user.click(screen.getByTestId('key-limit-mode-key'))
    await user.type(screen.getByTestId('key-limit-input'), '700')
    await user.click(screen.getByTestId('key-limit-save'))
    await waitFor(() => expect(setAIKeyLimit).toHaveBeenCalledWith('claude', 7, { tokens_limit: 700 }))
  })

  it('unticking every model leaves Save disabled', async () => {
    const user = userEvent.setup()
    renderForm({ ...base, model_limits: [{ model: 'claude-haiku-5-5', tokens_limit: 9000, tokens: 0 }] })
    await user.click(within(modelRow('claude-haiku-5-5')).getByRole('checkbox'))
    await user.click(screen.getByTestId('key-limit-save'))
    await user.hover(screen.getByTestId('key-limit-save'))
    await waitFor(() => expect(tooltip()).toHaveTextContent('Tick at least one model, or pick One limit.'))
    expect(setAIKeyLimit).not.toHaveBeenCalled()
  })
})

describe('KeyLimitChip', () => {
  it.each<[string, AIKeyUsage, string]>([
    ['one limit', { ...base, input_tokens: 500, tokens_limit: 1000 }, '50% of limit'],
    ['models under 80%', { ...base, model_limits: [
      { model: 'a', tokens_limit: 100, tokens: 10 }, { model: 'b', tokens_limit: 100, tokens: 20 }] }, '2 models on'],
    ['models with no limit', { ...base, model_limits: [{ model: 'a', tokens_limit: null, tokens: 5000 }] }, '1 model on'],
    ['a model past 80%', { ...base, model_limits: [
      { model: 'a', tokens_limit: null, tokens: 900 }, { model: 'b', tokens_limit: 100, tokens: 85 }] }, '85% of a model limit'],
    ['a model at its limit', { ...base, model_limits: [{ model: 'a', tokens_limit: 100, tokens: 100 }] }, 'Model limit reached'],
  ])('%s', (_name, usage, text) => {
    render(<KeyLimitChip usage={usage} onClick={() => {}} />)
    expect(screen.getByTestId('ai-token-limit-7')).toHaveTextContent(text)
  })

  it('lists each model on, with its tokens and limit, in the tooltip', async () => {
    const usage = { ...base, model_limits: [
      { model: 'claude-opus-5-5', tokens_limit: 200_000, tokens: 12_000 },
      { model: 'claude-haiku-5-5', tokens_limit: null, tokens: 3_400 }] }
    render(<KeyLimitChip usage={usage} models={models} onClick={() => {}} />)
    await userEvent.hover(screen.getByTestId('ai-token-limit-7'))
    const hint = await screen.findByTestId('key-limit-breakdown')
    expect(hint).toHaveTextContent(`Claude Opus 5.5${(12_000).toLocaleString()} of ${(200_000).toLocaleString()} (6%)`)
    expect(hint).toHaveTextContent(`Claude Haiku 5.5${(3_400).toLocaleString()}, no limit`)
    expect(hint).toHaveTextContent('Other models are off.')
  })

  it('keeps the plain hint for one limit', async () => {
    render(<KeyLimitChip usage={{ ...base, tokens_limit: 1000 }} models={models} onClick={() => {}} />)
    await userEvent.hover(screen.getByTestId('ai-token-limit-7'))
    await waitFor(() => expect(document.querySelector('[data-slot="tooltip-content"]')).toHaveTextContent('Set the key\'s monthly token limits'))
    expect(screen.queryByTestId('key-limit-breakdown')).toBeNull()
  })
})
