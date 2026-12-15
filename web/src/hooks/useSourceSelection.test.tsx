import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useEffect } from 'react'
import { act, render, screen } from '@testing-library/react'
import { SegmentText } from '../components/SegmentRow.shared'
import { SOURCE_SELECTION_HIGHLIGHT, useSourceSelection } from './useSourceSelection'

let read: () => string = () => ''
let clear: () => void = () => {}

// jsdom has no CSS Custom Highlight API: a registry and a set-like Highlight
// stand in, so the tests see which Range the hook paints.
class FakeHighlight extends Set<AbstractRange> {
  constructor(...ranges: AbstractRange[]) { super(ranges) }
}
let highlights: Map<string, FakeHighlight>

beforeEach(() => {
  highlights = new Map()
  vi.stubGlobal('CSS', { highlights })
  vi.stubGlobal('Highlight', FakeHighlight)
})
afterEach(() => { vi.unstubAllGlobals() })

/** The text of the range painted as the remembered source selection. */
function marked(): string[] {
  return [...(highlights.get(SOURCE_SELECTION_HIGHLIGHT) ?? [])].map(r => (r as Range).toString())
}

/** The open row's source, as SegmentText renders it, beside a translation.
 *  `diffAgainst` draws the source again, as a late TM match does. */
function Row({ text, richText, enabled = true, diffAgainst }: { text: string; richText?: string; enabled?: boolean; diffAgainst?: string }) {
  const { attach, getText, clear: clearSelection } = useSourceSelection(enabled)
  useEffect(() => { read = getText; clear = clearSelection })
  return (
    <div>
      <div data-testid="source" ref={attach}>
        <SegmentText text={text} richText={richText} diffAgainst={diffAgainst} />
      </div>
      <div data-testid="target">Übersetzung</div>
    </div>
  )
}

function textNode(root: HTMLElement, text: string): Node {
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT)
  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    if (n.textContent?.includes(text)) return n
  }
  throw new Error(`no text node with ${JSON.stringify(text)}`)
}

function select(startNode: Node, start: number, endNode: Node, end: number) {
  act(() => {
    document.getSelection()!.setBaseAndExtent(startNode, start, endNode, end)
    document.dispatchEvent(new Event('selectionchange'))
  })
}

