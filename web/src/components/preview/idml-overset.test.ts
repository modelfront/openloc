import { describe, it, expect, afterEach } from 'vitest'
import { renderHook } from '@testing-library/react'
import { OVERSET_CLASS, oversetKeep, textLines, useIdmlOverset, type IdmlOversetOptions } from './idml-overset'

describe('textLines', () => {
  it('merges the boxes of one line and keeps lines apart', () => {
    const lines = textLines([
      { top: 0, bottom: 20 }, { top: 2, bottom: 18 }, // one line, two runs
      { top: 20, bottom: 40 },
      { top: 40, bottom: 60 },
    ])
    expect(lines).toEqual([{ top: 0, bottom: 20 }, { top: 20, bottom: 40 }, { top: 40, bottom: 60 }])
  })
})

describe('oversetKeep', () => {
  const lines = [{ top: 0, bottom: 20 }, { top: 20, bottom: 40 }, { top: 40, bottom: 60 }]

  it('is null when every line fits', () => {
    expect(oversetKeep({ top: 0, bottom: 60 }, 60, lines)).toBeNull()
  })

  it('lets the bottoms of letters hang below the frame, as InDesign does', () => {
    expect(oversetKeep({ top: 0, bottom: 52 }, 52, lines)).toBeNull()
  })

  it('shows the one line of a frame shorter than the line', () => {
    expect(oversetKeep({ top: 0, bottom: 13 }, 13, [{ top: 2, bottom: 19 }])).toBeNull()
  })

  it('keeps the lines that fit, as a share of the text box', () => {
    // The third line has only 5 of its 20 px inside: it is cut, whole.
    expect(oversetKeep({ top: 0, bottom: 45 }, 45, lines)).toBeCloseTo(40 / 45)
  })

  it('counts the frame inset: lines must fit above the bottom padding', () => {
    expect(oversetKeep({ top: 0, bottom: 60 }, 45, lines)).toBeCloseTo(40 / 60)
  })

  it('hides all of the text when not even the first line fits', () => {
    expect(oversetKeep({ top: 0, bottom: 8 }, 8, lines)).toBe(0)
  })
})

/** A frame document with a window, as the pane has. */
function frameDoc(body: string): Document {
  const frame = document.createElement('iframe')
  document.body.appendChild(frame)
  const doc = frame.contentDocument!
  doc.body.innerHTML = body
  return doc
}

afterEach(() => { document.body.innerHTML = '' })

/** jsdom lays nothing out: the text box gets a height and its text the given lines. */
function layOut(doc: Document, height: number, lines: { top: number; bottom: number }[]) {
  for (const tx of doc.querySelectorAll<HTMLElement>('.tx')) {
    tx.getBoundingClientRect = () => ({ top: 0, bottom: height, left: 0, right: 100 }) as DOMRect
  }
  doc.createRange = () => {
    const range = document.createRange()
    range.getClientRects = () => lines.map(l => ({ ...l, left: 0, right: 100, width: 100, height: l.bottom - l.top })) as unknown as DOMRectList
    return range
  }
}

const FRAME = '<div class="bx"><div class="tx"><p><span data-seg="1">One two three</span></p></div></div>'

function setup(height: number, lines: { top: number; bottom: number }[], opts: Partial<IdmlOversetOptions> = {}, frame = FRAME) {
  const doc = frameDoc(frame)
  layOut(doc, height, lines)
  const initial: IdmlOversetOptions = { doc, format: 'idml', ...opts }
  renderHook(() => useIdmlOverset(initial))
  return { doc }
}

const box = (doc: Document) => doc.querySelector('.bx') as HTMLElement
const cut = (doc: Document) => (doc.querySelector('.tx') as HTMLElement).style.getPropertyValue('--ol-cut')

const lines = [{ top: 0, bottom: 20 }, { top: 20, bottom: 40 }, { top: 40, bottom: 60 }]

