// @vitest-environment node
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { beforeAll, describe, expect, it } from 'vitest'
import { countWholeWords, findWholeWords, fold, foldedText, isNoSpaceChar, isWordChar, needsWordSeg, usesNoSpaceScript, wordTokens } from './word-boundary'
import { CHUNK_UNITS, chunkEnd } from './wordseg-wasm'
import { loadWordSegFromDisk } from '../test/wordseg'

// The fixtures internal/wordseg's go test reads too: both sides must give
// these answers, so a rule changed on one side only fails here or there.
// Each path is written in full so a check can find it and confirm that CI runs
// this suite when one of them changes.
const BOUNDARIES = join(__dirname, '../../../internal/wordseg/testdata/boundaries.json')
const GOLDEN = join(__dirname, '../../../internal/wordseg/testdata/golden.json')
const GOLDEN_ZH_2 = join(__dirname, '../../../internal/wordseg/testdata/golden-zh-2.json')
const KNOWN_MISSES = join(__dirname, '../../../internal/wordseg/testdata/golden-known-misses.json')
const read = <T,>(path: string): T => JSON.parse(readFileSync(path, 'utf8')) as T

interface Boundaries {
  fold: { id: string; in: string; out: string }[]
  match: { id: string; text: string; term: string; ranges: [number, number][] }[]
  chunk: { id: string; parts: [string, number][]; end: number }[]
  long: { id: string; unit: string; n: number; term: string; count: number }[]
}
interface Golden {
  cases: { id: string; sentence: string; term: string; expected: 'match' | 'no_match' }[]
}
interface KnownMisses {
  misses: { id: string; reason: string }[]
}

/** UTF-16 offset in `text` → code points before it (the fixture's unit). */
const codePoints = (text: string, units: number) => [...text.slice(0, units)].length

beforeAll(loadWordSegFromDisk)

describe('the shared fixture (internal/wordseg/testdata/boundaries.json)', () => {
  const fixture = read<Boundaries & { about: string }>(BOUNDARIES)

  it('has exactly the groups this side runs', () => {
    expect(Object.keys(fixture).filter(k => k !== 'about').sort()).toEqual(['chunk', 'fold', 'long', 'match'])
  })

  it.each(fixture.fold)('fold $id', c => {
    expect(fold(c.in)).toBe(c.out)
  })

  it.each(fixture.match)('match $id', c => {
    const got = findWholeWords(c.text, c.term)
    expect(got).not.toBeNull()
    expect(got!.map(r => [codePoints(c.text, r.start), codePoints(c.text, r.end)])).toEqual(c.ranges)
    expect(countWholeWords(c.text, c.term)).toBe(c.ranges.length)
  })

  // Where long text is cut before it goes to the segmenter.
  it.each(fixture.chunk)('chunk $id', c => {
    const text = c.parts.map(([s, n]) => s.repeat(n)).join('')
    expect(codePoints(text, chunkEnd(text, 0))).toBe(c.end)
  })

  // A text over the limit, cut into several calls, counts every occurrence.
  it.each(fixture.long)('long $id', c => {
    const text = c.unit.repeat(c.n)
    expect(text.length).toBeGreaterThan(CHUNK_UNITS)
    expect(countWholeWords(text, c.term)).toBe(c.count)
  })
})

// The approved linguistic sets. A case the segmenter gets wrong is listed in
// golden-known-misses.json with its reason: every other case must give its
// expected answer, and every listed one must still miss, as in go test.
describe('the golden sets (golden.json, golden-zh-2.json + golden-known-misses.json)', () => {
  const cases = [GOLDEN, GOLDEN_ZH_2].flatMap(path => read<Golden>(path).cases)
  const misses = new Set(read<KnownMisses>(KNOWN_MISSES).misses.map(m => m.id))

  it('lists only cases that exist', () => {
    const ids = new Set(cases.map(c => c.id))
    expect([...misses].filter(id => !ids.has(id))).toEqual([])
  })

  it.each(cases)('$id: $term in $sentence', c => {
    const found = findWholeWords(c.sentence, c.term)
    expect(found).not.toBeNull()
    const got = found!.length > 0 ? 'match' : 'no_match'
    if (misses.has(c.id)) expect(got).not.toBe(c.expected)
    else expect(got).toBe(c.expected)
  })
})