describe('useSourceSelection', () => {
  it('reads the selection as plain source text, without tag chips', () => {
    render(<Row text="Click here now" richText={'Click <g id="1">here</g> now'} />)
    const source = screen.getByTestId('source')
    select(textNode(source, 'Click'), 0, textNode(source, 'now'), ' now'.length)
    expect(read()).toBe('Click here now')
  })

  it('keeps the source selection when the user selects in the translation', () => {
    render(<Row text="Reset your password now" />)
    const node = textNode(screen.getByTestId('source'), 'password')
    const at = 'Reset your '.length
    select(node, at, node, at + 'password'.length)
    const target = textNode(screen.getByTestId('target'), 'Übersetzung')
    select(target, 0, target, 4)
    expect(read()).toBe('password')
  })

  it('drops it when the user clicks elsewhere in the source', () => {
    render(<Row text="Reset your password now" />)
    const node = textNode(screen.getByTestId('source'), 'password')
    select(node, 0, node, 5)
    expect(read()).toBe('Reset')
    select(node, 2, node, 2)
    expect(read()).toBe('')
  })

  it('remembers nothing while the row is closed', () => {
    render(<Row text="Reset your password now" enabled={false} />)
    const node = textNode(screen.getByTestId('source'), 'password')
    select(node, 0, node, 5)
    expect(read()).toBe('')
  })

  it('marks the source selection while the user selects in the translation', () => {
    render(<Row text="Reset your password now" />)
    const node = textNode(screen.getByTestId('source'), 'password')
    const at = 'Reset your '.length
    select(node, at, node, at + 'password'.length)
    expect(marked()).toEqual(['password'])
    const target = textNode(screen.getByTestId('target'), 'Übersetzung')
    select(target, 0, target, 4)
    expect(marked()).toEqual(['password'])
  })

  it('removes the mark when the user clicks elsewhere in the source', () => {
    render(<Row text="Reset your password now" />)
    const node = textNode(screen.getByTestId('source'), 'password')
    select(node, 0, node, 5)
    expect(marked()).toEqual(['Reset'])
    select(node, 2, node, 2)
    expect(highlights.has(SOURCE_SELECTION_HIGHLIGHT)).toBe(false)
  })

  it('removes the mark and the text when cleared, as the quick-add dialog does on close', () => {
    render(<Row text="Reset your password now" />)
    const node = textNode(screen.getByTestId('source'), 'password')
    select(node, 0, node, 5)
    act(() => clear())
    expect(highlights.has(SOURCE_SELECTION_HIGHLIGHT)).toBe(false)
    expect(read()).toBe('')
  })

  it('removes the mark when the row closes', () => {
    const { rerender } = render(<Row text="Reset your password now" />)
    const node = textNode(screen.getByTestId('source'), 'password')
    select(node, 0, node, 5)
    expect(marked()).toEqual(['Reset'])
    rerender(<Row text="Reset your password now" enabled={false} />)
    expect(highlights.has(SOURCE_SELECTION_HIGHLIGHT)).toBe(false)
  })

  it('still remembers the text where the browser has no highlight API', () => {
    vi.stubGlobal('CSS', {})
    render(<Row text="Reset your password now" />)
    const node = textNode(screen.getByTestId('source'), 'password')
    select(node, 0, node, 5)
    expect(read()).toBe('Reset')
    act(() => clear())
    expect(read()).toBe('')
  })

  // A late answer (the TM match, the glossary terms) draws the source again,
  // which replaces the text nodes under the selection and the mark.
  it('keeps the selection and its mark when the source is drawn again under them', async () => {
    const text = 'Order 12 boxes before Friday.'
    const { rerender } = render(<Row text={text} />)
    const node = textNode(screen.getByTestId('source'), 'boxes')
    const at = text.indexOf('boxes')
    select(node, at, node, at + 'boxes'.length)
    await act(async () => { rerender(<Row text={text} diffAgainst="Order 12 boxes before Monday." />) })
    expect(textNode(screen.getByTestId('source'), 'boxes')).not.toBe(node)
    expect(document.getSelection()!.toString()).toBe('boxes')
    expect(marked()).toEqual(['boxes'])
    // Firefox sends selectionchange after the redraw; Chrome does not.
    act(() => { document.dispatchEvent(new Event('selectionchange')) })
    expect(read()).toBe('boxes')
  })

  it('remembers a word selected in the source while the row was still opening', async () => {
    const text = 'Order 12 boxes before Friday.'
    const { rerender } = render(<Row text={text} enabled={false} />)
    const node = textNode(screen.getByTestId('source'), 'boxes')
    const at = text.indexOf('boxes')
    select(node, at, node, at + 'boxes'.length)
    rerender(<Row text={text} />)
    expect(read()).toBe('boxes')
    await act(async () => { rerender(<Row text={text} diffAgainst="Order 12 boxes before Monday." />) })
    expect(document.getSelection()!.toString()).toBe('boxes')
  })

  // An open row that can be split has a contentEditable source, and a script
  // selection inside an editable element moves focus there. jsdom focuses
  // only what has a tabindex.
  function makeEditable(source: HTMLElement) {
    source.setAttribute('contenteditable', 'true')
    source.tabIndex = -1
  }

  it('puts the selection back in an editable source that has focus', async () => {
    const text = 'Order 12 boxes before Friday.'
    const { rerender } = render(<Row text={text} />)
    const source = screen.getByTestId('source')
    makeEditable(source)
    source.focus()
    const at = text.indexOf('boxes')
    select(textNode(source, 'boxes'), at, textNode(source, 'boxes'), at + 'boxes'.length)
    await act(async () => { rerender(<Row text={text} diffAgainst="Order 12 boxes before Monday." />) })
    expect(document.getSelection()!.toString()).toBe('boxes')
  })

  it('drops the text and the mark when the user clicks elsewhere in an editable source', () => {
    render(<Row text="Reset your password now" />)
    const source = screen.getByTestId('source')
    makeEditable(source)
    source.focus()
    const node = textNode(source, 'password')
    select(node, 0, node, 5)
    expect(read()).toBe('Reset')
    select(node, 2, node, 2)
    expect(read()).toBe('')
    expect(highlights.has(SOURCE_SELECTION_HIGHLIGHT)).toBe(false)
  })

  it('keeps the text and the mark, but not the selection, in an editable source while focus is elsewhere', async () => {
    const text = 'Order 12 boxes before Friday.'
    const { rerender } = render(<><Row text={text} /><button>Concordance</button></>)
    const source = screen.getByTestId('source')
    makeEditable(source)
    // Focus first: jsdom moves the selection onto what gets focus.
    screen.getByRole('button').focus()
    const at = text.indexOf('boxes')
    select(textNode(source, 'boxes'), at, textNode(source, 'boxes'), at + 'boxes'.length)
    await act(async () => { rerender(<><Row text={text} diffAgainst="Order 12 boxes before Monday." /><button>Concordance</button></>) })
    expect(document.getSelection()!.toString()).toBe('')
    expect(marked()).toEqual(['boxes'])
    // Firefox sends selectionchange for the collapse.
    act(() => { document.dispatchEvent(new Event('selectionchange')) })
    expect(read()).toBe('boxes')
    expect(marked()).toEqual(['boxes'])
  })

  it('leaves a selection the user moved into the translation there when the source is drawn again', async () => {
    const text = 'Order 12 boxes before Friday.'
    const { rerender } = render(<Row text={text} />)
    const node = textNode(screen.getByTestId('source'), 'boxes')
    const at = text.indexOf('boxes')
    select(node, at, node, at + 'boxes'.length)
    const target = textNode(screen.getByTestId('target'), 'Übersetzung')
    select(target, 0, target, 4)
    await act(async () => { rerender(<Row text={text} diffAgainst="Order 12 boxes before Monday." />) })
    expect(document.getSelection()!.toString()).toBe('Über')
    expect(marked()).toEqual(['boxes'])
    expect(read()).toBe('boxes')
  })
})
