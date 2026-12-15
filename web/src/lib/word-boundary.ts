// word-boundary — where words start and end, the same in the editor as on the
// server (internal/wordseg): one fold, one list of no-space scripts, one rule.
//
// Chinese, Japanese, Thai, Lao, Khmer and Burmese put no space between words,
// so next to their letters a dictionary word segmenter decides: ICU4X built
// into internal/wordseg/wordseg.wasm, the file the Go server runs too.
// Everywhere else the character rule decides. internal/wordseg/testdata/
// boundaries.json pins both sides.
//
// The module loads asynchronously (loadWordSeg, lib/wordseg-wasm.ts); once
// loaded, every call is synchronous. Until then a match whose answer depends
// on it is unknown (null), and the editor shows no state for it. Text
// without such letters never waits and never calls it.

import { baseLanguage, normalizeLanguage } from './lang-pair'
import { isWordSegReady, loadWordSeg, subscribeWordSeg, wordSegBoundaries, wordSegStarted } from './wordseg-wasm'

export { isWordSegReady, loadWordSeg, subscribeWordSeg }

// ─── Script classes ───────────────────────────────────────────────────────

/** The letters of scripts written without spaces, as the body of a regex
 *  character class (`u` flag). The long-vowel marks ー and ｰ are
 *  Script=Common, so they are listed. Hangul is not here: Korean puts spaces
 *  between words. */
export const NO_SPACE_CLASS =
  '\\p{Script=Han}\\p{Script=Hiragana}\\p{Script=Katakana}\\p{Script=Thai}\\p{Script=Lao}' +
  '\\p{Script=Khmer}\\p{Script=Myanmar}\\u30FC\\uFF70'

const NO_SPACE = new RegExp(`[${NO_SPACE_CLASS}]`, 'u')
// A mark is part of the word it sits on: a Hindi vowel sign (कि|ताब), an
// Arabic kasra (الكِ|تاب). Only decimal digits count: ¹, ₂ and ½ end a word
// (Gerät¹, CO₂).
const WORD_CHAR = /[\p{L}\p{Nd}\p{M}]/u
// What makes a piece between the segmenter's boundaries a word for the term
// lookup, as on the server (internal/wordseg Tokens): a mark alone does not.
const LETTER_OR_NUMBER = /[\p{L}\p{N}]/u
const HANGUL = /\p{Script=Hangul}/u
const LEADING_MARK = /^\p{M}/u
const NON_ASCII = /[\u0080-\uffff]/
/** Apostrophes that glue a word when a word character stands beyond them:
 *  "company's", "don't". */
const APOSTROPHES = new Set(["'", '’', 'ʼ'])

/** Whether `ch` (one character) is a letter of a script written without spaces. */
export function isNoSpaceChar(ch: string): boolean {
  return ch !== '' && NO_SPACE.test(ch)
}

/** Whether `ch` (one character) is a word character: a letter, a decimal
 *  digit or a mark. Two of them side by side are one word, outside the
 *  scripts the segmenter splits. */
export function isWordChar(ch: string | undefined): boolean {
  return ch !== undefined && ch !== '' && WORD_CHAR.test(ch)
}

const NO_SPACE_LANGUAGES = new Set(['ja', 'zh', 'th', 'lo', 'km', 'my'])

/** Whether a language is written without spaces between words, by its base
 *  language (`zh-Hant` is, `ko` is not). */
export function usesNoSpaceScript(code: string | null | undefined): boolean {
  return !!code && NO_SPACE_LANGUAGES.has(baseLanguage(normalizeLanguage(code)))
}

// ─── Fold: lowercase + NFKC, marks kept, with an offset map ───────────────

const THAI_AM = '\u0e33' // ำ
const LAO_AM = '\u0eb3' // ຳ

// A character joins the fold unit before it when its NFKD form starts with a
// mark (combining marks, the half-width voiced marks ﾞﾟ) or it is a Hangul
// vowel or final jamo. Nothing below U+0300 decomposes to a leading mark.
// Thai ำ and Lao ຳ always stand alone: NFKC splits them into two characters
// no dictionary word has (ดำเนิน would segment as ดํ|า|เนิน).
function joinsPrevious(cp: number, ch: string): boolean {
  if (cp < 0x300 || ch === THAI_AM || ch === LAO_AM) return false
  if ((cp >= 0x1160 && cp <= 0x11ff) || (cp >= 0xd7b0 && cp <= 0xd7ff)) return true
  return LEADING_MARK.test(ch.normalize('NFKD'))
}

// One fold unit → NFKC, then simple lowercase one code point at a time
// (Turkish İ becomes a plain i, no final-sigma context).
function foldUnit(unit: string): string {
  if (unit.length === 1 && unit.charCodeAt(0) < 0x80) return unit.toLowerCase()
  const nfkc = unit === THAI_AM || unit === LAO_AM ? unit : unit.normalize('NFKC')
  let out = ''
  for (const ch of nfkc) out += ch === 'İ' ? 'i' : ch.toLowerCase()
  return out
}

