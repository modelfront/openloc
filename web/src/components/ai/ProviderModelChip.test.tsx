import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { ProviderModelChip } from './ProviderModelChip'

// jsdom has no layout: report the model name as wider than its box, the way a
// narrow field cuts it short.
function cutShort(width: number) {
  const model = screen.getByText('claude-haiku-5-5')
  Object.defineProperty(model, 'scrollWidth', { configurable: true, value: width })
  Object.defineProperty(model, 'clientWidth', { configurable: true, value: 40 })
}

describe('ProviderModelChip', () => {
  it('shows the full provider, model and mode on hover when the model name is cut short', async () => {
    render(<ProviderModelChip provider="anthropic" name="Claude" model="claude-haiku-5-5" mode="qe_ape" />)
    cutShort(120)
    await userEvent.hover(screen.getByTestId('provider-model-chip'))
    expect(await screen.findByText('Claude claude-haiku-5-5 | qe_ape')).toBeInTheDocument()
  })

  it('shows no tooltip when the whole name fits', async () => {
    render(<ProviderModelChip provider="anthropic" name="Claude" model="claude-haiku-5-5" />)
    cutShort(40)
    await userEvent.hover(screen.getByTestId('provider-model-chip'))
    await new Promise(r => setTimeout(r, 300))
    expect(screen.queryByText('Claude claude-haiku-5-5')).not.toBeInTheDocument()
  })

  it('opens on keyboard focus when it is a tab stop', async () => {
    render(<ProviderModelChip provider="anthropic" name="Claude" model="claude-haiku-5-5" focusable />)
    cutShort(120)
    await userEvent.tab()
    expect(screen.getByTestId('provider-model-chip')).toHaveFocus()
    expect(await screen.findByText('Claude claude-haiku-5-5')).toBeInTheDocument()
  })
})
