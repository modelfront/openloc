import { describe, it, expect, afterEach } from 'vitest'
import { Editor, Extension } from '@tiptap/core'
import StarterKit from '@tiptap/starter-kit'
import { XliffTag } from './tiptap-xliff-tag'
import { richTextToTipTapContent } from './xliff-tiptap'
import { createTermSuggest, type TermSuggestion, type TermSuggestController } from './tiptap-term-suggest'
import type { TermCandidate } from './term-suggest'

let editor: Editor
let suggest: TermSuggestController
let open: TermSuggestion | null
let candidates: TermCandidate[]
let readOnly: boolean
/** What the editor's own keys did: the segment keymap the suggestion sits in front of. */
let segmentKeys: string[]
/** How many suggestions were accepted (onAccept). */
let accepted: number

function mount(content: string | object = '<p></p>') {
  open = null
  segmentKeys = []
  readOnly = false
  accepted = 0
  candidates = [{ target: 'Kundenkonto', source: 'customer account' }, { target: 'Kundendienst', source: 'customer service' }]
  suggest = createTermSuggest({ getCandidates: () => candidates, readOnly: () => readOnly, onChange: s => { open = s }, onAccept: () => { accepted++ } })
  const segmentKeymap = Extension.create({
    name: 'segmentKeymapStub',
    addKeyboardShortcuts() {
      const record = (k: string) => () => { segmentKeys.push(k); return true }
      return { Tab: record('Tab'), Enter: record('Enter'), Escape: record('Escape'), ArrowDown: record('ArrowDown') }
    },
  })
  editor = new Editor({
    element: document.createElement('div'),
    extensions: [StarterKit, XliffTag, segmentKeymap, suggest.extension],
    content,
  })
  editor.commands.focus('end')
}

/** Types like a user: the text-input handlers see each character first. */
function type(text: string) {
  const v = editor.view
  for (const ch of text) {
    const { from, to } = v.state.selection
    const deflt = () => v.state.tr.insertText(ch, from, to)
    if (!v.someProp('handleTextInput', f => f(v, from, to, ch, deflt))) v.dispatch(deflt())
  }
}

function press(key: string) {
  const v = editor.view
  const event = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true })
  const handled = v.someProp('handleKeyDown', f => f(v, event))
  // A browser deletes a plain character itself; ProseMirror reads the change.
  if (!handled && key === 'Backspace') {
    const { from } = v.state.selection
    v.dispatch(v.state.tr.delete(from - 1, from))
  }
}

const options = () => open?.options.map(o => o.insert) ?? []

afterEach(() => editor?.destroy())