function foldWithMap(text: string): { folded: string; map: Uint32Array | null } {
  // ASCII folds one character to one: the map is the identity.
  if (!NON_ASCII.test(text)) return { folded: text.toLowerCase(), map: null }
  let folded = ''
  const map: number[] = []
  let unit = ''
  let unitStart = 0
  const flush = () => {
    if (!unit) return
    const f = foldUnit(unit)
    for (let k = 0; k < f.length; k++) map.push(unitStart)
    folded += f
  }
  let i = 0
  for (const ch of text) {
    if (unit && joinsPrevious(ch.codePointAt(0)!, ch)) {
      unit += ch
    } else {
      flush()
      unit = ch
      unitStart = i
    }
    i += ch.length
  }
  flush()
  map.push(text.length)
  return { folded, map: Uint32Array.from(map) }
}

/** The folded form of `text`: what matching compares. */
export function fold(text: string): string {
  return foldedText(text).folded
}

// ─── Boundaries ───────────────────────────────────────────────────────────

/** A half-open range of the original text, in UTF-16 offsets. */
export interface WordRange {
  start: number
  end: number
}

/** One word of a text (wordTokens). */
export interface WordToken extends WordRange {
  /** It touches the word before it, and the joint has a letter of a script
   *  written without spaces on one side (新しい|ウィンドウ, Windows|を): the
   *  two may form one term with nothing between them. */
  tight: boolean
}

/** A text folded for matching, with its offset map and word boundaries. */
export interface FoldedText {
  readonly text: string
  readonly folded: string
  /** Whether the folded text has a letter of a script written without spaces. */
  readonly needsWordSeg: boolean
  /** The offset in `text` of folded offset `k`: the start of its fold unit;
   *  the folded length maps to the text length. */
  at(k: number): number
  /** Whether folded [fs, fe) covers whole fold units: "1" in "½" does not. */
  aligned(fs: number, fe: number): boolean
  /** Whether folded [fs, fe) is a whole word; null while that depends on the
   *  segmenter and it is not loaded. */
  wholeWord(fs: number, fe: number): boolean | null
}

/** The character (code point) that ends at UTF-16 offset `p`; '' at 0. */
export function charBefore(s: string, p: number): string {
  if (p <= 0) return ''
  const c = s.charCodeAt(p - 1)
  return c >= 0xdc00 && c <= 0xdfff && p >= 2 ? s.slice(p - 2, p) : s[p - 1]
}

/** The character (code point) that starts at UTF-16 offset `p`; '' at the end. */
export function charAt(s: string, p: number): string {
  const cp = s.codePointAt(p)
  return cp === undefined ? '' : String.fromCodePoint(cp)
}

class Folded implements FoldedText {
  readonly text: string
  readonly folded: string
  readonly needsWordSeg: boolean
  private readonly map: Uint32Array | null
  private bounds: Uint8Array | null = null

  constructor(text: string, folded: string, map: Uint32Array | null) {
    this.text = text
    this.folded = folded
    this.map = map
    this.needsWordSeg = map !== null && NO_SPACE.test(folded)
  }

  at(k: number): number {
    return this.map ? this.map[k] : k
  }

  aligned(fs: number, fe: number): boolean {
    const m = this.map
    return !m || ((fs === 0 || m[fs - 1] !== m[fs]) && m[fe - 1] !== m[fe])
  }

  wholeWord(fs: number, fe: number): boolean | null {
    if (fe <= fs || !this.aligned(fs, fe)) return false
    const start = this.startIsWhole(fs)
    if (start === false) return false
    const end = this.endIsWhole(fe)
    if (end === false) return false
    return start === null || end === null ? null : true
  }

  // The rules below read the original character a fold unit starts with,
  // never its folded form: ™ folds to "tm" yet ends a word ("Office™"), and
  // half-width ｶﾞ is Katakana by its ｶ.

  /** The original first character of the fold unit holding folded offset `k`. */
  private base(k: number): string {
    return charAt(this.text, this.at(k))
  }

  /** The original offset where the fold unit holding folded offset `k` ends. */
  private unitEnd(k: number): number {
    const m = this.map
    if (!m) return k + 1
    let q = k + 1
    while (m[q] === m[k]) q++
    return m[q]
  }

  // A match starts a word when the character before it is neither a word
  // character nor an apostrophe glued to one.
  private startIsWhole(p: number): boolean | null {
    if (p === 0) return true
    const b = this.base(p - 1)
    if (isNoSpaceChar(b) || isNoSpaceChar(this.base(p))) return this.segmenterBoundary(p)
    if (isWordChar(b)) return false
    return !(APOSTROPHES.has(b) && isWordChar(charBefore(this.text, this.at(p - 1))))
  }

