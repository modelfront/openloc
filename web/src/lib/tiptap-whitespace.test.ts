import { describe, it, expect, afterEach } from 'vitest'
import { Editor } from '@tiptap/core'
import StarterKit from '@tiptap/starter-kit'
import { WhitespaceMarkers, toggleWhitespace } from './tiptap-whitespace'
import { WS_MARKERS } from './whitespace-markers'
import { DATA_TOOLTIP } from '@/components/ui/data-tooltip-layer'

let editor: Editor

function mount(text: string, enabled = true) {
  editor = new Editor({
    element: document.createElement('div'),
    extensions: [StarterKit, WhitespaceMarkers.configure({ enabled })],
    content: { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text }] }] },
  })
  return editor
}

afterEach(() => editor?.destroy())

// The open editor marks each hidden character as a closed row does: the
// same class and the same name, from the one shared list.
describe('WhitespaceMarkers in the open editor', () => {
  it('marks every character of the shared list with its class and name', () => {
    const chars = Object.keys(WS_MARKERS)
    mount(chars.map(ch => `a${ch}b`).join(''))
    for (const ch of chars) {
      const { cls, name } = WS_MARKERS[ch]
      const mark = editor.view.dom.querySelector(`[${DATA_TOOLTIP}="${name}"]`)
      expect(mark, name).not.toBeNull()
      expect(mark!.className, name).toBe(cls)
      expect(mark!.textContent, name).toBe(ch)
    }
  })

  it('keeps the characters in the text and marks nothing while ¶ is off', () => {
    mount('a‏b⁠c', false)
    expect(editor.view.dom.querySelector(`[${DATA_TOOLTIP}]`)).toBeNull()
    toggleWhitespace(editor, true)
    expect(editor.view.dom.querySelector(`[${DATA_TOOLTIP}="Right-to-left mark"]`)).not.toBeNull()
    expect(editor.getText()).toBe('a‏b⁠c')
  })
})
