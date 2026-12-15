// The Match column on repetition rows. A repetition source whose text came
// from TM keeps its match percentage, with an arrow for "confirming this
// copies it on"; other sources show →R, and later repetitions show ⇢R, or
// ⇢ and the percentage when their text came from a TM.
// A match a person has since edited keeps its percentage in an outline chip.

import { describe, it, expect, vi, afterEach } from 'vitest'
import { cleanup, fireEvent, screen } from '@testing-library/react'

// Stubs from web/src/lib/__mocks__: the real extensions need browser APIs jsdom lacks.
vi.mock('../lib/tiptap-spellcheck')
vi.mock('../lib/tiptap-whitespace')

import { renderSegmentRow, rowTranslation } from '../test/segment-row'

const fromTM = (percent: number) => rowTranslation({
  status: 'approved',
  origin: { translation_origin: 'tm', valid: true },
  tm_match_percent: percent,
})

afterEach(cleanup)

describe('SegmentRow — Match chip on repetitions', () => {
  it('shows the TM percentage with an arrow on a repetition source from TM', () => {
    renderSegmentRow({ translation: fromTM(98), isActive: false, isRepetitionSource: true })

    const chip = screen.getByTestId('repetition-source-badge')
    expect(chip.textContent).toBe('98%→')
    expect(chip.className).toContain('bg-amber-100')
    expect(chip.getAttribute('aria-label')).toMatch(/fuzzy TM match/i)
    expect(chip.getAttribute('aria-label')).toMatch(/source of repetitions/i)
    expect(screen.queryByText('→R')).toBeNull()
  })

  it('keeps the exact-match wording for a 100% source', () => {
    renderSegmentRow({ translation: fromTM(100), isActive: false, isRepetitionSource: true })

    const chip = screen.getByTestId('repetition-source-badge')
    expect(chip.textContent).toBe('100%→')
    expect(chip.className).toContain('bg-emerald-100')
    expect(chip.getAttribute('aria-label')).toMatch(/exact \(100%\) TM match/i)
  })

  it('shows →R on a repetition source that came from MT', () => {
    renderSegmentRow({
      translation: rowTranslation({ origin: { translation_origin: 'mt', valid: true } }),
      isActive: false,
      isRepetitionSource: true,
    })

    expect(screen.getByTestId('repetition-source-badge').textContent).toBe('→R')
    expect(screen.queryByText('MT')).toBeNull()
  })

  it('shows the TM percentage OpenLoc found on a later repetition', () => {
    renderSegmentRow({ translation: fromTM(98), isActive: false, isRepetition: true })

    const chip = screen.getByTestId('repetition-badge')
    expect(chip.textContent).toBe('⇢98%')
    expect(chip.getAttribute('aria-label')).toMatch(/same source appears in an earlier segment/i)
  })

  it('outlines a later repetition whose TM text a copy has since replaced', () => {
    // Copying a confirmed translation onto a repetition marks its match
    // edited when the text differs.
    renderSegmentRow({ translation: { ...fromTM(98), origin_edited: true }, isActive: false, isRepetition: true })

    const chip = screen.getByTestId('repetition-badge')
    expect(chip.textContent).toBe('⇢98%')
    expect(chip.className).toContain('bg-transparent')
  })

  it('shows ⇢R on a later repetition without a TM match', () => {
    renderSegmentRow({ translation: { ...fromTM(98), origin: { translation_origin: 'mt', valid: true }, tm_match_percent: null }, isActive: false, isRepetition: true })

    expect(screen.getByTestId('repetition-badge').textContent).toBe('⇢R')
  })

  it('shows the percentage a bilingual file recorded on a later repetition', () => {
    renderSegmentRow({ translation: { ...fromTM(100), match_from_file: true }, isActive: false, isRepetition: true })

    const chip = screen.getByTestId('repetition-badge')
    expect(chip.textContent).toBe('⇢100%')
    expect(chip.className).toContain('bg-emerald-100')
    expect(chip.getAttribute('aria-label')).toMatch(/exact \(100%\) TM match/i)
    expect(chip.getAttribute('aria-label')).toMatch(/same source appears in an earlier segment/i)
  })

  it('outlines a file-recorded repetition match a person has since edited', () => {
    renderSegmentRow({ translation: { ...fromTM(78), match_from_file: true, origin_edited: true }, isActive: false, isRepetition: true })

    const chip = screen.getByTestId('repetition-badge')
    expect(chip.textContent).toBe('⇢78%')
    expect(chip.className).toContain('bg-transparent')
  })
})

