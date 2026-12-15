// Source and translation read in their language's direction: Arabic, Hebrew
// and the other right-to-left languages run right to left and start at the
// right edge, open or closed. The direction comes from the job's languages,
// not from the first letter, so an Arabic translation that opens with a Latin
// name still reads right to left. The row around the text never flips.

import { describe, it, expect, vi, afterEach } from 'vitest'
import { cleanup, screen } from '@testing-library/react'

// Stubs from web/src/lib/__mocks__: the real extensions need browser APIs jsdom lacks.
vi.mock('../lib/tiptap-spellcheck')
vi.mock('../lib/tiptap-whitespace')

import { renderSegmentRow, rowTranslation } from '../test/segment-row'

afterEach(cleanup)

const ARABIC = 'مرحبا بالعالم'
const HEBREW = 'שלום עולם'

/** The direction and language the element showing `el` declares. */
const dirOf = (el: Element) => el.closest('[dir]')?.getAttribute('dir')
const langOf = (el: Element) => el.closest('[lang]')?.getAttribute('lang')

describe('SegmentRow — text direction by language', () => {
  it('shows an Arabic translation right to left, beside an English source left to right', () => {
    renderSegmentRow({
      translation: rowTranslation({ target_language: 'ar', active_text: ARABIC }),
      isActive: false,
      targetLanguage: 'ar',
    })

    const target = screen.getByTestId('segment-target-box')
    expect(target.textContent).toBe(ARABIC)
    expect(dirOf(target)).toBe('rtl')
    expect(langOf(target)).toBe('ar')

    const source = screen.getByText('Hello world')
    expect(dirOf(source)).toBe('ltr')
    expect(langOf(source)).toBe('en')
  })

  it('shows a Hebrew source right to left, beside an English translation left to right', () => {
    renderSegmentRow({
      translation: rowTranslation({ target_language: 'en', active_text: 'Hello world' }),
      segment: { source_text: HEBREW },
      isActive: false,
      sourceLanguage: 'he',
      targetLanguage: 'en',
    })

    const source = screen.getByText(HEBREW)
    expect(dirOf(source)).toBe('rtl')
    expect(langOf(source)).toBe('he')

    const target = screen.getByTestId('segment-target-box')
    expect(dirOf(target)).toBe('ltr')
    expect(langOf(target)).toBe('en')
  })

  it('reads a regional code by its language', () => {
    renderSegmentRow({
      translation: rowTranslation({ target_language: 'ar-sa', active_text: ARABIC }),
      isActive: false,
      targetLanguage: 'ar-sa',
    })

    expect(dirOf(screen.getByTestId('segment-target-box'))).toBe('rtl')
  })

  it('repaints a closed row when its language changes', () => {
    const row = renderSegmentRow({
      translation: rowTranslation({ active_text: ARABIC }),
      isActive: false,
      targetLanguage: 'de',
    })
    expect(dirOf(screen.getByTestId('segment-target-box'))).toBe('ltr')

    row.rerender({ targetLanguage: 'ar' })

    expect(dirOf(screen.getByTestId('segment-target-box'))).toBe('rtl')
    expect(langOf(screen.getByTestId('segment-target-box'))).toBe('ar')
  })

  it('keeps the open editor right to left when the Arabic translation starts with a Latin name', () => {
    // The first strong letter is Latin: `dir="auto"` would make this line
    // left to right.
    renderSegmentRow({
      translation: rowTranslation({ target_language: 'ar', active_text: `Acme ${ARABIC}` }),
      isActive: true,
      targetLanguage: 'ar',
    })

    expect(screen.getByTestId('segment-editor').getAttribute('dir')).toBe('rtl')
    expect(langOf(screen.getByTestId('segment-editor-inner'))).toBe('ar')
    expect(dirOf(screen.getByTestId('active-source-text'))).toBe('ltr')
  })

  it('opens a Hebrew source right to left', () => {
    renderSegmentRow({
      translation: rowTranslation({ target_language: 'en', active_text: 'Hello world' }),
      segment: { source_text: HEBREW },
      isActive: true,
      sourceLanguage: 'he',
      targetLanguage: 'en',
    })

    expect(dirOf(screen.getByTestId('active-source-text'))).toBe('rtl')
    expect(screen.getByTestId('segment-editor').getAttribute('dir')).toBe('ltr')
  })

  it('keeps the English copy of an empty Arabic translation left to right', () => {
    renderSegmentRow({
      translation: rowTranslation({ target_language: 'ar', active_text: null }),
      isActive: false,
      targetLanguage: 'ar',
    })

    // "Click to translate" is English inside a right-to-left box: its own
    // direction keeps the words in order.
    const empty = screen.getByTestId('empty-target')
    expect(empty.getAttribute('dir')).toBe('ltr')
    expect(langOf(empty)).toBe('en')
    expect(dirOf(empty.parentElement!)).toBe('rtl')
  })

  it('leaves the row and the editor controls left to right', () => {
    renderSegmentRow({
      translation: rowTranslation({ target_language: 'ar', active_text: ARABIC }),
      isActive: true,
      targetLanguage: 'ar',
    })

    // Only the text flips: the cells, the action bar on the box and the
    // number and status columns keep the page's direction.
    const cell = document.querySelector('[data-translation-cell]')!
    expect(cell.closest('[dir="rtl"]')).toBeNull()
    expect(screen.getByTestId('segment-editor-actions').closest('[dir="rtl"]')).toBeNull()
  })
})
