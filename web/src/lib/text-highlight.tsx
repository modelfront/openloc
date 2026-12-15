import type { ReactNode } from 'react'
import { highlightRegex, type HighlightTerm } from './regex'

/** The tint on its own, so a selector can key on the colour without depending
 *  on the padding and radius around it. */
export const HIGHLIGHT_TINT = 'bg-yellow-300'

/**
 * The strong yellow "look here" run: a Find / Concordance search hit, and the
 * part of a fuzzy TM hit that differs from the segment (lib/tm-diff.ts). One
 * constant so the shade is decided once, in both light and dark mode. Lists
 * where many rows hit at once use the quiet SEARCH_HIT_CLASS below instead.
 *
 * The padding is cancelled by an equal negative margin: the tint reaches past
 * the glyphs it covers — a run one character wide is unreadable flush to its
 * edges — while the text around it stays where it was. Plain `px-*` pushes the
 * rest of the sentence along, and a run can start mid-word.
 */
export const HIGHLIGHT_CLASS = `${HIGHLIGHT_TINT} dark:bg-yellow-700 px-0.5 -mx-0.5 rounded`

/**
 * A Find / Concordance search hit: the strong run with dark text in both
 * modes. A hit is a <mark> on plain text and a <span> over tag chips or beside
 * other decorations; the text colour is set here so the two look the same.
 */
export const FIND_HIT_CLASS = `${HIGHLIGHT_CLASS} text-black`

/**
 * The quiet version for a list where many rows hit at once (TM browser
 * search): the same yellow at low strength, so the hits are easy to find
 * without the whole table shouting. No padding — runs sit inside table text.
 */
export const SEARCH_HIT_TINT = 'bg-yellow-200/60'
export const SEARCH_HIT_CLASS = `${SEARCH_HIT_TINT} dark:bg-yellow-400/25 rounded-sm`

/**
 * Wraps the matches of `term` in <mark> tags with yellow background: plain
 * text matches anywhere, any case; a RegExp matches as written. Returns the
 * original string if there is nothing to mark.
 *
 * Used by: ConcordanceModal (search result highlighting),
 *          SegmentRow (Find & Replace inline highlighting).
 *
 * SAFETY: this is a RENDER-TIME decoration only. The <mark> tags exist
 * in React's virtual DOM, never in stored data. When the term clears,
 * the next render produces clean text with zero leftover marks.
 */
export function highlightText(text: string, term: HighlightTerm): ReactNode {
  const regex = highlightRegex(term)
  if (!regex) return text
  const parts: ReactNode[] = []
  let last = 0
  for (const m of text.matchAll(regex)) {
    if (m[0] === '') continue
    if (m.index > last) parts.push(text.slice(last, m.index))
    parts.push(<mark key={m.index} className={FIND_HIT_CLASS}>{m[0]}</mark>)
    last = m.index + m[0].length
  }
  if (parts.length === 0) return text
  if (last < text.length) parts.push(text.slice(last))
  return parts
}