describe('SegmentRow — Match chip on an edited match', () => {
  it('keeps the percentage of an edited TM match, in outline', () => {
    renderSegmentRow({ translation: { ...fromTM(81), origin_edited: true }, isActive: false })

    const chip = screen.getByText('81%')
    expect(chip.className).toContain('bg-transparent')
    expect(chip.className).toContain('ring-amber-200')
    expect(chip.getAttribute('aria-label')).toMatch(/fuzzy TM match, edited since/i)
  })

  it('fills an unedited TM match', () => {
    renderSegmentRow({ translation: fromTM(100), isActive: false })

    const chip = screen.getByText('100%')
    expect(chip.className).toContain('bg-emerald-100')
    expect(chip.className).not.toContain('bg-transparent')
    expect(chip.getAttribute('aria-label')).not.toMatch(/edited/i)
  })

  it('outlines an edited MT segment', () => {
    renderSegmentRow({
      translation: rowTranslation({ origin: { translation_origin: 'mt', valid: true }, origin_edited: true }),
      isActive: false,
    })

    const chip = screen.getByText('MT')
    expect(chip.className).toContain('bg-transparent')
    expect(chip.getAttribute('aria-label')).toMatch(/edited since/i)
  })
})

describe('SegmentRow — Match chip on a match that took placeables', () => {
  it('marks a TM match that took the segment\'s placeables or terms, and says so', () => {
    renderSegmentRow({ translation: { ...fromTM(90), tm_placeables_replaced: 2 }, isActive: false })

    const chip = screen.getByText('90%')
    expect(chip.getAttribute('data-adapted')).toBe('true')
    expect(chip.querySelector('svg')).not.toBeNull()
    expect(chip.getAttribute('aria-label')).toMatch(/fuzzy TM match\. .*terms taken from this segment/i)
  })

  it('writes both sentences on a repetition source, marked or not', () => {
    renderSegmentRow({ translation: fromTM(90), isActive: false, isRepetitionSource: true })
    expect(screen.getByTestId('repetition-source-badge').getAttribute('aria-label'))
      .toMatch(/^Fuzzy TM match\. Source of repetitions/)
    cleanup()

    renderSegmentRow({ translation: { ...fromTM(90), tm_placeables_replaced: 1 }, isActive: false, isRepetitionSource: true })
    expect(screen.getByTestId('repetition-source-badge').getAttribute('aria-label'))
      .toMatch(/^Fuzzy TM match\. Numbers, .*from this segment\. Source of repetitions/)
  })

  it('leaves a plain TM match unmarked', () => {
    renderSegmentRow({ translation: fromTM(90), isActive: false })

    const chip = screen.getByText('90%')
    expect(chip.getAttribute('data-adapted')).toBeNull()
    expect(chip.querySelector('svg')).toBeNull()
  })
})

describe('SegmentRow — Match chip hover text', () => {
  it('opens the app tooltip, not a delayed native title', async () => {
    renderSegmentRow({ translation: { ...fromTM(100), match_from_file: true }, isActive: false, isRepetition: true })

    const chip = screen.getByTestId('repetition-badge')
    expect(chip.getAttribute('title')).toBeNull()
    fireEvent.focus(chip)
    expect(await screen.findByText('Exact (100%) TM match. Repetition — the same source appears in an earlier segment')).toBeTruthy()
  })

  // A click must leave focus where it was: on a read-only row the grid's
  // arrow keys and Tab only move between segments while nothing has focus.
  it('takes no focus from a mouse press, only from the keyboard', () => {
    renderSegmentRow({ translation: fromTM(98), isActive: false, isRepetition: true })

    const chip = screen.getByTestId('repetition-badge')
    expect(fireEvent.mouseDown(chip)).toBe(false)
    expect(chip.getAttribute('tabindex')).toBe('0')
  })
})
