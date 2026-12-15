import { describe, expect, it } from 'vitest'

import { analysisBands, countOf, rowsByLanguage, type JobAnalysis } from './analyses'
import { analysisRow, fuzzyBand } from '@/test/fixtures/analysis'

const row = (id: number, lang: string, counts: Record<string, unknown>): JobAnalysis =>
  analysisRow({ id, job_id: id, job_name_snapshot: `f${id}`, target_language: lang, ...counts })

const a = row(1, 'de', {
  new_segments: 3, new_words: 30, new_characters: 300,
  new_words_auto_approved: 10,
  tm_100_segments: 1, tm_100_words: 7, tm_100_characters: 70,
  tm_100_words_auto_approved: 7,
  tm_100_weighted_words: 999,
})
const b = row(2, 'de', { new_words: 5, new_words_auto_approved: 2 })

describe('countOf', () => {
  it('reads one band in the chosen metric, with its auto-approved part', () => {
    expect(countOf([a], 'new', 'words')).toEqual({ total: 30, autoApproved: 10 })
    expect(countOf([a], 'new', 'segments')).toEqual({ total: 3, autoApproved: 0 })
    expect(countOf([a], 'tm_100', 'characters')).toEqual({ total: 70, autoApproved: 0 })
  })

  it("'total' adds up every band, and never the weighted words", () => {
    expect(countOf([a], 'total', 'words')).toEqual({ total: 37, autoApproved: 17 })
  })

  it('adds up the rows given, as a language totals row does', () => {
    expect(countOf([a, b], 'new', 'words')).toEqual({ total: 35, autoApproved: 12 })
    expect(countOf([a, b], 'total', 'words')).toEqual({ total: 42, autoApproved: 19 })
  })

  it('a band the row has no numbers for counts zero', () => {
    expect(countOf([b], 'fuzzy_65', 'words')).toEqual({ total: 0, autoApproved: 0 })
    expect(countOf([b], 'fuzzy_50', 'words')).toEqual({ total: 0, autoApproved: 0 })
  })

  // The fuzzy bands are the row's own; the fixed tm_85_99 and tm_65_84
  // columns are never read, so a band is not counted twice.
  const custom = row(3, 'de', {
    new_words: 1,
    tm_85_99_words: 500,
    fuzzy_bands: [fuzzyBand(95, 99, { words: 20, words_auto_approved: 4 }), fuzzyBand(70, 94, { words: 30 })],
  })

  it('reads a fuzzy band from the row\'s own bands', () => {
    expect(countOf([custom], 'fuzzy_95', 'words')).toEqual({ total: 20, autoApproved: 4 })
    expect(countOf([custom], 'fuzzy_70', 'words')).toEqual({ total: 30, autoApproved: 0 })
  })

  it("'total' adds every fuzzy band once, and never the fixed fuzzy columns", () => {
    expect(countOf([custom], 'total', 'words')).toEqual({ total: 51, autoApproved: 4 })
  })

  it('reads weighted words from the fixed columns and the fuzzy bands', () => {
    const weighted = row(4, 'de', {
      new_weighted_words: 9, new_weighted_words_auto_approved: 2, tm_100_weighted_words: 3,
      fuzzy_bands: [fuzzyBand(85, 99, { weighted_words: 5, weighted_words_auto_approved: 1 })],
    })
    expect(countOf([weighted], 'new', 'weighted_words')).toEqual({ total: 9, autoApproved: 2 })
    expect(countOf([weighted], 'fuzzy_85', 'weighted_words')).toEqual({ total: 5, autoApproved: 1 })
    expect(countOf([weighted], 'total', 'weighted_words')).toEqual({ total: 17, autoApproved: 3 })
  })
})

describe('analysisBands', () => {
  it('lists the bands lowest first, with the analysis\'s fuzzy bands between New and 100%', () => {
    const custom = row(1, 'de', { fuzzy_bands: [fuzzyBand(95, 99), fuzzyBand(75, 94), fuzzyBand(50, 74)] })
    expect(analysisBands([custom]).map(b => b.label)).toEqual(['Repetitions', 'New', '50–74%', '75–94%', '95–99%', '100%', '101%'])
    expect(analysisBands([custom]).map(b => b.id)).toEqual(['repetitions', 'new', 'fuzzy_50', 'fuzzy_75', 'fuzzy_95', 'tm_100', 'tm_101'])
  })
})

describe('rowsByLanguage', () => {
  it('groups by target language in the order the languages first appear', () => {
    const fr = row(3, 'fr', {})
    expect(rowsByLanguage([a, fr, b])).toEqual([['de', [a, b]], ['fr', [fr]]])
  })
})
