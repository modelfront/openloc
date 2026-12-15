import type { TermLookupResult } from '../api/terminology'
import { isWordChar } from './term-match'
import { inScopeTerms, normalizeTerm, termRanges } from './term-ranges'

/** A target term the editor may complete while the translator types. */
export interface TermCandidate {
  target: string
  /** The source term it translates, shown beside it. */
  source: string
}

/** One completion for the text before the caret. */
export interface TermSuggestOption extends TermCandidate {
  /** How many characters before the caret it replaces. */
  length: number
  /** The text that replaces them: the target term, capitalized when the
   *  translator started the word with a capital the term lacks. */
  insert: string
}

/** Typed characters needed before a term is offered. */
export const MIN_TYPED = 2
/** Most options the popup lists. */
export const MAX_OPTIONS = 5

const NO_CANDIDATES: TermCandidate[] = []

/**
 * The target terms to complete in a row: the approved ones whose source term
 * the source holds where its underlines find it (termRanges), so a term found
 * only inside a longer word is not offered. A concept's approved synonyms are
 * all offered. Forbidden and pending terms never are, nor the terms of another
 * domain (inScopeTerms), which underlines and F8 skip too. In source order,
 * then server order; one entry per target term, case-insensitively.
 */
export function suggestableTerms(allTerms: readonly TermLookupResult[], flatSource: string): TermCandidate[] {
  const terms = inScopeTerms(allTerms)
  if (terms.length === 0) return NO_CANDIDATES
  const firstAt = new Map<string, number>()
  for (const r of termRanges(flatSource, terms)) {
    const key = normalizeTerm(r.term.source_term)
    if (!firstAt.has(key)) firstAt.set(key, r.start)
  }
  const rows = terms
    .filter(t => t.status === 'approved' && t.target_term.trim() !== '' && firstAt.has(normalizeTerm(t.source_term)))
    .map((t, order) => ({ t, at: firstAt.get(normalizeTerm(t.source_term))!, order }))
    .sort((a, b) => a.at - b.at || a.order - b.order)

  const seen = new Set<string>()
  const out: TermCandidate[] = []
  for (const { t } of rows) {
    const key = t.target_term.toLowerCase()
    if (seen.has(key)) continue
    seen.add(key)
    out.push({ target: t.target_term, source: t.source_term })
  }
  return out
}

/**
 * One character as the comparison sees it: lowercased, with no-break and
 * narrow spaces as a space. Turkish dotted "İ" and dotless "ı" compare as "i",
 * so a capital typed at a sentence start finds its lowercase term ("İş" →
 * "işlem", "Iş" → "ışık"). Compared one character at a time, so the replaced
 * length counts typed characters.
 */
function fold(ch: string): string {
  if (ch === '\u00a0' || ch === '\u202f') return ' '
  if (ch === 'İ' || ch === 'ı') return 'i'
  return ch.toLowerCase()
}

// Scripts written without spaces between words: a word may start right after
// another letter. Korean puts spaces between words, so it is not one of them.
// Script extensions (scx), so the marks these scripts share count too, such as
// the long-vowel "ー" (Script=Common). The modifier apostrophe "ʼ" is left out:
// Thai shares it, but in Latin and Cyrillic text it sits inside a word.
const NO_SPACE_SCRIPT = /(?!\u02bc)[\p{scx=Han}\p{scx=Hiragana}\p{scx=Katakana}\p{scx=Thai}\p{scx=Lao}\p{scx=Khmer}\p{scx=Myanmar}]/u

/** A word may start at `at`: a letter after a non-letter, and any letter
 *  next to a script written without spaces ("打开iPh" starts "iPhone"). */
function startsWord(text: string, at: number): boolean {
  const prev = text[at - 1]
  return isWordChar(text[at]) && (!isWordChar(prev) || NO_SPACE_SCRIPT.test(text[at]) || NO_SPACE_SCRIPT.test(prev))
}

/** The caret is inside a word: a letter follows it, in a script with spaces. */
const insideWord = (after: string) => isWordChar(after[0]) && !NO_SPACE_SCRIPT.test(after[0])

function typedStartsTerm(typed: string, term: string): boolean {
  for (let i = 0; i < typed.length; i++) if (fold(typed[i]) !== fold(term[i])) return false
  return true
}

/** The typed part and the text after the caret already spell the whole term. */
const alreadyComplete = (typed: string, after: string, term: string) =>
  typed.length + after.length >= term.length && typedStartsTerm((typed + after).slice(0, term.length), term)

/**
 * The candidates that complete the text before the caret. The typed part
 * starts a word, holds at least MIN_TYPED characters, may span several words
 * ("customer ac" → "customer account") and is matched case-insensitively. In
 * Chinese, Japanese, Thai, Lao, Khmer and Burmese it may start after any
 * letter. Nothing is offered while the caret is inside a word, for a term
 * already typed in full, or when the text after the caret finishes it. `after`
 * holds at least as many characters as the longest candidate. Longest typed
 * part first, so a multi-word match leads.
 */
export function findTermSuggestions(before: string, after: string, candidates: readonly TermCandidate[]): TermSuggestOption[] {
  if (candidates.length === 0 || insideWord(after)) return []
  const out: TermSuggestOption[] = []
  for (const c of candidates) {
    for (let len = Math.min(c.target.length - 1, before.length); len >= MIN_TYPED; len--) {
      const at = before.length - len
      const typed = before.slice(at)
      if (!startsWord(before, at) || !typedStartsTerm(typed, c.target)) continue
      if (alreadyComplete(typed, after, c.target)) break
      out.push({ ...c, length: len, insert: matchFirstCapital(before[at], c.target) })
      break
    }
  }
  return out.sort((a, b) => b.length - a.length).slice(0, MAX_OPTIONS)
}

/** "Com" + "compte client" → "Compte client": a capital the translator typed
 *  at a sentence start stays, as typed ("İş" + "işlem" → "İşlem"). */
function matchFirstCapital(typedFirst: string, term: string): string {
  const first = term[0]
  const typedIsCapital = typedFirst !== typedFirst.toLowerCase()
  const termIsLower = first !== first.toUpperCase()
  return typedIsCapital && termIsLower ? typedFirst + term.slice(1) : term
}
