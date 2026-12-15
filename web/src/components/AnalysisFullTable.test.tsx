import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, within } from '@testing-library/react'

import type { JobAnalysis } from '../api/analyses'
import { AnalysisFullTable, fullTableRows, languageWidth } from './AnalysisFullTable'
import { mockVirtualViewport } from '@/test/virtual-viewport'
import { analysisRow, fuzzyBand, orgBands } from '@/test/fixtures/analysis'

const row = (id: number, name: string, lang: string, counts: Record<string, unknown>): JobAnalysis =>
  analysisRow({ id, job_id: id, job_name_snapshot: name, target_language: lang, ...counts })

const ROWS = [
  row(1, 'a.docx', 'de', {
    new_segments: 3, new_words: 30, new_characters: 300, new_words_auto_approved: 10,
    tm_100_segments: 1, tm_100_words: 7, tm_100_characters: 70, tm_100_words_auto_approved: 7,
  }),
  row(2, 'b.docx', 'fr', { new_segments: 9, new_words: 90, new_characters: 900 }),
  row(3, 'c.docx', 'de', { new_segments: 1, new_words: 5, new_characters: 50, new_words_auto_approved: 2 }),
]

// Columns in order: File, Language, then Segments / Words / Characters under
// each of the six bands and under Total.
const BANDS = ['Repetitions', 'New', '65–84%', '85–99%', '100%', '101%', 'Total']
const col = (band: string, metric: 'Segments' | 'Words' | 'Characters') =>
  2 + BANDS.indexOf(band) * 3 + ['Segments', 'Words', 'Characters'].indexOf(metric)

/** The body rows, by the text of their first cell. */
function bodyRows() {
  return screen.getAllByRole('row').filter(r => within(r).queryAllByRole('cell').length > 0)
}
const cells = (r: HTMLElement) => within(r).getAllByRole('cell')
/** A cell's count, without its auto-approved line. */
const count = (cell: HTMLElement) => cell.childNodes[0]?.textContent
const autoApproved = (cell: HTMLElement) => cell.querySelector('div')?.textContent ?? null

beforeEach(() => { mockVirtualViewport(1200, 800) })
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