describe('term suggestions in the editor', () => {
  it('opens on typed letters that start a term, and Tab replaces them with the term', () => {
    mount()
    type('Ihr Kund')
    expect(options()).toEqual(['Kundenkonto', 'Kundendienst'])
    press('Tab')
    expect(editor.getText()).toBe('Ihr Kundenkonto')
    expect(open).toBeNull()
    expect(segmentKeys).toEqual([])
    // The caret sits after the term, so typing goes on from there.
    type(' ist')
    expect(editor.getText()).toBe('Ihr Kundenkonto ist')
  })

  it('accepts the option picked with the arrow keys, on Enter', () => {
    mount()
    type('Kun')
    press('ArrowDown')
    expect(open?.index).toBe(1)
    press('Enter')
    expect(editor.getText()).toBe('Kundendienst')
    expect(segmentKeys).toEqual([])
  })

  it('says when a term was accepted, and not for typing or closing', () => {
    mount()
    type('Kun')
    press('Escape')
    expect(accepted).toBe(0)
    type('d')
    press('Tab')
    expect(accepted).toBe(1)
  })

  it('Escape closes it without inserting, and leaves Escape to the editor after', () => {
    mount()
    type('Kun')
    press('Escape')
    expect(open).toBeNull()
    expect(editor.getText()).toBe('Kun')
    expect(segmentKeys).toEqual([])
    press('Escape')
    expect(segmentKeys).toEqual(['Escape'])
  })

  it('leaves Tab and Enter to the editor while nothing is suggested', () => {
    mount()
    type('Ihr Konto')
    expect(open).toBeNull()
    press('Tab')
    press('Enter')
    expect(segmentKeys).toEqual(['Tab', 'Enter'])
    expect(editor.getText()).toBe('Ihr Konto')
  })

  it('narrows as more is typed and closes when nothing matches', () => {
    mount()
    type('Kunde')
    expect(options()).toHaveLength(2)
    type('nk')
    expect(options()).toEqual(['Kundenkonto'])
    type('x')
    expect(open).toBeNull()
  })

  it('opens only on typing: an insert that ends on a term prefix suggests nothing', () => {
    mount()
    editor.commands.insertContent('Ihr Kund')
    expect(open).toBeNull()
  })

  it('closes an open suggestion on an insert, even one that ends on a term prefix', () => {
    mount()
    type('Kun')
    expect(open).not.toBeNull()
    // F8, a sidebar click and Ctrl+1..5 insert this way.
    editor.commands.insertContent('de')
    expect(editor.getText()).toBe('Kunde')
    expect(open).toBeNull()
    press('Tab')
    expect(segmentKeys).toEqual(['Tab'])
  })

  it('refreshes an open suggestion on Backspace, and Backspace alone never opens one', () => {
    mount()
    type('Kundenk')
    expect(options()).toEqual(['Kundenkonto'])
    press('Backspace')
    expect(editor.getText()).toBe('Kunden')
    expect(options()).toEqual(['Kundenkonto', 'Kundendienst'])
    press('Escape')
    press('Backspace')
    expect(editor.getText()).toBe('Kunde')
    expect(open).toBeNull()
  })

  it('closes while an IME composes, and looks again once the composition ends', async () => {
    mount()
    let composing = false
    Object.defineProperty(editor.view, 'composing', { get: () => composing, configurable: true })
    type('Kun')
    expect(open).not.toBeNull()
    composing = true
    type('d')
    expect(open).toBeNull()
    composing = false
    editor.view.dom.dispatchEvent(new CompositionEvent('compositionend', { bubbles: true }))
    expect(open).toBeNull()
    await new Promise(resolve => setTimeout(resolve, 0))
    expect(options()).toEqual(['Kundenkonto', 'Kundendienst'])
  })

  it('offers nothing when the rest of the term already follows the caret', () => {
    // JSON keeps the leading space that HTML parsing would drop.
    mount({ type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: ' account' }] }] })
    candidates = [{ target: 'customer account', source: 'Kundenkonto' }]
    editor.commands.setTextSelection(1)
    type('custom')
    expect(open).not.toBeNull()
    type('er')
    expect(editor.getText()).toBe('customer account')
    expect(open).toBeNull()
  })

  it('closes when the caret moves away', () => {
    mount()
    type('Kun')
    editor.commands.setTextSelection(1)
    expect(open).toBeNull()
  })

  it('follows the candidates live: an empty list (the setting off) suggests nothing', () => {
    mount()
    candidates = []
    type('Kun')
    expect(open).toBeNull()
  })

  it('suggests nothing in a read-only editor', () => {
    mount()
    readOnly = true
    type('Kun')
    expect(open).toBeNull()
  })

  it('keeps working in a new editor after an older one with the same extension is destroyed', () => {
    // React StrictMode, and TipTap when it re-creates an editor, build a
    // second editor before the first is destroyed.
    mount()
    const first = editor
    editor = new Editor({ element: document.createElement('div'), extensions: [StarterKit, suggest.extension], content: '<p></p>' })
    first.destroy()
    editor.commands.focus('end')
    type('Kun')
    expect(options()).toEqual(['Kundenkonto', 'Kundendienst'])
    expect(suggest.anchorRect()).not.toBeNull()
    press('Tab')
    expect(editor.getText()).toBe('Kundenkonto')
  })

  it('completes a word typed right after a tag, keeping the tag', () => {
    mount(richTextToTipTapContent('Ihr <ph id="1"/>'))
    type('Kun')
    expect(options()).toEqual(['Kundenkonto', 'Kundendienst'])
    press('Tab')
    expect(editor.getText()).toBe('Ihr Kundenkonto')
    expect(editor.state.doc.firstChild!.childCount).toBe(3)
  })
})
