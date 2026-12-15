// term-ranges — offset-based term-underline computation for the CAT editor's
// source column.
//
// Emits plain {start, end, term, className} ranges over the segment's
// flattened text, not JSX, so every renderer (tag chips, whitespace markers)
// paints the same underlines — chips are node boundaries, so per-text-node
// painting is safe.
//
// MATCHING SEMANTICS — must mirror the server, not improvise:
// the server FINDS terms by tokenizing the source text (tokenizeSourceText in
// internal/terminology/tokenize.go): every punctuation/symbol rune except '-'
// and '_' becomes a space, any whitespace run splits words, and n-grams are
// joined with ONE space before the exact-equality DB lookup. So a multi-word
// term the sidebar lists can sit in the raw text with a newline, NBSP, double
// space, or comma between its words, which a literal-substring regex misses.
// normalizeTerm() + the separator run below are the client-side inverse of that
// tokenizer. Keep them in sync.
//
// Matching runs on the folded text (lib/word-boundary.ts: lowercase + NFKC,
// marks kept) and keeps only whole words by the shared word rule, so the
// underlines find what countWordOccurrences counts.
//
// Deliberately NOT loosened: countWordOccurrences (term-match.ts) stays a
// literal matcher because it is a documented mirror of Go's
// internal/qa/checker.go — loosening one side alone would fork QA verdicts.
// Consequence: a multi-word TARGET term split by a newline still counts as
// missing (red), which is consistent with what the QA panel reports.

import type { TermLookupResult } from '../api/terminology'
import { termMatchState, countWordOccurrences, sumOccurrences } from './term-match'
import { termStatusLabel } from './term-status'
import type { DecoratedRange } from './text-ranges'
import { escapeRegExp } from './regex'
import { fold, foldedText } from './word-boundary'

const UNDERLINE_BASE = 'underline decoration-2 underline-offset-2 '
export const UNDERLINE_NEUTRAL = UNDERLINE_BASE + 'decoration-violet-400 dark:decoration-violet-500'
export const UNDERLINE_GREEN = UNDERLINE_BASE + 'decoration-green-500 dark:decoration-green-400'
export const UNDERLINE_RED = UNDERLINE_BASE + 'decoration-red-500 dark:decoration-red-400'

/** What a source underline says, rendered as `data-term-state`:
 *  'satisfied' green, 'missing' red (approved target lacking), 'forbidden-used'
 *  red (a banned target in the translation), 'neutral' violet (read-only panes,
 *  pending terms, source-forbidden terms), 'pending' no color (the word
 *  segmenter is still loading). */
export type TermUnderlineState = 'satisfied' | 'missing' | 'forbidden-used' | 'neutral' | 'pending'

/** One decorated slice of the source text. `className === ''` means "matched,
 *  but nothing worth marking" (a forbidden term that isn't violated, or a state
 *  not known yet) — renderers must render such ranges as plain text. */
export interface TermRange extends DecoratedRange {
  term: TermLookupResult
  termState?: TermUnderlineState
}

export interface TermRangeOptions {
  /** Also return the source occurrences whose word boundaries are not known
   *  yet (the segmenter is loading), unpainted, with termState 'pending', for
   *  the renderer to mark. F8 and term suggestions leave them out. */
  withPending?: boolean
}

// The characters the server tokenizer treats as word separators: any
// whitespace, punctuation, or symbol EXCEPT '-' and '_' (which it preserves
// inside words). A run of one or more of these may stand between the words of
// a multi-word term.
const SEPARATOR_RUN = '(?:(?![-_])[\\s\\p{P}\\p{S}])+'

/**
 * Normalize a string the way the server tokenizer normalizes source text:
 * lowercase, punctuation/symbols (except -_) to spaces, whitespace runs
 * collapsed to a single space. Two strings that normalize equal are "the same
 * term" as far as the server's lookup is concerned.
 */
export function normalizeTerm(s: string): string {
  return collapseSeparators(fold(s))
}

// normalizeTerm for text that is folded already.
function collapseSeparators(folded: string): string {
  return folded
    .replace(/(?![-_])[\p{P}\p{S}]/gu, ' ')
    .split(/\s+/)
    .filter(Boolean)
    .join(' ')
}


/**
 * The terms QA enforces: every term but the ones the "Match term domain"
 * option puts out of scope (the server's `off_domain`). Underlines and F8
 * read only these, so they agree with the QA terminology check.
 */
export function inScopeTerms<T extends Pick<TermLookupResult, 'off_domain'>>(terms: readonly T[]): T[] {
  return terms.some(t => t.off_domain) ? terms.filter(t => !t.off_domain) : [...terms]
}

