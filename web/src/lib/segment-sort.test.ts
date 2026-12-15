import { describe, it, expect } from 'vitest'
import { inSortOrder, sortColumn, sortKeys, sortOrder, SORT_OPTIONS_BY_COLUMN, type SegmentSort } from './segment-sort'
import type { IndexRow } from './editor-index'

const row = (sourceRank: number, sourceLength: number, fileIdx = 0) => ({ sourceRank, sourceLength, fileIdx }) as IndexRow

// Sources by rank: 0 "apple", 1 "banana" (twice), 2 "cherry pie".
const rows = [row(1, 6), row(2, 10), row(0, 5), row(1, 6)]
const all = [0, 1, 2, 3]

const sortSegments = (indices: number[], rows: IndexRow[], sort: SegmentSort) =>
  inSortOrder(indices, sort === 'document' ? null : sortOrder(sortKeys(rows, sort)))

describe('sortSegments', () => {
  it('keeps document order', () => {
    expect(sortSegments(all, rows, 'document')).toEqual(all)
  })

  it('orders by source, the repetitions of a source together in file order', () => {
    expect(sortSegments(all, rows, 'source_asc')).toEqual([2, 0, 3, 1])
    expect(sortSegments(all, rows, 'source_desc')).toEqual([1, 0, 3, 2])
  })

  it('orders by source length, ties in file order', () => {
    expect(sortSegments(all, rows, 'length_asc')).toEqual([2, 0, 3, 1])
    expect(sortSegments(all, rows, 'length_desc')).toEqual([1, 0, 3, 2])
  })

  it('sorts within each file: the files keep their order and stay together', () => {
    // File 0 holds rows 0–1, file 1 rows 2–3; file 1's first row ranks first overall.
    const twoFiles = [row(2, 0, 0), row(1, 0, 0), row(0, 0, 1), row(3, 0, 1)]
    expect(sortSegments([0, 1, 2, 3], twoFiles, 'source_asc')).toEqual([1, 0, 2, 3])
    expect(sortSegments([0, 1, 2, 3], twoFiles, 'source_desc')).toEqual([0, 1, 3, 2])
  })

  it('keeps only the rows the filters kept, and leaves its input alone', () => {
    const kept = [1, 2, 3]
    expect(sortSegments(kept, rows, 'length_desc')).toEqual([1, 3, 2])
    expect(kept).toEqual([1, 2, 3])
  })

  it('keys a row by its file before its source', () => {
    expect(sortKeys(rows, 'document')).toEqual([])
    const twoFiles = [row(5, 0, 0), row(0, 0, 1)]
    expect(sortOrder(sortKeys(twoFiles, 'source_asc'))).toEqual([0, 1])
    expect(sortOrder(sortKeys(twoFiles, 'source_desc'))).toEqual([0, 1])
  })
})

// A translated row with an origin and a TM percentage.
const m = (origin: string, tmMatch: number | null, translationId: number | null = 1) =>
  ({ origin, tmMatch, translationId, fileIdx: 0 }) as IndexRow

describe('sort by match', () => {
  // 0: 99% fuzzy, 1: MT, 2: 100%, 3: 101% context, 4: APE, 5: untranslated,
  // 6: file import, 7: TM row with no stored percentage (exact), 8: 75% fuzzy.
  const matches = [
    m('tm', 99), m('mt', null), m('tm', 100), m('tm', 101), m('ape', null),
    m('', null, null), m('file_import', null), m('tm', null), m('tm', 75),
  ]
  const every = matches.map((_, i) => i)

  it('puts the highest match first, then APE, MT, file and no match', () => {
    expect(sortSegments(every, matches, 'match_desc')).toEqual([3, 2, 7, 0, 8, 4, 1, 6, 5])
  })

  it('puts the lowest match first, the rows without a percentage still last', () => {
    expect(sortSegments(every, matches, 'match_asc')).toEqual([8, 0, 2, 7, 3, 4, 1, 6, 5])
  })
})

describe('sort by translation', () => {
  const t = (targetRank: number, fileIdx = 0) => ({ targetRank, fileIdx }) as IndexRow
  // Ranks: 0 "Apfel", 1 "Birne" (twice), 2 "Kirsche"; -1 no text.
  const targets = [t(1), t(-1), t(2), t(0), t(1)]

  it('orders A–Z and Z–A, rows without text last either way', () => {
    expect(sortSegments([0, 1, 2, 3, 4], targets, 'target_asc')).toEqual([3, 0, 4, 2, 1])
    expect(sortSegments([0, 1, 2, 3, 4], targets, 'target_desc')).toEqual([2, 0, 4, 3, 1])
  })

  it('sorts within each file', () => {
    const twoFiles = [t(-1, 0), t(3, 0), t(0, 1), t(2, 1)]
    expect(sortSegments([0, 1, 2, 3], twoFiles, 'target_desc')).toEqual([1, 0, 3, 2])
  })
})

describe('sort columns', () => {
  it('gives each sort the column whose header owns it', () => {
    for (const [column, options] of Object.entries(SORT_OPTIONS_BY_COLUMN)) {
      expect(options[0].value).toBe('document')
      for (const o of options.slice(1)) expect(sortColumn(o.value)).toBe(column)
    }
    expect(sortColumn('document')).toBeNull()
  })
})
