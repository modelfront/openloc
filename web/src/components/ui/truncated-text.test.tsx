import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { TruncatedText } from './truncated-text'

const TEXT = 'Olivia Owner (owner@seed.example.com)'

// jsdom has no layout: report the text as wider than its box, the way a
// narrow row cuts it short.
function setWidth(scrollWidth: number) {
  const el = screen.getByText(TEXT)
  Object.defineProperty(el, 'scrollWidth', { configurable: true, value: scrollWidth })
  Object.defineProperty(el, 'clientWidth', { configurable: true, value: 100 })
  return el
}

describe('TruncatedText', () => {
  it('shows the full text on hover when it is cut short', async () => {
    render(<TruncatedText>{TEXT}</TruncatedText>)
    await userEvent.hover(setWidth(300))
    await waitFor(() => expect(screen.getAllByText(TEXT)).toHaveLength(2))
  })

  it('shows no tooltip when the text fits', async () => {
    render(<TruncatedText>{TEXT}</TruncatedText>)
    await userEvent.hover(setWidth(100))
    await new Promise(r => setTimeout(r, 300))
    expect(screen.getAllByText(TEXT)).toHaveLength(1)
  })

  it('wraps to two lines and shows the full text when the second line is cut short', async () => {
    render(<TruncatedText lines={2}>{TEXT}</TruncatedText>)
    const el = setWidth(100)
    expect(el).toHaveClass('line-clamp-2')
    expect(el).not.toHaveClass('truncate')
    Object.defineProperty(el, 'scrollHeight', { configurable: true, value: 60 })
    Object.defineProperty(el, 'clientHeight', { configurable: true, value: 40 })
    await userEvent.hover(el)
    await waitFor(() => expect(screen.getAllByText(TEXT)).toHaveLength(2))
  })

  it('on one line, a box a pixel taller than its line shows no tooltip', async () => {
    render(<TruncatedText>{TEXT}</TruncatedText>)
    const el = setWidth(100)
    Object.defineProperty(el, 'scrollHeight', { configurable: true, value: 21 })
    Object.defineProperty(el, 'clientHeight', { configurable: true, value: 20 })
    await userEvent.hover(el)
    await new Promise(r => setTimeout(r, 300))
    expect(screen.getAllByText(TEXT)).toHaveLength(1)
  })

  it('opens on keyboard focus when it is a tab stop', async () => {
    render(<TruncatedText focusable>{TEXT}</TruncatedText>)
    const el = setWidth(300)
    await userEvent.tab()
    expect(el).toHaveFocus()
    await waitFor(() => expect(screen.getAllByText(TEXT)).toHaveLength(2))
  })
})
