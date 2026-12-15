import { describe, expect, it } from 'vitest'

import type { JobAnalysis } from '@/api/analyses'
import {
  NO_ANALYSIS_FILTERS,
  activeFilterCount,
  filterBreakdowns,
  shownUnits,
  togglePick,
} from './analysis-filters'

const row = (id: number, name: string, lang: string, deleted = false): JobAnalysis =>
  ({ id, job_id: deleted ? undefined : id, job_name_snapshot: name, target_language: lang }) as unknown as JobAnalysis

const ROWS = [
  row(1, 'Product-Manual.docx', 'de'),
  row(2, 'release-notes.txt', 'de', true),
  row(3, 'product-manual.docx', 'fr'),
]
const names = (rows: JobAnalysis[]) => rows.map(r => `${r.job_name_snapshot}/${r.target_language}`)

describe('filterBreakdowns', () => {
  it('no filter lets every row through', () => {
    expect(filterBreakdowns(ROWS, NO_ANALYSIS_FILTERS)).toHaveLength(3)
  })

  it('searches file names in any case, ignoring spaces around the text', () => {
    expect(names(filterBreakdowns(ROWS, { ...NO_ANALYSIS_FILTERS, q: '  MANUAL ' })))
      .toEqual(['Product-Manual.docx/de', 'product-manual.docx/fr'])
  })

  it('keeps only the picked languages', () => {
    expect(names(filterBreakdowns(ROWS, { ...NO_ANALYSIS_FILTERS, languages: ['fr'] })))
      .toEqual(['product-manual.docx/fr'])
  })

  it('"In the project" drops the files deleted after the run', () => {
    expect(names(filterBreakdowns(ROWS, { ...NO_ANALYSIS_FILTERS, files: 'in_project' })))
      .toEqual(['Product-Manual.docx/de', 'product-manual.docx/fr'])
  })

  it('"Deleted" keeps only the files deleted after the run', () => {
    expect(names(filterBreakdowns(ROWS, { ...NO_ANALYSIS_FILTERS, files: 'deleted' })))
      .toEqual(['release-notes.txt/de'])
  })

  it('the filters combine', () => {
    expect(names(filterBreakdowns(ROWS, { q: 'notes', languages: ['de'], units: [], files: 'in_project' }))).toEqual([])
  })
})

describe('shownUnits', () => {
  it('no pick shows all three; picks keep the fixed order, not the order picked', () => {
    expect(shownUnits([], false)).toEqual(['segments', 'words', 'characters'])
    expect(shownUnits(['characters', 'segments'], false)).toEqual(['segments', 'characters'])
  })

  it('weighted words show only for an analysis with weights', () => {
    expect(shownUnits([], true)).toEqual(['segments', 'words', 'characters', 'weighted_words'])
    expect(shownUnits(['weighted_words', 'words'], false)).toEqual(['words'])
  })
})

describe('activeFilterCount', () => {
  it('counts each filter that narrows something, and blank search as none', () => {
    expect(activeFilterCount({ ...NO_ANALYSIS_FILTERS, q: '   ' })).toBe(0)
    expect(activeFilterCount({ q: 'x', languages: ['de', 'fr'], units: ['words'], files: 'deleted' })).toBe(4)
  })
})

describe('togglePick', () => {
  it('adds a missing pick and removes a present one', () => {
    expect(togglePick(['de'], 'fr')).toEqual(['de', 'fr'])
    expect(togglePick(['de', 'fr'], 'de')).toEqual(['fr'])
  })
})
