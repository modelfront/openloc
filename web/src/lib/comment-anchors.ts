import type { SegmentComment } from '@/api'

/**
 * The words of a segment a comment thread points at. Offsets are UTF-16
 * indexes into the side's plain text, inline tags counting as nothing — the
 * editor's own count (lib/pm-offset.ts, lib/source-caret.ts). Mirrors
 * `comments.Anchor` in Go.
 */
export interface CommentAnchor {
  side: 'source' | 'target'
  start: number
  end: number
  quote: string
}

/** What the comments panel asks of the open segment: the words selected in
 *  it, and to mark a thread's words while the thread is pointed at. */
export interface CommentAnchorActions {
  get: () => CommentAnchor | null
  show: (at: Omit<CommentAnchor, 'quote'> | null) => void
}

/** The open segment's plain source and translation, where anchors are found. */
export interface AnchorText {
  source: string
  target: string
}

/** How a side reads in a sentence: "On the source", "On the translation". */
export function anchorSideLabel(side: CommentAnchor['side']): string {
  return side === 'source' ? 'source' : 'translation'
}

/** The anchor a thread's first comment carries, or null. */
export function commentAnchor(c: SegmentComment): CommentAnchor | null {
  if (!c.anchor_side || c.anchor_start == null || c.anchor_end == null || !c.anchor_quote) return null
  return { side: c.anchor_side, start: c.anchor_start, end: c.anchor_end, quote: c.anchor_quote }
}

/**
 * Where the anchored words are in `text` now: at their old place when they
 * are still there, else the copy nearest to it, else null (the words were
 * edited away). The text may have changed since the comment was written.
 */
export function locateAnchor(text: string, a: CommentAnchor): { start: number; end: number } | null {
  if (text.slice(a.start, a.end) === a.quote) return { start: a.start, end: a.end }
  let best = -1
  for (let i = text.indexOf(a.quote); i !== -1; i = text.indexOf(a.quote, i + 1)) {
    if (best === -1 || Math.abs(i - a.start) < Math.abs(best - a.start)) best = i
  }
  return best === -1 ? null : { start: best, end: best + a.quote.length }
}

/** The anchor for a selection of [start, end) in `text`, trimmed of the
 *  spaces around it; null when nothing but spaces is selected. */
export function anchorFromSelection(side: CommentAnchor['side'], text: string, start: number, end: number): CommentAnchor | null {
  let s = Math.max(0, Math.min(start, end))
  let e = Math.min(text.length, Math.max(start, end))
  while (s < e && /\s/.test(text[s])) s++
  while (e > s && /\s/.test(text[e - 1])) e--
  return s < e ? { side, start: s, end: e, quote: text.slice(s, e) } : null
}
