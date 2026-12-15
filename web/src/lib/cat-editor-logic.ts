/**
 * Pure CAT editor logic: applied-term check and repetition detection.
 */

import type { TermLookupResult } from '../api/terminology'
import { countWordOccurrences, termMatchState, type TermMatchState } from './term-match'

/**
 * The state of a term in the Terminology panel: 'satisfied' when the target
 * already carries the approved translation at least as many times as the
 * source uses the source term (occurrence-aware, whole-word count), 'missing'
 * when it carries fewer, 'absent' when the source does not use the term,
 * 'pending' while that depends on the word segmenter and it is not loaded.
 *
 * This is the SAME predicate as the green source-term underline, so the
 * sidebar's ✓ / disabled state stays in lockstep with the underline: a term
 * with 2 source occurrences but only 1 translated is NOT "applied" — it keeps
 * no check, stays clickable so the linguist can insert the missing
 * occurrence, and its second source occurrence shows red.
 */
export function termAppliedState(
  sourceText: string,
  translationText: string,
  sourceTerm: string,
  targetTerm: string,
): TermMatchState {
  if (targetTerm && translationText) return termMatchState(sourceText, translationText, sourceTerm, targetTerm)
  const n = countWordOccurrences(sourceText, sourceTerm)
  return n === null ? 'pending' : n === 0 ? 'absent' : 'missing'
}

/**
 * Whether a term is "already applied" (termAppliedState is 'satisfied'); null
 * while that is not known yet.
 */
export function isTermApplied(
  sourceText: string,
  translationText: string,
  sourceTerm: string,
  targetTerm: string
): boolean | null {
  const state = termAppliedState(sourceText, translationText, sourceTerm, targetTerm)
  return state === 'pending' ? null : state === 'satisfied'
}

/** A Terminology panel row's state: termAppliedState for an approved or
 *  pending term; for a forbidden one 'forbidden-used' when the translation has
 *  the banned target (the ⚠), 'absent' when it has not or the term is from
 *  another domain (not checked, as in QA), 'pending' while not known. */
export type TermRowState = TermMatchState | 'forbidden-used'

export function termRowState(
  term: Pick<TermLookupResult, 'status' | 'off_domain' | 'source_term' | 'target_term'>,
  sourceText: string,
  translationText: string,
): TermRowState {
  if (term.status !== 'forbidden') return termAppliedState(sourceText, translationText, term.source_term, term.target_term)
  if (term.off_domain) return 'absent'
  const n = countWordOccurrences(translationText, term.target_term)
  return n === null ? 'pending' : n > 0 ? 'forbidden-used' : 'absent'
}