  // A match ends a word when the character after it is neither a word
  // character nor an apostrophe glued to one. Hangul may follow: Korean writes
  // particles right after a word (윈도우를, Windows를).
  private endIsWhole(p: number): boolean | null {
    if (p === this.folded.length) return true
    const a = this.base(p)
    if (isNoSpaceChar(this.base(p - 1)) || isNoSpaceChar(a)) return this.segmenterBoundary(p)
    if (HANGUL.test(a)) return true
    if (isWordChar(a)) return false
    return !(APOSTROPHES.has(a) && isWordChar(charAt(this.text, this.unitEnd(p))))
  }

  private segmenterBoundary(p: number): boolean | null {
    const bounds = this.segmenterBounds()
    return bounds && bounds[p] === 1
  }

  // The segmenter's boundaries over the whole folded text, computed once.
  private segmenterBounds(): Uint8Array | null {
    this.bounds ??= wordSegBoundaries(this.folded)
    return this.bounds
  }

  /** The words (see wordTokens); null while the segmenter is needed and not
   *  loaded. */
  tokens(): WordToken[] | null {
    if (!this.needsWordSeg) {
      return [...this.text.matchAll(/\S+/g)].map(m => ({ start: m.index, end: m.index + m[0].length, tight: false }))
    }
    const bounds = this.segmenterBounds()
    if (!bounds) return null
    const t = this.folded
    const out: WordToken[] = []
    let prev = 0 // the last boundary between fold units
    let prevEnd = -1 // where the last word ended
    for (let p = 1; p <= t.length; p++) {
      if (bounds[p] !== 1 || !this.aligned(prev, p)) continue
      if (LETTER_OR_NUMBER.test(t.slice(prev, p))) {
        const tight = prev === prevEnd && (isNoSpaceChar(charBefore(t, prev)) || isNoSpaceChar(charAt(t, prev)))
        out.push({ start: this.at(prev), end: this.at(p), tight })
        prevEnd = p
      }
      prev = p
    }
    return out
  }
}

// The texts analysed last, so typing in one segment folds each term and the
// segment once, not once per call.
const CACHE_SIZE = 256
const cache = new Map<string, Folded>()

function analyse(text: string): Folded {
  const hit = cache.get(text)
  if (hit) {
    cache.delete(text)
    cache.set(text, hit)
    return hit
  }
  const { folded, map } = foldWithMap(text)
  const entry = new Folded(text, folded, map)
  cache.set(text, entry)
  if (cache.size > CACHE_SIZE) cache.delete(cache.keys().next().value!)
  return entry
}

/** `text` folded for matching (cached). */
export function foldedText(text: string): FoldedText {
  return analyse(text)
}

/** Whether matching in `text` can need the word segmenter. */
export function needsWordSeg(text: string): boolean {
  return analyse(text).needsWordSeg
}

/**
 * Every whole-word occurrence of `needle` in `haystack`, case-folded, left to
 * right, non-overlapping (after a whole match the search goes on from its
 * end, after a miss from the next character), as ranges of the original
 * text. Null while an occurrence depends on the segmenter and it is not
 * loaded; an empty needle has none.
 */
export function findWholeWords(haystack: string, needle: string): WordRange[] | null {
  const n = analyse(needle).folded
  if (!n || !haystack) return []
  const h = analyse(haystack)
  const out: WordRange[] = []
  for (let i = h.folded.indexOf(n); i >= 0; ) {
    const end = i + n.length
    const whole = h.wholeWord(i, end)
    if (whole === null) return null
    if (whole) {
      out.push({ start: h.at(i), end: h.at(end) })
      i = h.folded.indexOf(n, end)
    } else {
      i = h.folded.indexOf(n, i + 1)
    }
  }
  return out
}

/** How many whole-word occurrences findWholeWords finds; null while unknown. */
export function countWholeWords(haystack: string, needle: string): number | null {
  return findWholeWords(haystack, needle)?.length ?? null
}

/**
 * The words of `text` as original ranges, as the server's term lookup cuts
 * them (internal/wordseg Tokens): when it has letters of a script written
 * without spaces, the pieces between the segmenter's boundaries (at fold-unit
 * edges) that hold a letter or a number; else its whitespace-separated words.
 * Null while the segmenter is needed and not loaded.
 */
export function wordTokens(text: string): WordToken[] | null {
  return analyse(text).tokens()
}

// ─── Loading ──────────────────────────────────────────────────────────────

/** Starts loading the segmenter when `text` has a letter of a script written
 *  without spaces. */
export function requestWordSegFor(text: string | null | undefined): void {
  if (wordSegStarted() || !text || !NO_SPACE.test(text)) return
  void loadWordSeg()
}

/** Loads the segmenter and waits for it when one of the texts has a letter of
 *  a script written without spaces; resolves at once otherwise. */
export async function wordSegReadyFor(texts: Iterable<string | null | undefined>): Promise<void> {
  for (const text of texts) {
    if (text && NO_SPACE.test(text)) {
      await loadWordSeg()
      return
    }
  }
}
