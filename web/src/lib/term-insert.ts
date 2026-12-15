/**
 * Term insertion logic for the CAT editor.
 * All functions are pure (operate on strings/positions).
 */

import { findWholeWords, fold } from './word-boundary'

export interface CursorPos {
  start: number
  end: number
}

/**
 * Find where the source term stands, as a whole word, in the translation:
 * same-language text and loanwords keep it. Returns null if it does not.
 *
 * Matching is the underlines' (lib/word-boundary.ts): case-folded (lowercase
 * + NFKC, marks kept) and whole words only, so "ihr" is not in "Ihre", "pass"
 * not in "password" and 窓 not in 窓口. Letters, digits and marks continue a
 * word, and next to letters of scripts written without spaces the word
 * segmenter decides; while it loads, such text has no match.
 *
 * No prefix matching: a target-term prefix hits different words ("Datensatz"
 * vs "Daten").
 *
 * `skipAlreadyCorrect` (used by the click/replace path) skips any candidate whose
 * matched text is ALREADY exactly the target term, so clicking never overwrites
 * an occurrence that's already correctly translated. It is
 * OFF by default: the hover-preview / auto-select callers (getTermSelection)
 * want to highlight the term even when it's already correct.
 */
export function findBestMatch(
  text: string,
  sourceTerm: string,
  targetTerm: string,
  skipAlreadyCorrect = false,
): { index: number; length: number } | null {
  const target = fold(targetTerm ?? '')
  const match = (findWholeWords(text, sourceTerm) ?? []).find(r =>
    !skipAlreadyCorrect || target === '' || fold(text.slice(r.start, r.end)) !== target)
  return match ? { index: match.start, length: match.end - match.start } : null
}

/**
 * Insert text at a cursor position (replaces selected range if start !== end).
 * Returns the new text and new cursor position.
 */
export function insertAtCursor(
  text: string,
  cursor: CursorPos,
  insertText: string
): { newText: string; cursor: CursorPos } {
  const newText = text.substring(0, cursor.start) + insertText + text.substring(cursor.end)
  const newCursorPos = cursor.start + insertText.length
  return { newText, cursor: { start: newCursorPos, end: newCursorPos } }
}

/**
 * Smart replace: tries to find the best match in the text and replace it.
 * Strategy order:
 * 1. If text is selected (cursor.start !== cursor.end) → replace selection
 * 2. Find the source term where it is NOT already the correct target term →
 *    replace it (skips occurrences already correctly translated)
 * 3. Fall back to insert at cursor
 */
export function smartReplace(
  text: string,
  sourceTerm: string,
  targetTerm: string,
  cursor: CursorPos,
): { newText: string; cursor: CursorPos } {
  // If text is selected, always replace selection
  if (cursor.start !== cursor.end) {
    return insertAtCursor(text, cursor, targetTerm)
  }

  // Find the best replaceable match — skipping any occurrence that already
  // carries the correct target term, so a partially-applied term lands on the
  // wrong/untranslated spot instead of overwriting a correct one.
  const match = findBestMatch(text, sourceTerm, targetTerm, true)
  if (match) {
    const newText = text.substring(0, match.index) + targetTerm + text.substring(match.index + match.length)
    const newCursorPos = match.index + targetTerm.length
    return { newText, cursor: { start: newCursorPos, end: newCursorPos } }
  }

  // Nothing matched — insert at cursor
  return insertAtCursor(text, cursor, targetTerm)
}

/**
 * Get the selection range for a term in the text.
 * Used for auto-select (single term) and hover-to-select (multiple terms).
 * Returns the cursor range to select, or null if not found.
 */
export function getTermSelection(
  text: string,
  sourceTerm: string,
  targetTerm?: string,
): CursorPos | null {
  const match = findBestMatch(text, sourceTerm, targetTerm ?? sourceTerm)
  if (!match) return null
  return { start: match.index, end: match.index + match.length }
}
