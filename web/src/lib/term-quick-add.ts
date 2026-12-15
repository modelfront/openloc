import type { JobTermBases } from '../api/terminology'
import { needsWordSeg, wordTokens } from './word-boundary'

/**
 * Why the term quick-add is closed for this user on this job, or null when
 * they may add: the list failed to load, the project does not let this user
 * add (managers always may), or no term base for the job's pair allows Write.
 * While the list is still loading the answer is '' — closed, nothing to say
 * yet. The editor shows the reason for the shortcut; the dialog shows it too.
 */
export function quickAddBlockedReason(
  list: JobTermBases | undefined,
  { failed = false, isManager, isCustomer = false }: { failed?: boolean; isManager: boolean; isCustomer?: boolean },
): string | null {
  if (failed) return 'The term bases could not be loaded. Try again.'
  if (!list) return ''
  if (!list.can_add && isCustomer) return 'Your role cannot add terms.'
  if (!list.can_add) return 'Adding terms is turned off for this project. Ask a project manager to turn on Linguists can add terms.'
  if (list.term_bases.length === 0) {
    return 'No term base on this project takes new terms for this language pair.'
      + (isManager ? ' Add one, or tick Write on one, in the project settings.' : ' Ask a project manager.')
  }
  return null
}

/** Longest source term the editor's lookup matches, in words: its n-grams. */
const MAX_LOOKUP_WORDS = 4
/** The same inside a run of text written without spaces, in segmenter words. */
const MAX_LOOKUP_WORDS_NO_SPACE = 8

/**
 * The words of a source term as the editor's term lookup counts them, and the
 * most it matches. A term whose words are all joined with no gap through
 * letters of a script written without spaces (a Japanese or Chinese compound,
 * Windowsを開く) is matched up to 8 segmenter words; any other term up to 4
 * words (segmenter words when it has such letters, else whitespace-separated
 * ones). Null while the word segmenter is needed and not loaded.
 */
export function lookupWordCount(term: string): { words: number; max: number } | null {
  const text = term.trim()
  const words = wordTokens(text)
  if (!words) return null
  const joined = needsWordSeg(text) && words.every((w, i) => i === 0 || w.tight)
  return { words: words.length, max: joined ? MAX_LOOKUP_WORDS_NO_SPACE : MAX_LOOKUP_WORDS }
}
