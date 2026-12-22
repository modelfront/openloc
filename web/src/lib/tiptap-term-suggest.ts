import { Extension } from '@tiptap/core'
import { Plugin, PluginKey, type EditorState } from '@tiptap/pm/state'
import type { EditorView } from '@tiptap/pm/view'
import { findTermSuggestions, type TermCandidate, type TermSuggestOption } from './term-suggest'

/** The open suggestion: the options for the text before the caret at `pos`. */
export interface TermSuggestion {
  pos: number
  options: TermSuggestOption[]
  /** The highlighted option, which Tab and Enter accept. */
  index: number
}

export interface TermSuggestController {
  extension: Extension
  /** Replaces the typed part with option `index` of the open suggestion. */
  accept: (index: number) => void
  close: () => void
  /** Viewport rectangle where the open suggestion's typed part starts. */
  anchorRect: () => DOMRect | null
}

// Leaf nodes (tag chips, line breaks) are one position each in ProseMirror and
// read as this one character, so offsets in the text match positions.
const LEAF = '\ufffc'

/**
 * Glossary type-ahead for the segment editor. Typed text, or the end of an IME
 * composition, opens a suggestion when the word before the caret starts one
 * of the row's target terms; more typing, Backspace or Delete refreshes it,
 * and anything else (a caret move, a paste, an undo, an insert from F8 or the
 * sidebar) closes it, as does composing. Tab and Enter
 * accept the highlighted option, ↑/↓ move between several, Escape closes it;
 * with no suggestion open those keys keep their editor meaning. Nothing is
 * inserted without a key press or a click.
 *
 * `getCandidates` is read on every keystroke, so turning the feature off (an
 * empty list) applies to the open editor at once.
 */
export function createTermSuggest(opts: {
  getCandidates: () => readonly TermCandidate[]
  readOnly: () => boolean
  onChange: (s: TermSuggestion | null) => void
  /** A suggestion was accepted: a term went into the text. */
  onAccept?: () => void
}): TermSuggestController {
  let view: EditorView | null = null
  let current: TermSuggestion | null = null
  // What the next update's change came from: typed text, or Backspace/Delete.
  let typed = false
  let deleted = false

  const set = (s: TermSuggestion | null) => {
    if (s === current) return
    current = s
    opts.onChange(s)
  }

  const compute = (state: EditorState): TermSuggestion | null => {
    const candidates = opts.getCandidates()
    const sel = state.selection
    if (candidates.length === 0 || opts.readOnly() || !sel.empty) return null
    const $pos = sel.$from
    if (!$pos.parent.isTextblock) return null
    const longest = Math.max(...candidates.map(c => c.target.length))
    const before = $pos.parent.textBetween(Math.max(0, $pos.parentOffset - longest), $pos.parentOffset, '\n', LEAF)
    const after = $pos.parent.textBetween($pos.parentOffset, Math.min($pos.parent.content.size, $pos.parentOffset + longest), '\n', LEAF)
    const options = findTermSuggestions(before, after, candidates)
    return options.length > 0 ? { pos: $pos.pos, options, index: 0 } : null
  }

  const accept = (index: number) => {
    const s = current
    const v = view
    const option = s?.options[index]
    if (!s || !v || !option) return
    set(null)
    v.dispatch(v.state.tr.insertText(option.insert, s.pos - option.length, s.pos).scrollIntoView())
    v.focus()
    opts.onAccept?.()
  }

  const move = (step: number) => {
    if (!current) return
    const n = current.options.length
    set({ ...current, index: (current.index + step + n) % n })
  }

  const extension = Extension.create({
    name: 'termSuggest',
    // Ahead of the segment keymap, so an open suggestion takes Tab, Enter,
    // Escape and the arrows before they move to another segment.
    priority: 1000,
    addProseMirrorPlugins() {
      return [new Plugin({
        key: new PluginKey('termSuggest'),
        props: {
          handleTextInput: () => {
            typed = true
            return false
          },
          handleKeyDown: (_v, event) => {
            deleted = event.key === 'Backspace' || event.key === 'Delete'
            return false
          },
          handleDOMEvents: {
            // ProseMirror may apply the last of an IME's text after
            // compositionend without a typed change of its own, so look once
            // its handler and flush have run.
            compositionend: v => {
              setTimeout(() => { if (view === v && !v.composing) set(compute(v.state)) }, 0)
              return false
            },
          },
        },
        view: v => {
          view = v
          return {
            update: (v, prev) => {
              if (!v.state.doc.eq(prev.doc)) {
                // The flags belong to this change. They outlive updates that
                // change nothing: a keymap command dispatches one before the
                // browser deletes the character.
                const refresh = typed || (deleted && current !== null)
                typed = false
                deleted = false
                set(refresh && !v.composing ? compute(v.state) : null)
              } else if (v.composing || !v.state.selection.eq(prev.selection)) {
                set(null)
              }
            },
            // Another editor may have taken the extension over already
            // (StrictMode, or TipTap re-creating the editor): leave it be.
            destroy: () => {
              if (view !== v) return
              view = null
              set(null)
            },
          }
        },
      })]
    },
    addKeyboardShortcuts() {
      const acceptCurrent = () => {
        if (!current) return false
        accept(current.index)
        return true
      }
      const step = (n: number) => () => {
        if (!current || current.options.length < 2) return false
        move(n)
        return true
      }
      return {
        Tab: acceptCurrent,
        Enter: acceptCurrent,
        Escape: () => {
          if (!current) return false
          set(null)
          return true
        },
        ArrowDown: step(1),
        ArrowUp: step(-1),
      }
    },
  })

  return {
    extension,
    accept,
    close: () => set(null),
    anchorRect: () => {
      const s = current
      if (!s || !view) return null
      const c = view.coordsAtPos(s.pos - s.options[s.index].length)
      return new DOMRect(c.left, c.top, 0, c.bottom - c.top)
    },
  }
}