describe('foldedText', () => {
  it('maps folded offsets back to the original, UTF-16', () => {
    const ft = foldedText('ｳｨﾝﾄﾞｳを閉じる')
    expect(ft.folded).toBe('ウィンドウを閉じる')
    // ﾄﾞ (two characters) folds to ド (one).
    expect(ft.at(3)).toBe(3)
    expect(ft.at(4)).toBe(5)
    expect(ft.at(ft.folded.length)).toBe('ｳｨﾝﾄﾞｳを閉じる'.length)
  })

  it('reports ranges in original offsets for characters outside the BMP', () => {
    // 𠀋 is one code point but two UTF-16 units.
    const text = '𠀋 window 𠀋'
    expect(findWholeWords(text, 'window')).toEqual([{ start: 3, end: 9 }])
  })
})

describe('script classes', () => {
  it('counts Han, kana, Thai, Lao, Khmer, Burmese and the long-vowel marks as no-space letters, not Hangul', () => {
    for (const ch of ['窓', 'ウ', 'の', 'ก', 'ກ', 'ក', 'က', 'ー', 'ｰ']) expect(isNoSpaceChar(ch), ch).toBe(true)
    for (const ch of ['한', 'a', '1', '・', '。', ' ', '']) expect(isNoSpaceChar(ch), ch).toBe(false)
  })

  it('counts letters, decimal digits and marks as word characters, not other numbers or symbols', () => {
    for (const ch of ['a', 'ä', 'ß', '5', '٣', '\u0301', 'ि', '窓']) expect(isWordChar(ch), ch).toBe(true)
    for (const ch of ['¹', '₂', '½', 'Ⅻ', '™', '-', "'", ' ', '', undefined]) expect(isWordChar(ch), String(ch)).toBe(false)
  })

  it('needs the segmenter only for text with a no-space letter once folded', () => {
    expect(needsWordSeg('Hello world')).toBe(false)
    expect(needsWordSeg('윈도우를 여세요')).toBe(false)
    expect(needsWordSeg('ｳｨﾝﾄﾞｳ')).toBe(true)
    expect(needsWordSeg('Windowsを開く')).toBe(true)
  })

  it('knows the languages written without spaces, by base language', () => {
    for (const code of ['ja', 'zh', 'zh-Hant', 'zh_TW', 'th', 'lo', 'km', 'my', 'JA-jp']) expect(usesNoSpaceScript(code), code).toBe(true)
    for (const code of ['ko', 'en', 'de-de', 'yue', '', null, undefined]) expect(usesNoSpaceScript(code), String(code)).toBe(false)
  })
})

describe('wordTokens', () => {
  const words = (text: string) => wordTokens(text)?.map(r => text.slice(r.start, r.end))

  it('cuts no-space text into the segmenter words, dropping spaces and punctuation', () => {
    expect(words('機械翻訳')).toEqual(['機械', '翻訳'])
    expect(words('「設定」を開く')).toEqual(['設定', 'を', '開く'])
    expect(words('ｳｨﾝﾄﾞｳを閉じる')).toEqual(['ｳｨﾝﾄﾞｳ', 'を', '閉じる'])
  })

  it('marks a word tight when it touches the one before through a no-space letter', () => {
    expect(wordTokens('Windowsを開く')?.map(t => t.tight)).toEqual([false, true, true])
    expect(wordTokens('新しい ウィンドウ')?.map(t => t.tight)).toEqual([false, false])
    expect(wordTokens('「設定」を開く')?.map(t => t.tight)).toEqual([false, false, true])
  })

  it('keeps a piece that holds any number, as the server lookup does', () => {
    // 〇 is a number (Nl) but not a decimal digit: still a word here.
    expect(words('〇を書く')).toEqual(['〇', 'を', '書く'])
  })

  it('splits text without no-space letters at whitespace, as written', () => {
    expect(words('Reset  your password')).toEqual(['Reset', 'your', 'password'])
  })
})

describe('long text', () => {
  it('finds a term past the first chunk, cut at whitespace or 。', () => {
    const filler = 'これはテストの文です。'.repeat(2000)
    const text = `${filler}新しいウィンドウを開く`
    expect(text.length).toBeGreaterThan(16_000)
    const at = text.indexOf('ウィンドウ')
    expect(findWholeWords(text, 'ウィンドウ')).toEqual([{ start: at, end: at + 5 }])
  })
})
