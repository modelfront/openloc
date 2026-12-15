// term-match — client-side terminology matching for the CAT editor's live
// source-term underlines, the Terminology panel's ✓ and F8.
//
// The client twin of the Go matcher in internal/qa/checker.go (terminology and
// forbidden-term checks): the editor needs an instant green/red signal as the
// user types, before the debounced server QA round-trips. Both sides count
// with the same word rule (lib/word-boundary.ts, internal/wordseg), pinned by
// internal/wordseg/testdata/boundaries.json.
//
// Semantics, identical to the Go side:
//   - case-folded (lowercase + NFKC, marks kept), whole-word, non-overlapping
//     occurrence count; next to letters of scripts written without spaces a
//     dictionary segmenter decides where words end
//   - a term is "satisfied" when the target contains at least as many
//     occurrences of the target term as the source has of the source term
//
// Until the segmenter has loaded, a count that depends on it is unknown (null)
// and the state 'pending': the editor shows no state for such a term.

import { countWholeWords, isWordChar } from './word-boundary'

export { isWordChar }

/**
 * countWordOccurrences counts the case-folded, whole-word, non-overlapping
 * occurrences of `needle` within `haystack`; null while that depends on the
 * word segmenter and it is not loaded.
 */
export function countWordOccurrences(haystack: string, needle: string): number | null {
  return countWholeWords(haystack, needle)
}

/**
 * Correctness of an approved term in a given source/target pair, mirroring the
 * Go CheckTerminology rule:
 *   - "absent": the source term does not occur as a whole word in the source —
 *     nothing to enforce (the DB pre-filter uses a loose substring ILIKE).
 *   - "satisfied": target occurrences >= source occurrences.
 *   - "missing": target has fewer occurrences than the source.
 *   - "pending": the answer needs the word segmenter, which is not loaded yet.
 */
export type TermMatchState = 'satisfied' | 'missing' | 'absent' | 'pending'

export function termMatchState(source: string, target: string, sourceTerm: string, targetTerm: string): TermMatchState {
  return conceptMatchState(source, target, [sourceTerm], [targetTerm])
}

/**
 * conceptMatchState is the concept-level correctness signal, mirroring the Go
 * CheckTerminology OR-within-concept rule (internal/qa/checker.go): a concept's
 * approved target synonyms are ALTERNATIVES, so it's satisfied when the target
 * contains enough of ANY of them combined. One approved synonym used must NOT
 * paint the others red.
 *   - srcN = MAX occurrences over the source synonyms; 'absent' when the source
 *     doesn't occur (nothing to enforce).
 *   - tgtN = SUM of occurrences over the approved target synonyms.
 *   - 'satisfied' when tgtN >= srcN, else 'missing'.
 * An unknown count makes the state 'pending', unless the synonyms already
 * counted reach srcN: unknown counts only add to the sum.
 */
export function conceptMatchState(source: string, target: string, sourceTerms: string[], approvedTargets: string[]): TermMatchState {
  let srcN = 0
  for (const st of sourceTerms) {
    const n = countWordOccurrences(source, st)
    if (n === null) return 'pending'
    srcN = Math.max(srcN, n)
  }
  if (srcN === 0) return 'absent'
  const tgt = sumOccurrences(target, approvedTargets)
  if (tgt.known >= srcN) return 'satisfied'
  return tgt.unknown ? 'pending' : 'missing'
}

/** The occurrences of all `needles` in `haystack` that are known, and whether
 *  some are not known yet. */
export function sumOccurrences(haystack: string, needles: readonly string[]): { known: number; unknown: boolean } {
  let known = 0
  let unknown = false
  for (const needle of needles) {
    const n = countWordOccurrences(haystack, needle)
    if (n === null) unknown = true
    else known += n
  }
  return { known, unknown }
}