/**
 * Compute the term-underline ranges for `text`.
 *
 * Coloring (per-OCCURRENCE): for an approved term the first
 * `covered` source occurrences — where covered = countWordOccurrences(target,
 * targetTerm) — are matched by a correct translation and render GREEN; any
 * occurrences beyond that are uncovered and render RED. So "password …
 * password" with a single correct "Passwort" in the target shows the first
 * occurrence green and only the extra one red, instead of painting the whole
 * term red. Sub-word hits (not on word boundaries) are dropped entirely — not
 * underlined, and they never consume a coverage slot. An occurrence whose state
 * needs the word segmenter while it is still loading gets no color
 * (termState 'pending'). Without a target (read-only panes) or for
 * pending/forbidden terms, termUnderlineClass decides at the term level.
 *
 * `terms` is expected in server order (priority ASC) — when two term bases
 * define the same source term, the first entry wins.
 *
 * CONCEPT GROUPING: a concept's approved target synonyms are
 * ALTERNATIVES — a source occurrence is "covered" when the target contains
 * enough of ANY of them combined, mirroring the server's OR-within-concept QA
 * (internal/qa/checker.go). Coverage is therefore counted per CONCEPT, not per
 * (source,target) row: using one approved synonym must not paint the others red.
 */
export function termRanges(text: string, allTerms: TermLookupResult[], target?: string, { withPending = false }: TermRangeOptions = {}): TermRange[] {
  const terms = inScopeTerms(allTerms)
  if (!text || !terms.length) return []

  // First entry per normalized source term wins (server sends priority order).
  // This representative row backs the range's tooltip and the regex alternation.
  const byNorm = new Map<string, TermLookupResult>()
  for (const t of terms) {
    const key = normalizeTerm(t.source_term)
    if (key && !byNorm.has(key)) byNorm.set(key, t)
  }
  if (!byNorm.size) return []

  // Group target synonyms by concept (deduped, split by status).
  type Concept = { approved: string[]; forbidden: string[] }
  const concepts = new Map<number, Concept>()
  for (const t of terms) {
    let c = concepts.get(t.concept_id)
    if (!c) { c = { approved: [], forbidden: [] }; concepts.set(t.concept_id, c) }
    if (t.status === 'approved') { if (!c.approved.includes(t.target_term)) c.approved.push(t.target_term) }
    else if (t.status === 'forbidden') { if (!c.forbidden.includes(t.target_term)) c.forbidden.push(t.target_term) }
  }
  // Map each normalized source term to its concept, preferring a concept that
  // has approved targets when the same source appears in more than one.
  const conceptBySource = new Map<string, Concept>()
  for (const t of terms) {
    const key = normalizeTerm(t.source_term)
    const c = concepts.get(t.concept_id)!
    const existing = conceptBySource.get(key)
    if (!existing || (existing.approved.length === 0 && c.approved.length > 0)) conceptBySource.set(key, c)
  }

  // Longest term first so the alternation prefers "email address" over "email"
  // at the same position. The keys are folded, so the regex runs on the
  // folded text and positions go back through its offset map.
  const pattern = [...byNorm.keys()]
    .sort((a, b) => b.length - a.length)
    .map(k => k.split(' ').map(escapeRegExp).join(SEPARATOR_RUN))
    .join('|')
  const regex = new RegExp(pattern, 'gu')
  const ft = foldedText(text)

  const coveredByConcept = new Map<Concept, { known: number; unknown: boolean }>()
  const seenByConcept = new Map<Concept, number>()
  // Concepts with a source occurrence whose boundaries are not known yet: the
  // coverage slots of their later occurrences are not known either.
  const unsure = new Set<Concept>()
  const ranges: TermRange[] = []

  for (let m = regex.exec(ft.folded); m; m = regex.exec(ft.folded)) {
    const fs = m.index
    const fe = fs + m[0].length
    // Whole-word gate (the shared word rule, as countWordOccurrences and the
    // Go checker apply it): the DB pre-filter is a loose substring ILIKE, so
    // the server can return terms that only appear as SUB-words — e.g.
    // single-letter terms ("a" → Ampere, "s" → Sekunde) landing inside
    // "Standard"/"system", a plural swallowing its singular ("password" in
    // "passwords"), an apostrophe fragment ("s" from the possessive
    // "company's"), or 窓 inside 窓口. Anything that isn't a standalone word is
    // dropped — no underline, no coverage slot — and the search goes on from
    // the next character.
    const whole = ft.wholeWord(fs, fe)
    if (whole === false) {
      regex.lastIndex = fs + 1
      continue
    }
    const key = collapseSeparators(m[0])
    const match = byNorm.get(key)
    const concept = conceptBySource.get(key)
    if (!match || !concept) continue
    const start = ft.at(fs)
    const end = ft.at(fe)

    if (whole === null) {
      unsure.add(concept)
      if (withPending) ranges.push({ start, end, term: match, className: '', termState: 'pending' })
      continue
    }

    let state: TermUnderlineState | undefined
    if (target === undefined) {
      state = 'neutral' // read-only pane
    } else if (match.source_status === 'forbidden') {
      // The span matched via a term that's forbidden IN THE SOURCE LANGUAGE — a
      // discouraged input phrasing. "Forbidden" constrains OUTPUT, so it's inert
      // on the source (which the translator can't change). Show it as an
      // informational match, never a red violation, and never credit/demand
      // target coverage for it.
      state = 'neutral'
    } else if (concept.approved.length > 0) {
      // covered = Σ approved-synonym occurrences in the target; the first
      // `covered` whole-word source occurrences OF THE CONCEPT render GREEN.
      // Synonyms not counted yet can only add to it.
      let covered = coveredByConcept.get(concept)
      if (!covered) {
        covered = sumOccurrences(target, concept.approved)
        coveredByConcept.set(concept, covered)
      }
      const k = seenByConcept.get(concept) ?? 0
      seenByConcept.set(concept, k + 1)
      state = unsure.has(concept) ? 'pending'
        : k < covered.known ? 'satisfied'
        : covered.unknown ? 'pending' : 'missing'
    } else if (concept.forbidden.length > 0) {
      // Forbidden-only concept: RED when a banned target is actually present (a
      // violation), otherwise nothing worth marking.
      const used = sumOccurrences(target, concept.forbidden)
      state = used.known > 0 ? 'forbidden-used' : used.unknown ? 'pending' : undefined
    } else {
      state = 'neutral' // pending-only
    }

    // No tooltip on an unmarked range ('' className): it renders as plain text,
    // so there is nothing for the user to hover.
    const className = state ? UNDERLINE_BY_STATE[state] : ''
    ranges.push({
      start, end, term: match, className,
      ...(state ? { termState: state } : {}),
      ...(className ? { title: `${match.target_term} (${termStatusLabel(match.status)})` } : {}),
    })
  }
  return ranges
}

