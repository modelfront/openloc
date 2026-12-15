// The word segmenter loads after the editor opens. Until then a term in text
// written without spaces shows no state; once it loads, the open row repaints
// its source underline and offers the term while typing, although no prop
// changed: SegmentRow is memoized, so only its own subscription to the loader
// can bring the new state in.

import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { act, cleanup, screen, waitFor } from '@testing-library/react'
import type { Editor } from '@tiptap/core'
import type { TermLookupResult } from '../api'

vi.mock('../lib/tiptap-spellcheck')
vi.mock('../lib/tiptap-whitespace')
// The glossary has "window" ↔ "ウィンドウ" both ways; the lookup answers by
// the source language.
const { termFor } = vi.hoisted(() => ({
  termFor: (sourceLanguage: string): TermLookupResult => ({
    id: 1, concept_id: 1, mt_translation: '', status: 'approved', notes: '', domain: '',
    term_base_id: 1, term_base_name: 'TB', priority: 0,
    ...(sourceLanguage === 'ja'
      ? { source_term: 'ウィンドウ', target_term: 'window' }
      : { source_term: 'window', target_term: 'ウィンドウ' }),
  }),
}))
vi.mock('../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api')>()
  return {
    ...actual,
    lookupTerms: vi.fn(async (_projectId: number, sourceLanguage: string) => [termFor(sourceLanguage)]),
    runTranslationQA: vi.fn().mockResolvedValue([]),
  }
})

// Each test gets its own loader, not loaded yet: the modules are imported
// afresh, so one test loading the segmenter leaves the next one's alone.
let row: typeof import('../test/segment-row')
let loadWordSegFromDisk: () => Promise<void>
let isWordSegReady: () => boolean

/** The source underline of the open row. */
const underline = () => screen.getByTestId('active-source-text').querySelector<HTMLElement>('[data-term-state]')

/** Types into the open row like a user: the text-input handlers see each
 *  character first, as on a real key press. */
function typeLikeUser(text: string) {
  const { view } = (document.querySelector('.ProseMirror') as HTMLElement & { editor: Editor }).editor
  act(() => {
    for (const ch of text) {
      const { from, to } = view.state.selection
      const insert = () => view.state.tr.insertText(ch, from, to)
      if (!view.someProp('handleTextInput', f => f(view, from, to, ch, insert))) view.dispatch(insert())
    }
  })
}

beforeEach(async () => {
  vi.resetModules()
  row = await import('../test/segment-row')
  ;({ loadWordSegFromDisk } = await import('../test/wordseg'))
  ;({ isWordSegReady } = await import('../lib/word-boundary'))
  // The row asks for the segmenter itself (its text has no-space letters);
  // hold that download so the test decides when the segmenter is ready.
  vi.spyOn(globalThis, 'fetch').mockReturnValue(new Promise<Response>(() => {}))
})

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

describe('SegmentRow — terms in text without spaces', () => {
  it('shows no term state until the segmenter loads, then repaints the open row', async () => {
    row.renderSegmentRow({
      translation: row.rowTranslation({ active_text: 'ここをクリックして新しいウィンドウを開く', target_language: 'ja' }),
      segment: { source_text: 'Click here to open a new window' },
      projectId: 5,
      targetLanguage: 'ja',
    })
    await waitFor(() => expect(underline()).not.toBeNull())
    expect(isWordSegReady()).toBe(false)
    expect(underline()).toHaveAttribute('data-term-state', 'pending')
    expect(underline()).toHaveTextContent('window')
    // No color while pending: neither green nor red.
    expect(underline()!.className).toBe('')
    // The download starts once the small chunk that names the file is in.
    await waitFor(() => expect(vi.mocked(fetch).mock.calls.some(([url]) => String(url).includes('wordseg'))).toBe(true))

    await loadWordSegFromDisk()

    await waitFor(() => expect(underline()).toHaveAttribute('data-term-state', 'satisfied'))
    expect(underline()!.className).toContain('decoration-green-500')
  })

  // The terms to complete are worked out once per row; the segmenter loading
  // must work them out again, or a ja source term is never offered.
  it('offers a term of a ja source while typing once the segmenter loads', async () => {
    row.renderSegmentRow({
      translation: row.rowTranslation({ active_text: '', target_language: 'en' }),
      segment: { source_text: '新しいウィンドウを開く' },
      projectId: 5,
      sourceLanguage: 'ja',
      targetLanguage: 'en',
      termSuggestions: true,
    })
    // The term is looked up while the segmenter is not loaded.
    await waitFor(() => expect(underline()).toHaveAttribute('data-term-state', 'pending'))
    expect(isWordSegReady()).toBe(false)

    await loadWordSegFromDisk()
    await waitFor(() => expect(underline()).toHaveAttribute('data-term-state', 'missing'))

    typeLikeUser('win')
    const options = await screen.findAllByTestId('term-suggest-option')
    expect(options.map(o => o.textContent)).toEqual(['windowウィンドウ'])
  })
})
