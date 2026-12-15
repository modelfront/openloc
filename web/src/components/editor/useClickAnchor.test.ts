import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderHook } from '@testing-library/react'
import { useClickAnchor, type AnchorVirtualizer } from './useClickAnchor'

// A frame queue the test advances by hand.
let frames = new Map<number, FrameRequestCallback>()
let nextFrame = 1
function runFrame() {
  const due = [...frames.values()]
  frames = new Map()
  due.forEach(cb => cb(0))
}

// A row whose screen top the test sets.
function row(idx: number, top: () => number) {
  const el = document.createElement('div')
  el.dataset.segmentIdx = String(idx)
  el.getBoundingClientRect = () => ({ top: top(), bottom: top() + 30, left: 0, right: 0, width: 0, height: 30, x: 0, y: top(), toJSON: () => ({}) })
  return el
}

const virtualizer = { measurementsCache: [], options: { scrollMargin: 0 } } as unknown as AnchorVirtualizer

describe('useClickAnchor', () => {
  let list: HTMLDivElement
  let scrollWrites: number[]

  beforeEach(() => {
    frames = new Map()
    nextFrame = 1
    vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback) => { frames.set(nextFrame, cb); return nextFrame++ })
    vi.stubGlobal('cancelAnimationFrame', (id: number) => { frames.delete(id) })
    list = document.createElement('div')
    scrollWrites = []
    let scrollTop = 0
    Object.defineProperty(list, 'scrollTop', { get: () => scrollTop, set: v => { scrollWrites.push(v - scrollTop); scrollTop = v } })
    document.body.appendChild(list)
  })

  afterEach(() => {
    list.remove()
    vi.unstubAllGlobals()
  })

  it('scrolls the clicked row back to where it was clicked, and stops when the next row opens', () => {
    // Row 1 is clicked at y=100 and the layout then pushes it to y=300, where
    // it stays (the stub ignores scrolling). Row 2 holds still at y=500.
    let row1Top = 100
    list.append(row(1, () => row1Top), row(2, () => 500))
    const ref = { current: list }
    const { result, rerender } = renderHook(({ idx }) => useClickAnchor(idx, ref, virtualizer), { initialProps: { idx: null as number | null } })

    result.current.captureAnchorBeforeActivate(1)
    row1Top = 300
    rerender({ idx: 1 })
    runFrame()
    expect(scrollWrites).toEqual([200])

    // Row 2 opens before row 1's loop has settled: only row 2's loop runs now,
    // and row 2 is where it was clicked, so nothing scrolls.
    result.current.captureAnchorBeforeActivate(2)
    rerender({ idx: 2 })
    scrollWrites = []
    for (let i = 0; i < 10; i++) runFrame()
    expect(scrollWrites).toEqual([])
  })

  it('leaves the activation skipNextSettle hands over to its caller, and anchors the click after it', () => {
    let row1Top = 100
    let row2Top = 400
    list.append(row(1, () => row1Top), row(2, () => row2Top))
    const ref = { current: list }
    const { result, rerender } = renderHook(({ idx }) => useClickAnchor(idx, ref, virtualizer), { initialProps: { idx: null as number | null } })

    result.current.captureAnchorBeforeActivate(1)
    result.current.skipNextSettle(1)
    row1Top = 300
    rerender({ idx: 1 })
    for (let i = 0; i < 5; i++) runFrame()
    expect(scrollWrites).toEqual([])

    // The skip covered that one activation: the next click is anchored again.
    result.current.captureAnchorBeforeActivate(2)
    row2Top = 450
    rerender({ idx: 2 })
    runFrame()
    expect(scrollWrites).toEqual([50])
  })

  it('anchors the next click when the row handed over never opens', () => {
    // A scroll that does not open its row (the spell check dialog) hands over
    // a row that never becomes active; the click after it is still anchored.
    let row1Top = 100
    let row7Top = 600
    list.append(row(1, () => row1Top), row(7, () => row7Top))
    const ref = { current: list }
    const { result, rerender } = renderHook(({ idx }) => useClickAnchor(idx, ref, virtualizer), { initialProps: { idx: null as number | null } })

    result.current.skipNextSettle(7)
    result.current.captureAnchorBeforeActivate(1)
    row1Top = 300
    rerender({ idx: 1 })
    runFrame()
    expect(scrollWrites).toEqual([200])

    // Nor is a later click on the handed-over row skipped.
    result.current.captureAnchorBeforeActivate(7)
    row7Top = 650
    rerender({ idx: 7 })
    scrollWrites = []
    runFrame()
    expect(scrollWrites).toEqual([50])
  })
})