const UNDERLINE_BY_STATE: Record<TermUnderlineState, string> = {
  satisfied: UNDERLINE_GREEN,
  missing: UNDERLINE_RED,
  'forbidden-used': UNDERLINE_RED,
  neutral: UNDERLINE_NEUTRAL,
  pending: '',
}

// termUnderlineClass picks the underline color for a matched source term at the
// TERM level (all occurrences share one color). When `target` is provided (the
// live editor path), approved terms turn GREEN once the target contains the
// expected translation the right number of times and RED while it's
// missing/undercounted. FORBIDDEN terms turn RED when the
// banned target term is actually present in the translation (a violation),
// neutral otherwise. Without a target (read-only panes) or for pending terms we
// keep the neutral violet.
//
// termRanges() above uses the per-OCCURRENCE variant for approved terms with a
// target (so 2× source with 1× correct target shows one green + one red rather
// than both red); this term-level helper covers every other case and is the
// unit under termUnderlineClass's tests.
export function termUnderlineClass(term: TermLookupResult, source: string, target: string | undefined): string {
  if (target === undefined) return UNDERLINE_NEUTRAL
  // Matched via a source-language-forbidden term (discouraged input phrasing):
  // inert on the unchangeable source → informational, never red (see termRanges).
  if (term.source_status === 'forbidden') return UNDERLINE_NEUTRAL
  if (term.status === 'forbidden') {
    // A forbidden term is only worth marking when its banned target term is
    // actually present (a violation → RED). When it's absent, or not known yet,
    // there's nothing to mark, so we DON'T underline at all ('').
    return (countWordOccurrences(target, term.target_term) ?? 0) > 0 ? UNDERLINE_RED : ''
  }
  if (term.status !== 'approved') return UNDERLINE_NEUTRAL // pending
  const state = termMatchState(source, target, term.source_term, term.target_term)
  if (state === 'missing') return UNDERLINE_RED
  if (state === 'satisfied') return UNDERLINE_GREEN
  if (state === 'pending') return '' // no state until the word segmenter loads
  return UNDERLINE_NEUTRAL // 'absent'
}
