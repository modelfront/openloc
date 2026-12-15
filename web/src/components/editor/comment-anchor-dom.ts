import type { EditorView } from '@tiptap/pm/view'
import { plainOffsetToPm } from '@/lib/pm-offset'
import { sourcePointAt } from '@/lib/source-caret'

/** The CSS highlight (`::highlight(...)` in index.css) that shows the words a
 *  comment thread points at, while the thread is hovered or focused. */
export const COMMENT_ANCHOR_HIGHLIGHT = 'comment-anchor'

/**
 * Marks `range` as the words a comment is about, or clears the mark. A CSS
 * highlight leaves the DOM alone, so the editor and the rendered source never
 * see it. Where the browser has no CSS Custom Highlight API nothing is marked.
 */
export function markCommentAnchor(range: Range | null) {
  if (typeof CSS === 'undefined' || !CSS.highlights || typeof Highlight === 'undefined') return
  if (range) CSS.highlights.set(COMMENT_ANCHOR_HIGHLIGHT, new Highlight(range))
  else CSS.highlights.delete(COMMENT_ANCHOR_HIGHLIGHT)
}

/** The DOM range of [start, end) in the plain source rendered in `box`. */
export function sourceDomRange(box: HTMLElement, start: number, end: number): Range | null {
  const a = sourcePointAt(box, start)
  const b = sourcePointAt(box, end)
  if (!a || !b) return null
  const range = document.createRange()
  range.setStart(a.node, a.offset)
  range.setEnd(b.node, b.offset)
  return range
}

/** The DOM range of [start, end) in the editor's plain text. */
export function targetDomRange(view: EditorView, start: number, end: number): Range | null {
  const doc = view.state.doc
  const a = view.domAtPos(plainOffsetToPm(doc, start))
  const b = view.domAtPos(plainOffsetToPm(doc, end))
  const range = document.createRange()
  try {
    range.setStart(a.node, a.offset)
    range.setEnd(b.node, b.offset)
  } catch {
    return null
  }
  return range
}
