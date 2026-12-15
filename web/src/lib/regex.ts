/** Escapes every RegExp metacharacter, so `s` matches itself literally. */
export const escapeRegExp = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

/** What a Find / Concordance highlight marks: plain text (anywhere, any case)
 *  or a ready pattern such as `wholeWordRegex`. */
export type HighlightTerm = string | RegExp

/** A global RegExp for a highlight term, or null when there is nothing to mark. */
export function highlightRegex(term: HighlightTerm | null | undefined): RegExp | null {
  if (term == null) return null
  if (term instanceof RegExp) return term.global ? term : new RegExp(term.source, `${term.flags}g`)
  return term.trim() ? new RegExp(escapeRegExp(term), 'gi') : null
}

/**
 * Matches `term` as a word of its own, any case: no letter, digit or
 * underscore right before or after it. The same rule as the server's
 * whole-word concordance search (translationmemory.WholeWordPattern), so the
 * highlight marks exactly the hits that made a row match.
 */
export function wholeWordRegex(term: string): RegExp | null {
  if (!term.trim()) return null
  return new RegExp(wholeWordSource(escapeRegExp(term)), 'giu')
}

/** Wraps the RegExp source `source` (one atom or group) so it matches only as
 *  a word of its own, by the rule `wholeWordRegex` describes. Needs the `u` flag. */
export const wholeWordSource = (source: string) => `(?<![\\p{L}\\p{N}_])${source}(?![\\p{L}\\p{N}_])`
