import { normalizeLanguage } from './lang-pair'

export type TextDirection = 'rtl' | 'ltr'

// Languages whose usual script runs right to left (CLDR's likely script), by
// primary subtag. `ku` and `ha` are not here: they are written in Latin script
// unless the code says `-arab`.
const RTL_LANGUAGES = new Set([
  'ar', 'arc', 'azb', 'bal', 'bqi', 'ckb', 'dv', 'fa', 'glk', 'he', 'iw', 'ji',
  'khw', 'ks', 'lrc', 'mzn', 'nqo', 'pnb', 'prs', 'ps', 'sd', 'sdh', 'skr', 'syr',
  'ug', 'ur', 'yi',
])

// ISO 15924 scripts that run right to left.
const RTL_SCRIPTS = new Set([
  'adlm', 'arab', 'aran', 'hebr', 'mand', 'mend', 'nkoo', 'rohg', 'samr', 'syrc',
  'thaa', 'yezi',
])

/**
 * The direction a language's text runs in. A script subtag decides when the
 * code has one (`pa-arab` is right to left, `az-latn` left to right);
 * otherwise the language does. A missing code is left to right.
 *
 * A fixed list rather than `Intl.Locale#getTextInfo`, which not every browser
 * has: the same code gets the same direction everywhere.
 */
export function textDirection(code: string | null | undefined): TextDirection {
  const subtags = normalizeLanguage(code ?? '').split('-')
  // The script is the first four-letter subtag after the language, before any
  // one-letter singleton (`-u-`, `-x-`) starts an extension.
  for (const subtag of subtags.slice(1)) {
    if (subtag.length === 1) break
    if (/^[a-z]{4}$/.test(subtag)) return RTL_SCRIPTS.has(subtag) ? 'rtl' : 'ltr'
  }
  return RTL_LANGUAGES.has(subtags[0]) ? 'rtl' : 'ltr'
}
