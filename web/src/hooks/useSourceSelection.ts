import { useCallback, useEffect, useRef } from 'react'
import { sourceDomRange } from '../components/editor/comment-anchor-dom'
import { inUnfocusedEditable, plainTextOf, sourceOffsetAt } from '../lib/source-caret'

/** The CSS highlight (`::highlight(...)` in index.css) that marks the
 *  remembered source selection. */
export const SOURCE_SELECTION_HIGHLIGHT = 'term-source-selection'

/** The browser's highlight registry, or null where the CSS Custom Highlight
 *  API is missing: there the selection is remembered but not marked. */
function highlightRegistry(): HighlightRegistry | null {
  return typeof CSS !== 'undefined' && CSS.highlights && typeof Highlight !== 'undefined' ? CSS.highlights : null
}

/**
 * Remembers the text the user last selected in the active row's source, as
 * plain source text (lib/source-caret.ts), for the term quick-add. The text
 * stays when the selection moves out of the source — into the translation, or
 * onto a button — and is dropped when the user clicks elsewhere in the source,
 * the row closes, or `clear` runs. While remembered, the range is painted with
 * a CSS highlight, which leaves the source's DOM untouched, so the user still
 * sees which words the quick-add will use. `attach` goes on the element that
 * renders the source; `fieldRef` reads it.
 *
 * The source is drawn again when a late answer lands (the TM match it is
 * diffed against, the glossary terms it underlines). That replaces the text
 * nodes under the selection and the mark, and the browser collapses both,
 * mostly without a `selectionchange`. After each redraw the remembered range
 * is put back: the mark always, the selection only while it is still in the
 * source and never by moving focus. A collapse the redraw leaves in an
 * editable source without focus is not a click, so the text stays.
 */
export function useSourceSelection(enabled: boolean) {
  const fieldRef = useRef<HTMLElement | null>(null)
  const textRef = useRef('')
  const rangeRef = useRef<{ start: number; end: number } | null>(null)
  const markRef = useRef<Highlight | null>(null)

  const attach = useCallback((el: HTMLElement | null) => {
    fieldRef.current = el
    if (!el || !enabled) return
    const observer = new MutationObserver(() => {
      const kept = rangeRef.current
      const range = kept && sourceDomRange(el, kept.start, kept.end)
      if (!kept || !range) return
      const registry = highlightRegistry()
      if (registry && markRef.current && registry.get(SOURCE_SELECTION_HIGHLIGHT) === markRef.current) {
        markRef.current = new Highlight(range.cloneRange())
        registry.set(SOURCE_SELECTION_HIGHLIGHT, markRef.current)
      }
      const sel = document.getSelection()
      if (!sel || sel.rangeCount === 0) return
      // Putting it back would move focus into the source.
      if (inUnfocusedEditable(el)) return
      const live = sel.getRangeAt(0)
      if (!el.contains(live.startContainer) || !el.contains(live.endContainer)) return
      if (sourceOffsetAt(el, live.startContainer, live.startOffset) === kept.start
        && sourceOffsetAt(el, live.endContainer, live.endOffset) === kept.end) return
      sel.removeAllRanges()
      sel.addRange(range)
    })
    observer.observe(el, { childList: true, characterData: true, subtree: true })
    return () => {
      observer.disconnect()
      if (fieldRef.current === el) fieldRef.current = null
    }
  }, [enabled])

  const clear = useCallback(() => {
    textRef.current = ''
    rangeRef.current = null
    const registry = highlightRegistry()
    // Delete only our own mark: the next row may already have set its own.
    if (registry && markRef.current && registry.get(SOURCE_SELECTION_HIGHLIGHT) === markRef.current) {
      registry.delete(SOURCE_SELECTION_HIGHLIGHT)
    }
    markRef.current = null
  }, [])

  useEffect(() => {
    clear()
    if (!enabled) return
    const onSelectionChange = () => {
      const field = fieldRef.current
      const sel = document.getSelection()
      if (!field || !sel || sel.rangeCount === 0) return
      const range = sel.getRangeAt(0)
      if (!field.contains(range.startContainer) || !field.contains(range.endContainer)) return
      if (sel.isCollapsed && inUnfocusedEditable(field)) return
      const text = sel.isCollapsed ? '' : plainTextOf(range.cloneContents()).trim()
      if (!text) { clear(); return }
      textRef.current = text
      const start = sourceOffsetAt(field, range.startContainer, range.startOffset)
      const end = sourceOffsetAt(field, range.endContainer, range.endOffset)
      rangeRef.current = start !== null && end !== null ? { start, end } : null
      const registry = highlightRegistry()
      if (!registry) return
      // The live range follows the selection; the mark keeps a copy.
      markRef.current = new Highlight(range.cloneRange())
      registry.set(SOURCE_SELECTION_HIGHLIGHT, markRef.current)
    }
    document.addEventListener('selectionchange', onSelectionChange)
    // A word double-clicked while the row was still opening is selected already.
    onSelectionChange()
    return () => {
      document.removeEventListener('selectionchange', onSelectionChange)
      clear()
    }
  }, [enabled, clear])

  const getText = useCallback(() => textRef.current, [])
  /** The remembered selection as offsets into the source's plain text
   *  (`plainTextOf` the field), with that text; null when none. */
  const getRange = useCallback(() => {
    const field = fieldRef.current
    return field && rangeRef.current ? { ...rangeRef.current, text: plainTextOf(field) } : null
  }, [])
  return { fieldRef, attach, getText, getRange, clear }
}
