// The app's hover hints: <Hint>, Button's and Chip's `tooltip`, and the
// data-tooltip layer for DOM built outside React. None of them may fall back
// to a native `title`.

import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, screen, cleanup, fireEvent, waitFor } from '@testing-library/react'

import { Button } from './button'
import { Chip } from './chip'
import { DataTooltipLayer, DATA_TOOLTIP } from './data-tooltip-layer'
import { Hint, Tooltip, TooltipContent, TooltipTrigger } from './tooltip'
import { expectNoTooltip, expectTooltip, openTooltip } from '@/test/tooltip'

afterEach(cleanup)

describe('Hint', () => {
  it('shows its label on hover, on the element itself, with no title', async () => {
    render(<Hint label="Created 3 May"><time data-testid="t">3 May</time></Hint>)
    const el = screen.getByTestId('t')
    expect(el.tagName).toBe('TIME')
    expect(el).not.toHaveAttribute('title')
    await expectTooltip(el, 'Created 3 May')
  })

  it('renders the element alone when the label is empty', async () => {
    render(<Hint label={undefined}><span data-testid="s">x</span></Hint>)
    await expectNoTooltip(screen.getByTestId('s'))
  })

  it('keeps the same element, and its focus, when the label comes and goes', () => {
    const { rerender } = render(<Hint label={undefined}><button data-testid="b">x</button></Hint>)
    const before = screen.getByTestId('b')
    before.focus()
    rerender(<Hint label="Now with a hint"><button data-testid="b">x</button></Hint>)
    expect(screen.getByTestId('b')).toBe(before)
    expect(document.activeElement).toBe(before)
  })

  it('passes a parent trigger\'s props through to the element', async () => {
    const onClick = vi.fn()
    render(
      <Tooltip>
        <TooltipTrigger render={<Hint label="inner"><span data-testid="s">x</span></Hint>} onClick={onClick} />
        <TooltipContent>outer</TooltipContent>
      </Tooltip>,
    )
    fireEvent.click(screen.getByTestId('s'))
    expect(onClick).toHaveBeenCalledTimes(1)
  })
})

describe('Button tooltip', () => {
  it('shows the tooltip and names an icon-only button by it', async () => {
    render(<Button size="icon" tooltip="Rename"><svg /></Button>)
    const button = screen.getByRole('button', { name: 'Rename' })
    expect(button).not.toHaveAttribute('title')
    await expectTooltip(button, 'Rename')
  })

  it('keeps a given aria-label and leaves a text button\'s name alone', () => {
    render(
      <>
        <Button size="icon" aria-label="Delete row" tooltip="Delete"><svg /></Button>
        <Button tooltip="Saves the draft">Save</Button>
      </>,
    )
    expect(screen.getByRole('button', { name: 'Delete row' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Save' })).toBeInTheDocument()
  })
})

describe('Button tooltip while disabled', () => {
  it('still shows the hint, and the click stays blocked', async () => {
    const onClick = vi.fn()
    render(<Button disabled tooltip="Up to 100 files per message" onClick={onClick}>Attach</Button>)
    const button = screen.getByRole('button', { name: 'Attach' })
    expect(button).toHaveAttribute('aria-disabled', 'true')
    fireEvent.click(button)
    expect(onClick).not.toHaveBeenCalled()
    await expectTooltip(button, 'Up to 100 files per message')
  })
})

describe('Chip tooltip', () => {
  it('shows the tooltip with no title', async () => {
    render(<Chip data-testid="c" tooltip="Pending review">Pending</Chip>)
    const chip = screen.getByTestId('c')
    expect(chip).not.toHaveAttribute('title')
    await expectTooltip(chip, 'Pending review')
  })
})

describe('DataTooltipLayer', () => {
  function node(label: string): HTMLElement {
    const el = document.createElement('span')
    el.setAttribute(DATA_TOOLTIP, label)
    el.textContent = 'teh'
    document.body.appendChild(el)
    return el
  }
  afterEach(() => {
    document.querySelectorAll(`[${DATA_TOOLTIP}]`).forEach(el => el.remove())
  })

  it('shows the data-tooltip of a node built outside React', async () => {
    render(<DataTooltipLayer />)
    await expectTooltip(node('Possible spelling mistake'), 'Possible spelling mistake')
  })

  // On a small node the tooltip's arrow lands under the pointer; the pointer
  // over the tooltip itself still counts as over the node.
  it('stays open while the pointer is over the tooltip itself', async () => {
    render(<DataTooltipLayer />)
    const el = node('Possible spelling mistake')
    fireEvent.pointerOver(el)
    await waitFor(() => expect(openTooltip()).toHaveTextContent('Possible spelling mistake'))
    fireEvent.pointerOver(openTooltip()!)
    await new Promise(r => setTimeout(r, 300))
    expect(openTooltip()).toHaveTextContent('Possible spelling mistake')
  })

  // Each way the tooltip must go away while the pointer stays on the node.
  it.each([
    ['a click', (el: HTMLElement) => fireEvent.pointerDown(el)],
    ['a key press', (el: HTMLElement) => fireEvent.keyDown(el, { key: 'a' })],
    ['the node leaving the page', (el: HTMLElement) => el.remove()],
  ])('hides on %s', async (_what, act: (el: HTMLElement) => void) => {
    render(<DataTooltipLayer />)
    const el = node('Possible spelling mistake')
    fireEvent.pointerOver(el)
    await waitFor(() => expect(openTooltip()).toHaveTextContent('Possible spelling mistake'))
    act(el)
    await waitFor(() => expect(openTooltip()).toBeNull())
  })
})