describe('AnalysisFullTable', () => {
  it('heads every band and the Total with Segments, Words and Characters', () => {
    render(<AnalysisFullTable breakdowns={ROWS} />)
    for (const band of BANDS) {
      expect(screen.getByRole('columnheader', { name: band })).toHaveAttribute('colspan', '3')
    }
    expect(screen.getAllByRole('columnheader', { name: 'Segments' })).toHaveLength(7)
    expect(screen.getAllByRole('columnheader', { name: 'Words' })).toHaveLength(7)
    expect(screen.getAllByRole('columnheader', { name: 'Characters' })).toHaveLength(7)
  })

  it("heads the fuzzy bands with the analysis's own ranges", () => {
    const custom = [row(1, 'a.docx', 'de', { fuzzy_bands: [fuzzyBand(90, 99, { words: 12 }), fuzzyBand(70, 89)] })]
    render(<AnalysisFullTable breakdowns={custom} />)
    for (const band of ['90–99%', '70–89%']) {
      expect(screen.getByRole('columnheader', { name: band })).toHaveAttribute('colspan', '3')
    }
    expect(screen.queryByRole('columnheader', { name: '85–99%' })).toBeNull()
    expect(screen.getAllByRole('columnheader', { name: 'Words' })).toHaveLength(7)
  })

  it('the language column has no visible name, only one for screen readers', () => {
    render(<AnalysisFullTable breakdowns={ROWS} />)
    const header = screen.getByRole('columnheader', { name: 'Language' })
    expect(header.querySelector('.sr-only')).toHaveTextContent('Language')
  })

  it("shows a file's three counts side by side, each with its auto-approved part", () => {
    render(<AnalysisFullTable breakdowns={ROWS} />)
    const a = cells(bodyRows().find(r => within(r).queryByText('a.docx'))!)
    expect(count(a[col('New', 'Segments')])).toBe('3')
    expect(count(a[col('New', 'Words')])).toBe('30')
    expect(autoApproved(a[col('New', 'Words')])).toBe('10 auto-approved')
    expect(count(a[col('New', 'Characters')])).toBe('300')
    expect(autoApproved(a[col('New', 'Characters')])).toBeNull()
    // The row's Total adds every band.
    expect(count(a[col('Total', 'Words')])).toBe('37')
    expect(autoApproved(a[col('Total', 'Words')])).toBe('17 auto-approved')
    expect(count(a[col('Total', 'Characters')])).toBe('370')
  })

  it("ends each language's files with that language's totals", () => {
    render(<AnalysisFullTable breakdowns={ROWS} />)
    const rows = bodyRows()
    expect(rows.map(r => [cells(r)[0].textContent, cells(r)[1].textContent])).toEqual([
      ['a.docx', 'de'], ['c.docx', 'de'], ['Total', 'de'],
      ['b.docx', 'fr'], ['Total', 'fr'],
      ['Total, all languages', ''],
    ])
    const de = cells(rows[2])
    expect(count(de[col('New', 'Words')])).toBe('35')
    expect(autoApproved(de[col('New', 'Words')])).toBe('12 auto-approved')
    expect(count(de[col('Total', 'Segments')])).toBe('5')
    const fr = cells(rows[4])
    expect(count(fr[col('Total', 'Characters')])).toBe('900')
  })

  it('the last row adds up every language, with their auto-approved parts', () => {
    render(<AnalysisFullTable breakdowns={ROWS} />)
    const all = cells(bodyRows().at(-1)!)
    expect(all[0]).toHaveTextContent('Total, all languages')
    expect(count(all[col('New', 'Words')])).toBe('125')
    expect(autoApproved(all[col('New', 'Words')])).toBe('12 auto-approved')
    expect(count(all[col('Total', 'Words')])).toBe('132')
    expect(count(all[col('Total', 'Segments')])).toBe('14')
  })

  it('with one language there is no all-languages row: it would repeat that language\'s Total', () => {
    render(<AnalysisFullTable breakdowns={ROWS.filter(r => r.target_language === 'de')} />)
    expect(bodyRows().map(r => cells(r)[0].textContent)).toEqual(['a.docx', 'c.docx', 'Total'])
  })

  it('shows only the units given, under every band and the Total', () => {
    render(<AnalysisFullTable breakdowns={ROWS} units={['words']} />)
    expect(screen.getAllByRole('columnheader', { name: 'Words' })).toHaveLength(7)
    expect(screen.queryByRole('columnheader', { name: 'Segments' })).toBeNull()
    expect(screen.queryByRole('columnheader', { name: 'Characters' })).toBeNull()
    // File, the language, then one Words column per band and the Total.
    const a = cells(bodyRows()[0])
    expect(a).toHaveLength(2 + 7)
    expect(count(a[2 + BANDS.indexOf('New')])).toBe('30')
  })

  it('starts with a Weight row while Weighted words shows, and only then', () => {
    const weights = orgBands({ tm_100: 20, new: 100, qe: 30 })
    render(<AnalysisFullTable breakdowns={ROWS} units={['words', 'weighted_words']} weights={weights} />)
    const first = cells(bodyRows()[0])
    expect(first[0]).toHaveTextContent(/^Weight$/)
    // Each band's weight sits in its Weighted words column; its Words column stays empty.
    expect(first[2 + 2 * BANDS.indexOf('New')]).toHaveTextContent(/^$/)
    expect(first[2 + 2 * BANDS.indexOf('New') + 1]).toHaveTextContent(/^100%$/)
    expect(screen.getByTestId('analysis-full-weight-tm_100')).toHaveTextContent(/^20%$/)
    expect(screen.queryByTestId('analysis-full-weight-total')).toBeNull()
    cleanup()
    render(<AnalysisFullTable breakdowns={ROWS} units={['words']} weights={weights} />)
    expect(screen.queryByTestId('analysis-full-weight-new')).toBeNull()
  })

  it('keeps the file and language columns in place while the counts scroll sideways', () => {
    render(<AnalysisFullTable breakdowns={ROWS} />)
    const first = cells(bodyRows()[0])
    expect(first[0]).toHaveClass('sticky', 'left-0')
    expect(first[1]).toHaveClass('sticky', 'left-[240px]')
    // The minimum width holds on every screen, so the table scrolls rather
    // than squeezing 21 count columns.
    const box = screen.getByTestId('analysis-full-table').querySelector<HTMLElement>('[style*="--table-min-width"]')!
    expect(box).toHaveClass('min-w-(--table-min-width)')
    expect(box.style.getPropertyValue('--table-min-width')).toBe(`${240 + 40 + 21 * 120}px`)
  })

  it('the language column fits its longest code, and no wider', () => {
    // Two-letter codes get the 40px floor.
    expect(languageWidth(fullTableRows(ROWS))).toBe(40)
    // A long code widens it enough to show in full: 7 characters of 7.5px, plus padding.
    const long = fullTableRows([...ROWS, row(9, 'd.docx', 'zh-hant', {})])
    expect(languageWidth(long)).toBe(Math.ceil(7 * 7.5) + 16)
  })

  it('says so when there are no rows', () => {
    render(<AnalysisFullTable breakdowns={[]} />)
    expect(screen.getByText('No breakdown rows.')).toBeInTheDocument()
  })
})
