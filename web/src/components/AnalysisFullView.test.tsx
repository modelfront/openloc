import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

vi.mock('@/api', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api')>()),
  listLanguages: vi.fn().mockResolvedValue([{ code: 'de', name: 'German' }, { code: 'fr', name: 'French' }]),
}))

import type { JobAnalysis } from '../api/analyses'
import { AnalysisFullView } from './AnalysisFullView'
import { mockVirtualViewport } from '@/test/virtual-viewport'
import { analysisRow } from '@/test/fixtures/analysis'

const row = (id: number, name: string, lang: string, words: number, deleted = false): JobAnalysis =>
  analysisRow({ id, job_id: deleted ? undefined : id, job_name_snapshot: name, target_language: lang, new_words: words })

const ROWS = [
  row(1, 'manual.docx', 'de', 30),
  row(2, 'old-notes.txt', 'de', 7, true),
  row(3, 'manual.docx', 'fr', 50),
  row(4, 'faq.txt', 'fr', 4),
]

/** Each body row as "first cell / language", and the Total words count of the last row. */
function table() {
  const rows = screen.getAllByRole('row').filter(r => within(r).queryAllByRole('cell').length > 0)
  const cells = (r: HTMLElement) => within(r).getAllByRole('cell')
  return {
    rows: rows.map(r => `${cells(r)[0].textContent}/${cells(r)[1].textContent}`),
    // The last column group is Total; with every unit shown, Words is its second column.
    lastTotalWords: (() => {
      const last = cells(rows.at(-1)!)
      return last[last.length - 2].childNodes[0]?.textContent
    })(),
  }
}

beforeEach(() => {
  mockVirtualViewport(1200, 800)
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={qc}><AnalysisFullView breakdowns={ROWS} /></QueryClientProvider>)
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

describe('AnalysisFullView filters', () => {
  it('starts with every row and the all-languages total', () => {
    expect(table().rows).toEqual([
      'manual.docx/de', 'old-notes.txt(deleted)/de', 'Total/de',
      'manual.docx/fr', 'faq.txt/fr', 'Total/fr',
      'Total, all languages/',
    ])
    expect(table().lastTotalWords).toBe('91')
  })

  it('search narrows to matching file names, and the totals count only those', () => {
    fireEvent.change(screen.getByRole('textbox', { name: 'Search files' }), { target: { value: 'MANUAL' } })
    expect(table().rows).toEqual(['manual.docx/de', 'Total/de', 'manual.docx/fr', 'Total/fr', 'Total, all languages/'])
    expect(table().lastTotalWords).toBe('80')
  })

  it('Language keeps the picked languages; one language left drops the all-languages row', async () => {
    fireEvent.click(screen.getByTestId('analysis-filter-language'))
    fireEvent.click(await screen.findByTestId('analysis-filter-language-fr'))
    expect(screen.getByTestId('analysis-filter-language')).toHaveTextContent('FR')
    expect(table().rows).toEqual(['manual.docx/fr', 'faq.txt/fr', 'Total/fr'])
    expect(table().lastTotalWords).toBe('54')
  })

  it('the Language chip lists the picks in the options\' order, not the order clicked', async () => {
    fireEvent.click(screen.getByTestId('analysis-filter-language'))
    fireEvent.click(await screen.findByTestId('analysis-filter-language-fr'))
    fireEvent.click(screen.getByTestId('analysis-filter-language-de'))
    expect(screen.getByTestId('analysis-filter-language')).toHaveTextContent('DE, FR')
  })

  it('Unit shows only the picked units under every band', async () => {
    fireEvent.click(screen.getByTestId('analysis-filter-unit'))
    fireEvent.click(await screen.findByTestId('analysis-filter-unit-words'))
    expect(screen.getByTestId('analysis-filter-unit')).toHaveTextContent('Words')
    expect(screen.getAllByRole('columnheader', { name: 'Words' })).toHaveLength(7)
    expect(screen.queryByRole('columnheader', { name: 'Segments' })).toBeNull()
  })

  it('Files offers All, In the project and Deleted', async () => {
    fireEvent.click(screen.getByTestId('analysis-filter-files'))
    await screen.findByTestId('analysis-filter-files-deleted')
    expect(screen.getAllByTestId(/^analysis-filter-files-/).map(o => o.textContent)).toEqual(['All', 'In the project', 'Deleted'])
  })

  it('Files "In the project" hides files deleted after the run, and their counts', async () => {
    fireEvent.click(screen.getByTestId('analysis-filter-files'))
    fireEvent.click(await screen.findByTestId('analysis-filter-files-in_project'))
    expect(screen.getByTestId('analysis-filter-files')).toHaveTextContent('In the project')
    expect(table().rows).not.toContain('old-notes.txt(deleted)/de')
    expect(table().lastTotalWords).toBe('84')
  })

  it('Files "Deleted" shows only the deleted files, and totals only them', async () => {
    fireEvent.click(screen.getByTestId('analysis-filter-files'))
    fireEvent.click(await screen.findByTestId('analysis-filter-files-deleted'))
    expect(table().rows).toEqual(['old-notes.txt(deleted)/de', 'Total/de'])
    expect(table().lastTotalWords).toBe('7')
  })

  it('Clear filters brings every row back', async () => {
    fireEvent.change(screen.getByRole('textbox', { name: 'Search files' }), { target: { value: 'faq' } })
    fireEvent.click(screen.getByTestId('analysis-filter-files'))
    fireEvent.click(await screen.findByTestId('analysis-filter-files-in_project'))
    fireEvent.click(screen.getByTestId('analysis-filter-clear'))
    expect(table().rows).toHaveLength(7)
    expect(screen.getByRole('textbox', { name: 'Search files' })).toHaveValue('')
  })

  it('the Totals button hides every Total row, and Clear filters leaves it off', () => {
    const totals = () => screen.getByTestId('analysis-show-totals')
    expect(totals()).toHaveAttribute('aria-pressed', 'true')
    fireEvent.click(totals())
    expect(table().rows).toEqual(['manual.docx/de', 'old-notes.txt(deleted)/de', 'manual.docx/fr', 'faq.txt/fr'])

    fireEvent.change(screen.getByRole('textbox', { name: 'Search files' }), { target: { value: 'faq' } })
    fireEvent.click(screen.getByTestId('analysis-filter-clear'))
    expect(totals()).toHaveAttribute('aria-pressed', 'false')
    expect(table().rows).toHaveLength(4)

    fireEvent.click(totals())
    expect(table().rows).toHaveLength(7)
  })

  it('says so when nothing matches', () => {
    fireEvent.change(screen.getByRole('textbox', { name: 'Search files' }), { target: { value: 'nothing-like-this' } })
    expect(screen.getByText('No files match the filters.')).toBeInTheDocument()
  })
})
