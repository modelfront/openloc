// Name search for the lists fetched whole and filtered in the browser (TMs, TM
// profiles, term bases): plain text, or a regular expression when the Regex
// option is on.

import { chunk } from './utils'
import type { RegexHelpPattern } from './regex-help-patterns'

// NFC after the marks are gone puts Hangul syllables back together: a
// decomposed 가-힣 is a range of jamo that runs backwards.
function dropAccents(s: string): string {
  return s.normalize('NFD').replace(/\p{M}/gu, '').normalize('NFC')
}

// Lower-case with accents dropped, so "medical" finds "Médical". Not
// toLocaleLowerCase: in a Turkish browser "I" folds to a dotless "ı".
function fold(s: string): string {
  return dropAccents(s).toLowerCase()
}

/** Whether `name` contains `query`, ignoring case, accents and the query's outer spaces. An empty query matches every name. */
export function matchesName(name: string, query: string): boolean {
  const q = query.trim()
  return q === '' || fold(name).includes(fold(q))
}

export interface NameRegexError {
  /** The short text the bar shows. */
  summary: string
  /** The longer reason, shown on hover. */
  detail: string
}

/** Why a regex search cannot run, or null. Plain text, and an empty pattern, never fail. */
export function nameRegexError(query: string, regex: boolean): NameRegexError | null {
  if (!regex || query === '') return null
  try {
    new RegExp(dropAccents(query), 'i')
    return null
  } catch (e) {
    return { summary: 'Invalid regular expression', detail: e instanceof Error ? e.message : String(e) }
  }
}

/** What the bar says when a pattern runs past the time limit (hooks/use-name-match.ts). */
export const NAME_REGEX_TOO_SLOW: NameRegexError = {
  summary: 'Pattern too slow',
  detail: 'Checking this pattern took more than a second, so it was stopped. Repeats inside repeats, such as (a+)+ or (.|.)*, are the usual cause.',
}

/** What the bar says when the regex worker does not start (hooks/use-name-match.ts). */
export const NAME_REGEX_UNAVAILABLE: NameRegexError = {
  summary: 'Regex search unavailable',
  detail: 'The regex search could not start. Reload the page to try again.',
}

/**
 * Which names a regex search keeps, in order. A regex is a "contains" test
 * that ignores case and accents: the pattern and the name both lose their
 * accents, so `^medical` finds "Médical FR" as the plain search does. The
 * pattern is not lower-cased (the `i` flag ignores case): `\D` would become
 * `\d`. A pattern that does not compile keeps nothing.
 *
 * A pattern can take minutes on one name, and it comes from the URL, so a
 * link could freeze the tab: only the name regex worker runs this, never the
 * page itself.
 */
export function regexNameMatches(pattern: string, names: readonly string[]): boolean[] {
  let re: RegExp
  try {
    re = new RegExp(dropAccents(pattern), 'i')
  } catch {
    return names.map(() => false)
  }
  return names.map(name => re.test(dropAccents(name)))
}

/** Names the worker checks between two progress reports. */
export const NAME_REGEX_CHUNK = 500

/**
 * regexNameMatches over `names` in chunks of NAME_REGEX_CHUNK, calling
 * `onChunk` before each one: the worker reports progress there, and the page
 * restarts its time limit, so a long list is never cut off.
 */
export function regexNameMatchesInChunks(pattern: string, names: readonly string[], onChunk: () => void): boolean[] {
  const matches: boolean[] = []
  for (const part of chunk(names, NAME_REGEX_CHUNK)) {
    onChunk()
    matches.push(...regexNameMatches(pattern, part))
  }
  return matches
}

/**
 * The reference card of the name regex search. Each row's `sample` must match
 * its pattern (pinned by name-filter.test.ts).
 */
export const NAME_REGEX_HELP_PATTERNS: RegexHelpPattern[] = [
  { pattern: 'legal|medical', desc: 'either word', sample: 'Medical EN-DE' },
  { pattern: '^acme', desc: 'names that start with "Acme" (^ = start, $ = end)', sample: 'Acme Legal' },
  { pattern: '2026$', desc: 'names that end in "2026"', sample: 'Release 2026' },
  { pattern: '\\bde\\b', desc: 'whole word only (not "design")', sample: 'Legal DE' },
  { pattern: '^(?!.*old)', desc: 'names without "old"', sample: 'Marketing' },
]
