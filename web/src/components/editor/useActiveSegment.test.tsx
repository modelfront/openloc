// A mousedown outside the grid, the sidebar and every popup closes the open
// segment. Where the mousedown landed is decided from the path it took, so a
// popup row its own handler removes in that same mousedown (an @ list closing
// on a pick) still counts as inside the popup.
import { describe, it, expect } from 'vitest'
import { useRef, useState } from 'react'
import { createPortal, flushSync } from 'react-dom'
import { act, fireEvent, render, screen } from '@testing-library/react'
import { useActiveSegment } from './useActiveSegment'

function Harness() {
  const scrollRef = useRef<HTMLDivElement>(null)
  const { activeSegmentIdx, switchActiveSegment } = useActiveSegment(scrollRef)
  const [listOpen, setListOpen] = useState(true)
  return (
    <>
      <div ref={scrollRef} data-testid="grid" />
      <button type="button" data-testid="open" onClick={() => { void switchActiveSegment(3) }}>open</button>
      <span data-testid="active">{String(activeSegmentIdx)}</span>
      <p data-testid="outside">outside</p>
      {/* A pick empties the list while the popup stays for its exit animation.
          A real click lets React remove the row before the document handler
          runs (a microtask between the two listeners); flushSync does the same
          under fireEvent. */}
      {createPortal(
        <div data-slot="popover-content">
          <ul>
            {listOpen && <li data-testid="pick" onMouseDown={e => { e.preventDefault(); flushSync(() => setListOpen(false)) }}>Lena</li>}
          </ul>
        </div>,
        document.body,
      )}
    </>
  )
}

async function setup() {
  render(<Harness />)
  await act(async () => { fireEvent.click(screen.getByTestId('open')) })
  expect(screen.getByTestId('active')).toHaveTextContent('3')
}

describe('useActiveSegment click-outside', () => {
  it('keeps the segment open when a popup row removes itself on mousedown', async () => {
    await setup()
    const pick = screen.getByTestId('pick')
    await act(async () => { fireEvent.mouseDown(pick) })
    expect(pick.isConnected).toBe(false)
    expect(screen.getByTestId('active')).toHaveTextContent('3')
  })

  it('closes the segment on a mousedown outside', async () => {
    await setup()
    await act(async () => { fireEvent.mouseDown(screen.getByTestId('outside')) })
    expect(screen.getByTestId('active')).toHaveTextContent('null')
  })
})