describe('useIdmlOverset', () => {
  it('marks a frame whose text does not fit and hides the lines past its bottom', () => {
    const { doc } = setup(45, lines)
    expect(box(doc).classList.contains(OVERSET_CLASS)).toBe(true)
    expect(cut(doc)).toBe('11.11%')
  })

  it('reads the lines of the text, not the box of its whole paragraph', () => {
    const doc = frameDoc(FRAME)
    layOut(doc, 45, lines)
    // A range over the whole text box also gives the paragraph's box, as tall
    // as all its lines: taken as one line, it would read as fitting.
    const make = doc.createRange.bind(doc)
    doc.createRange = () => {
      const range = make()
      const select = range.selectNodeContents.bind(range)
      let whole = false
      range.selectNodeContents = (node: Node) => { whole = node instanceof Element; select(node) }
      const rects = range.getClientRects
      range.getClientRects = () => (whole
        ? [{ top: 0, bottom: 60, left: 0, right: 100, width: 100, height: 60 }, ...rects()]
        : rects()) as unknown as DOMRectList
      return range
    }
    renderHook(() => useIdmlOverset({ doc, format: 'idml' }))
    expect(box(doc).classList.contains(OVERSET_CLASS)).toBe(true)
  })

  it('leaves a frame whose text fits as it is', () => {
    const { doc } = setup(60, lines)
    expect(box(doc).classList.contains(OVERSET_CLASS)).toBe(false)
  })

  it('measures again when the text changes, as a typed draft does', async () => {
    const { doc } = setup(60, lines)
    doc.querySelector('[data-seg="1"]')!.textContent = 'One two three four'
    await new Promise(r => setTimeout(r, 0))
    expect(box(doc).classList.contains(OVERSET_CLASS)).toBe(false)
    layOut(doc, 45, lines)
    doc.querySelector('[data-seg="1"]')!.textContent = 'One two three four five'
    await new Promise(r => setTimeout(r, 0))
    expect(box(doc).classList.contains(OVERSET_CLASS)).toBe(true)
  })

  it('does nothing to another format: PowerPoint shows text past its box', () => {
    const { doc } = setup(45, lines, { format: 'pptx' })
    expect(box(doc).classList.contains(OVERSET_CLASS)).toBe(false)
  })

  it('leaves a frame the preview says not to check, a thread or columns, also as text is typed', async () => {
    const { doc } = setup(45, lines, {}, FRAME.replace('class="tx"', 'class="tx" data-overset="off"'))
    expect(box(doc).classList.contains(OVERSET_CLASS)).toBe(false)
    doc.querySelector('[data-seg="1"]')!.textContent = 'One two three four'
    await new Promise(r => setTimeout(r, 0))
    expect(box(doc).classList.contains(OVERSET_CLASS)).toBe(false)
    expect(cut(doc)).toBe('')
  })
})

describe('useIdmlOverset on a turned frame', () => {
  it('measures a rotated frame with its turn undone, then puts the turn back', () => {
    const doc = frameDoc('<div class="it" style="transform:rotate(90deg)">' + FRAME + '</div>')
    const it = doc.querySelector('.it') as HTMLElement
    const view = doc.defaultView as Window & { DOMMatrixReadOnly?: unknown }
    // jsdom has no DOMMatrix: a stand-in that reads a quarter turn.
    view.DOMMatrixReadOnly = class { a = 0; b = 1; c = -1; d = 0 }
    view.getComputedStyle = ((el: Element) => ({ transform: el === it ? 'matrix(0, 1, -1, 0, 0, 0)' : 'none', paddingBottom: '0px' })) as unknown as typeof view.getComputedStyle
    const tx = doc.querySelector('.tx') as HTMLElement
    // Upright, the box is 45 px tall and three 20 px lines overflow it; on
    // screen, turned, the same text reads as fitting.
    tx.getBoundingClientRect = () => (it.style.transform === 'none'
      ? { top: 0, bottom: 45, left: 0, right: 100 }
      : { top: 0, bottom: 100, left: 0, right: 50 }) as DOMRect
    doc.createRange = () => {
      const range = document.createRange()
      const upright = it.style.transform === 'none'
      range.getClientRects = () => (upright ? lines : [{ top: 0, bottom: 100 }]).map(l => ({ ...l, left: 0, right: 10, width: 10, height: l.bottom - l.top })) as unknown as DOMRectList
      return range
    }
    renderHook(() => useIdmlOverset({ doc, format: 'idml' }))
    expect(box(doc).classList.contains(OVERSET_CLASS)).toBe(true)
    expect(it.style.transform).toBe('rotate(90deg)')
  })
})
