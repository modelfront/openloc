// @vitest-environment node
// Before the segmenter has loaded (this file never loads it until the last
// test): a match whose answer depends on it is unknown, and everything else
// is answered at once.
import { describe, expect, it, vi } from 'vitest'
import { countWholeWords, findWholeWords, isWordSegReady, subscribeWordSeg } from './word-boundary'
import { termMatchState, conceptMatchState } from './term-match'
import { isTermApplied } from './cat-editor-logic'
import { termRanges } from './term-ranges'
import { getMissingTerms } from './missing-terms'
import { lookupWordCount } from './term-quick-add'
import type { TermLookupResult } from '../api/terminology'
import { loadWordSegFromDisk } from '../test/wordseg'

describe('while the segmenter is not loaded', () => {
  it('answers Latin text at once', () => {
    expect(isWordSegReady()).toBe(false)
    expect(countWholeWords('Click the table.', 'table')).toBe(1)
    expect(findWholeWords('Add a tablespoon.', 'table')).toEqual([])
  })

  it('is unknown for a match next to a no-space letter', () => {
    expect(countWholeWords('ここをクリックして新しいウィンドウを開く', 'ウィンドウ')).toBeNull()
    expect(findWholeWords('Windowsを開く', 'Windows')).toBeNull()
  })

  it('answers a no-space text that holds no candidate, or only ones the character rule decides', () => {
    expect(countWholeWords('ここをクリックして新しい窓を開く', 'ウィンドウ')).toBe(0)
    // Both edges are brackets: no segmenter needed.
    expect(countWholeWords('「OK」をクリック', 'OK')).toBe(1)
    // A Latin letter glues the end whatever the segmenter says.
    expect(countWholeWords('JavaScriptを有効にする', 'Java')).toBe(0)
  })

  it('makes the term state pending, never missing or satisfied', () => {
    const src = 'Click here to open a new window'
    expect(termMatchState(src, 'ここをクリックして新しいウィンドウを開く', 'window', 'ウィンドウ')).toBe('pending')
    expect(termMatchState('新しいウィンドウを開く', 'Open a new window', 'ウィンドウ', 'window')).toBe('pending')
    expect(conceptMatchState(src, 'ここをクリックして新しいウィンドウを開く', ['window'], ['ウィンドウ', '窓'])).toBe('pending')
    expect(isTermApplied(src, 'ここをクリックして新しいウィンドウを開く', 'window', 'ウィンドウ')).toBeNull()
  })

  it('still knows a term absent from the source, or a target that has the term in plain sight', () => {
    expect(termMatchState('Open the file', 'ウィンドウを開く', 'window', 'ウィンドウ')).toBe('absent')
    // One synonym is found by the character rule alone (brackets on both
    // sides): enough for one source occurrence, whatever the other one counts.
    expect(conceptMatchState('Open a window', '「Window」を開く', ['window'], ['ウィンドウ', 'Window'])).toBe('satisfied')
    // Not enough for two: the other synonym may or may not cover the second.
    expect(conceptMatchState('A window, a window', '「Window」とウィンドウ', ['window'], ['ウィンドウ', 'Window'])).toBe('pending')
  })

  const term = (source_term: string, target_term: string): TermLookupResult => ({
    id: 1, concept_id: 1, source_term, target_term, mt_translation: '', status: 'approved', notes: '', domain: '',
    term_base_id: 1, term_base_name: 'tb', priority: 0,
  })

  it('draws no colored underline: the en source term is found, its ja target state is pending', () => {
    const ranges = termRanges('Click here to open a new window', [term('window', 'ウィンドウ')], 'ここをクリックして新しいウィンドウを開く')
    expect(ranges.map(r => [r.className, r.termState])).toEqual([['', 'pending']])
  })

  it('finds no ja source term, except as a pending range for the renderer', () => {
    const src = 'ここをクリックして新しいウィンドウを開く'
    const ja = [term('ウィンドウ', 'window')]
    expect(termRanges(src, ja, 'Open a new window')).toEqual([])
    const shown = termRanges(src, ja, 'Open a new window', { withPending: true })
    expect(shown.map(r => [src.slice(r.start, r.end), r.className, r.termState])).toEqual([['ウィンドウ', '', 'pending']])
  })

  it('offers no pending term on F8', () => {
    expect(getMissingTerms([term('window', 'ウィンドウ')], 'Open a new window', 'ここをクリックして新しいウィンドウを開く')).toEqual([])
    expect(getMissingTerms([term('window', 'ウィンドウ')], 'Open a new window', 'ウィンドウサイズを変更')).toEqual([])
    expect(getMissingTerms([term('ウィンドウ', 'window')], '新しいウィンドウを開く', 'Open a new')).toEqual([])
  })

  it('does not count the words of a no-space term yet', () => {
    expect(lookupWordCount('機械翻訳エンジン')).toBeNull()
    expect(lookupWordCount('reset your account password now')).toEqual({ words: 5, max: 4 })
  })

  it('tells subscribers once it is ready, and then answers', async () => {
    const onChange = vi.fn()
    const unsubscribe = subscribeWordSeg(onChange)
    await loadWordSegFromDisk()
    expect(isWordSegReady()).toBe(true)
    expect(onChange).toHaveBeenCalled()
    unsubscribe()
    expect(countWholeWords('ここをクリックして新しいウィンドウを開く', 'ウィンドウ')).toBe(1)
    expect(termMatchState('Click here to open a new window', 'ここをクリックして新しいウィンドウを開く', 'window', 'ウィンドウ')).toBe('satisfied')
    expect(getMissingTerms([term('window', 'ウィンドウ')], 'Open a new window', 'ウィンドウサイズを変更').map(m => m.at)).toEqual([11])
  })
})
