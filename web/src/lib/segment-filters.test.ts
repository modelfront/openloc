import { describe, it, expect } from 'vitest'
import { activeFilterGroups, countByDisplayStatus, filterSegments, isEditFilterActive, isFilterActive, isMoreFilterActive, DEFAULT_FILTERS, type QAFilter, type RepetitionFilter, type RowEdit, type SegmentFilters } from './segment-filters'
import { getRegexError } from './text-search'
import { REPETITION_REPEAT, REPETITION_SOURCE, type IndexRow } from './editor-index'

function row(segmentId: number, translationId: number | null, over: Partial<IndexRow> = {}): IndexRow {
  return {
    segmentId, translationId, position: segmentId - 1, subPosition: 0, joinsNext: false, joinsNextParagraph: false, wordCount: 2,
    status: 'needs_review', hasText: false, stepEdited: false, predicted: false, origin: '', tmMatch: null,
    locked: false, inFlight: '', confirmedVia: '', qeNoteHead: '', hasNotes: false, repetition: 0, fileIdx: 0, sourceRank: 0, sourceLength: 0, targetRank: 0, ...over,
  }
}

// translation IDs: seg 1 → 10, seg 2 → 11, seg 3 → 12
const segments: IndexRow[] = [
  // Origin is the sticky automation lineage: tm|mt|ape|file_import.
  row(1, 10, { status: 'approved', hasText: true, origin: 'mt' }),
  // stepEdited → derives as needs_review (edited in this step), not
  // pre_translated. origin='tm' still drives the origin filter.
  row(2, 11, { hasText: true, stepEdited: true, origin: 'tm', tmMatch: 80 }),
  row(3, 12),
]

const emptyQA = new Map()

describe('isFilterActive', () => {
  it('returns false for default filters', () => {
    expect(isFilterActive(DEFAULT_FILTERS)).toBe(false)
  })
  it('returns true when status filter set', () => {
    expect(isFilterActive({ ...DEFAULT_FILTERS, statuses: ['approved'] })).toBe(true)
  })
  it('returns true when search text set', () => {
    expect(isFilterActive({ ...DEFAULT_FILTERS, searchText: 'hello' })).toBe(true)
  })
  it('advanced flags alone do not activate filtering', () => {
    expect(isFilterActive({ ...DEFAULT_FILTERS, caseSensitive: true, useRegex: true, searchTarget: false })).toBe(false)
  })
})

describe('filterSegments', () => {
  const run = (overrides: Partial<SegmentFilters>, textMatches: ReadonlySet<number> | null = null, counts?: Map<number, number>) =>
    filterSegments(segments, { ...DEFAULT_FILTERS, ...overrides }, { qa: emptyQA, textMatches, commentCounts: counts })

  it('returns all indices when no filter active', () => {
    expect(run({})).toEqual([0, 1, 2])
  })

  it('filters by status', () => {
    expect(run({ statuses: ['approved'] })).toEqual([0])
  })

  it('filters by multiple statuses', () => {
    expect(run({ statuses: ['approved', 'untranslated'] })).toEqual([0, 2])
  })

  it('filters by origin', () => {
    // seg2 has origin 'tm'; seg1 has 'mt'; seg3 has none — filtering 'tm' selects only [1].
    expect(run({ origins: ['tm'] })).toEqual([1])
  })

  // The text search itself runs on the server; the segments it found arrive
  // as a set of segment ids.
  it('keeps the segments the server search found', () => {
    expect(run({ searchText: 'password' }, new Set([2]))).toEqual([1])
  })

  it('applies no text filter without search matches', () => {
    expect(run({ searchText: 'password' }, null)).toEqual([0, 1, 2])
  })

  it('shows nothing when the search found nothing', () => {
    expect(run({ searchText: 'xyz123' }, new Set())).toEqual([])
  })

  it('combines status + search (AND)', () => {
    expect(run({ statuses: ['needs_review'], searchText: 'o' }, new Set([1, 2]))).toEqual([1])
  })

  it('ignores stale matches once the search text is cleared', () => {
    expect(run({ searchText: '' }, new Set([2]))).toEqual([0, 1, 2])
  })

  // A space is something to find: a search of spaces alone filters too.
  it('a search of a single space filters to its matches', () => {
    expect(run({ searchText: ' ' }, new Set([2]))).toEqual([1])
    expect(isFilterActive({ ...DEFAULT_FILTERS, searchText: ' ' })).toBe(true)
  })

  describe('hasNotes', () => {
    // Notes belong to the segment, so an untranslated row (no translation) can carry them.
    const withNotes = [segments[0], { ...segments[1], hasNotes: true }, { ...segments[2], hasNotes: true }]
    const runNotes = (overrides: Partial<SegmentFilters>) =>
      filterSegments(withNotes, { ...DEFAULT_FILTERS, ...overrides }, { qa: emptyQA, textMatches: null })

    it('keeps only segments with notes from the file, untranslated ones included', () => {
      expect(runNotes({ hasNotes: true })).toEqual([1, 2])
      expect(runNotes({})).toEqual([0, 1, 2])
    })

    it('counts as an active filter group on its own', () => {
      expect(isFilterActive({ ...DEFAULT_FILTERS, hasNotes: true })).toBe(true)
      expect(activeFilterGroups({ ...DEFAULT_FILTERS, hasNotes: true })).toBe(1)
    })

    it('composes with other filters (AND)', () => {
      expect(runNotes({ hasNotes: true, statuses: ['untranslated'] })).toEqual([2])
    })
  })

  describe('hasComments', () => {
    const counts = new Map<number, number>([[11, 2]])
    const runWithCounts = (overrides: Partial<SegmentFilters>, c = counts) =>
      run(overrides, null, c)

    it('keeps only segments whose translation has comments', () => {
      expect(runWithCounts({ hasComments: true })).toEqual([1])
    })

    it('is inactive by default', () => {
      expect(isFilterActive({ ...DEFAULT_FILTERS, hasComments: false })).toBe(false)
      expect(runWithCounts({})).toEqual([0, 1, 2])
    })

    it('counts as an active filter on its own', () => {
      expect(isFilterActive({ ...DEFAULT_FILTERS, hasComments: true })).toBe(true)
    })

    it('matches nothing when no counts map is supplied', () => {
      expect(run({ hasComments: true })).toEqual([])
    })

    it('ignores zero counts (a deleted-to-empty thread is not "commented")', () => {
      expect(runWithCounts({ hasComments: true }, new Map([[11, 0]]))).toEqual([])
    })

    it('composes with other filters (AND, not OR)', () => {
      // Segment 2 has comments but is needs_review, so an approved-only
      // status filter must drop it rather than let the comment filter win.
      expect(runWithCounts({ hasComments: true, statuses: ['approved'] })).toEqual([])
      expect(runWithCounts({ hasComments: true, statuses: ['needs_review'] })).toEqual([1])
    })
  })

})

describe('countByDisplayStatus', () => {
  it('counts an earlier step\'s AI verdict as pretranslated, a verdict from this step as draft', () => {
    const scored = [row(1, 10, { hasText: true, predicted: true }), segments[1], segments[2]]
    expect(countByDisplayStatus(scored).needs_review).toBe(2)
    const before = countByDisplayStatus(scored, new Set([10]))
    expect(before.needs_review).toBe(1)
    expect(before.pre_translated).toBe(1)
    expect(filterSegments(scored, { ...DEFAULT_FILTERS, statuses: ['pre_translated'] }, { qa: emptyQA, textMatches: null, predictedBeforeStep: new Set([10]) })).toEqual([0])
  })

  it('counts each segment once, by the status the status filter matches on', () => {
    // Segment 4 has no translation row at all: still untranslated.
    const all = [...segments, row(4, null)]
    const counts = countByDisplayStatus(all)
    expect(counts).toEqual({ untranslated: 2, pre_translated: 0, needs_review: 1, approved: 1, auto_approved: 0 })
    // Each count is exactly what that one-status filter keeps.
    for (const [status, n] of Object.entries(counts)) {
      expect(filterSegments(all, { ...DEFAULT_FILTERS, statuses: [status] }, { qa: emptyQA, textMatches: null })).toHaveLength(n)
    }
  })
})

describe('getRegexError', () => {
  it('returns a message for an invalid pattern', () => {
    expect(getRegexError('(')).toBeTruthy()
  })
  it('returns null for a valid pattern', () => {
    expect(getRegexError('a|b')).toBeNull()
  })
})

describe('QA filters', () => {
  const qa = (over: Record<string, unknown>) => ({
    id: 1, translation_id: 10, check_type: 'punctuation', severity: 'error',
    message: 'm', created_at: '', ignored: false, ...over,
  })
  // seg 1 (tr 10, approved): one active error and one active info. seg 2
  // (tr 11): one IGNORED error only. seg 3 (tr 12): one active warning. seg 4
  // (tr 13, approved): no findings. seg 5: no translation yet. seg 6 (tr 14):
  // one active info only. seg 7 (tr 15): one IGNORED info only.
  const qaSegments: IndexRow[] = [
    ...segments,
    row(4, 13, { status: 'approved', hasText: true }),
    row(5, null),
    row(6, 14),
    row(7, 15),
  ]
  const qaMap = new Map([
    [10, [qa({ id: 1, translation_id: 10 }), qa({ id: 4, translation_id: 10, severity: 'info' })]],
    [11, [qa({ id: 2, translation_id: 11, ignored: true })]],
    [12, [qa({ id: 3, translation_id: 12, severity: 'warning' })]],
    [14, [qa({ id: 5, translation_id: 14, severity: 'info' })]],
    [15, [qa({ id: 6, translation_id: 15, severity: 'info', ignored: true })]],
  ])
  const run = (qaFilters: QAFilter[], extra: Partial<SegmentFilters> = {}) =>
    filterSegments(qaSegments, { ...DEFAULT_FILTERS, qaFilters, ...extra }, { qa: qaMap as never, textMatches: null })

  it('has_errors excludes a segment whose only error is ignored', () => {
    expect(run(['has_errors'])).toEqual([0])
  })
  it('has_warnings selects warnings only, not segments with just an error', () => {
    expect(run(['has_warnings'])).toEqual([2])
  })
  it('has_info selects every segment with an open info finding, alone or next to an error', () => {
    expect(run(['has_info'])).toEqual([0, 5])
  })
  it('has_info excludes a segment whose only info finding is ignored', () => {
    expect(run(['has_info'])).not.toContain(6)
  })
  it('no_issues includes a segment whose only finding is ignored, and segments with no findings', () => {
    expect(run(['no_issues'])).toEqual([1, 3, 4, 6])
  })
  it('no_issues excludes a segment whose only finding is an open info', () => {
    expect(run(['no_issues'])).not.toContain(5)
  })
  it('ignored selects only segments with an ignored finding', () => {
    expect(run(['ignored'])).toEqual([1, 6])
  })
  it('several picked filters show segments matching any of them', () => {
    expect(run(['has_errors', 'has_warnings'])).toEqual([0, 2])
    expect(run(['has_errors', 'ignored'])).toEqual([0, 1, 6])
    expect(run(['has_warnings', 'has_info'])).toEqual([0, 2, 5])
  })
  it('has_info narrows the status filter like the other QA filters', () => {
    expect(run(['has_info'], { statuses: ['approved'] })).toEqual([0])
  })
  it('the picked QA filters still narrow the status filter', () => {
    expect(run(['has_errors', 'has_warnings'], { statuses: ['approved'] })).toEqual([0])
  })
  it('a picked QA filter turns filtering on', () => {
    expect(isFilterActive({ ...DEFAULT_FILTERS, qaFilters: ['ignored'] })).toBe(true)
  })
})

describe('More filters', () => {
  // seg 1: unique, locked, TM 100, edited by 7 on day 2
  // seg 2: first of a repeat, TM 85, edited by 8 on day 4
  // seg 3: a repeat, TM 84, never edited
  // seg 4: unique, no TM match, a draft by 7 on day 6
  const day = (d: number) => Date.UTC(2026, 2, d)
  const more: IndexRow[] = [
    row(1, 10, { locked: true, tmMatch: 100 }),
    row(2, 11, { repetition: 1, tmMatch: 85 }),
    row(3, 12, { repetition: 2, tmMatch: 84 }),
    row(4, 13),
  ]
  const edits = new Map<number, RowEdit>([
    [1, { userId: 7, at: day(2) }],
    [2, { userId: 8, at: day(4) }],
    [4, { userId: 7, at: day(6) }],
  ])
  const run = (overrides: Partial<SegmentFilters>, e: ReadonlyMap<number, RowEdit> | null = edits) =>
    filterSegments(more, { ...DEFAULT_FILTERS, ...overrides }, { qa: emptyQA, textMatches: null, edits: e })

  it('Repeated keeps every occurrence of a repeated source, and no unique row', () => {
    expect(run({ repetitions: 'repeated' })).toEqual([1, 2])
  })

  it('First occurrences keeps only the first row of each repeated source', () => {
    expect(run({ repetitions: 'first' })).toEqual([1])
  })

  it('All except repeats hides the later occurrences, keeping the first and the unique rows', () => {
    expect(run({ repetitions: 'hide_repeats' })).toEqual([0, 1, 3])
  })

  it('a file with no repeated source has no Repeated, First occurrences or Repetitions only rows', () => {
    const unique = [row(1, 10), row(2, 11), row(3, 12)]
    const runUnique = (repetitions: SegmentFilters['repetitions']) =>
      filterSegments(unique, { ...DEFAULT_FILTERS, repetitions }, { qa: emptyQA, textMatches: null, edits })
    expect(runUnique('repeated')).toEqual([])
    expect(runUnique('first')).toEqual([])
    expect(runUnique('repeats_only')).toEqual([])
    expect(runUnique('hide_repeats')).toEqual([0, 1, 2])
    expect(runUnique('unique')).toEqual([0, 1, 2])
  })

  it('Locked and Unlocked split the rows', () => {
    expect(run({ locked: 'locked' })).toEqual([0])
    expect(run({ locked: 'unlocked' })).toEqual([1, 2, 3])
  })

  it('a TM match range keeps its bounds and leaves out rows without a match', () => {
    expect(run({ tmMatchMin: 85, tmMatchMax: 94 })).toEqual([1])
    expect(run({ tmMatchMin: 85 })).toEqual([0, 1])
    expect(run({ tmMatchMax: 84 })).toEqual([2])
    expect(run({ tmMatchMin: 0 })).toEqual([0, 1, 2])
  })

  it('a range whose start is past its end matches nothing', () => {
    expect(run({ tmMatchMin: 95, tmMatchMax: 85 })).toEqual([])
  })

  it('Edited by keeps the rows any picked person last edited', () => {
    expect(run({ editedBy: [7] })).toEqual([0, 3])
    expect(run({ editedBy: [7, 8] })).toEqual([0, 1, 3])
  })

  it('an edit date range keeps its bounds and leaves out rows nobody edited', () => {
    expect(run({ editedFrom: day(4) })).toEqual([1, 3])
    expect(run({ editedTo: day(4) })).toEqual([0, 1])
    expect(run({ editedFrom: day(3), editedTo: day(5) })).toEqual([1])
  })

  it('person and date narrow each other', () => {
    expect(run({ editedBy: [7], editedFrom: day(3) })).toEqual([3])
  })

  it('an edit filter matches nothing while the edits are not loaded', () => {
    expect(run({ editedBy: [7] }, null)).toEqual([])
  })

  it('the More filters narrow the other filters', () => {
    expect(run({ locked: 'unlocked', tmMatchMin: 80, repetitions: 'first' })).toEqual([1])
  })

  it('each More filter turns filtering on, and only the edit ones need the edits', () => {
    for (const f of [{ repetitions: 'repeated' }, { repetitions: 'first' }, { repetitions: 'hide_repeats' }, { repetitions: 'repeats_only' }, { repetitions: 'unique' }, { locked: 'unlocked' }, { tmMatchMin: 0 }, { tmMatchMax: 101 }] as Partial<SegmentFilters>[]) {
      expect(isFilterActive({ ...DEFAULT_FILTERS, ...f })).toBe(true)
      expect(isMoreFilterActive({ ...DEFAULT_FILTERS, ...f })).toBe(true)
      expect(isEditFilterActive({ ...DEFAULT_FILTERS, ...f })).toBe(false)
    }
    for (const f of [{ editedBy: [7] }, { editedFrom: 0 }, { editedTo: day(1) }] as Partial<SegmentFilters>[]) {
      expect(isFilterActive({ ...DEFAULT_FILTERS, ...f })).toBe(true)
      expect(isEditFilterActive({ ...DEFAULT_FILTERS, ...f })).toBe(true)
    }
    expect(isMoreFilterActive(DEFAULT_FILTERS)).toBe(false)
  })
})

describe('Repetitions', () => {
  // Sources 1 Hello, 2 Hello, 3 Hi, 4 Hi, 5 Goodbye, 6 Hello: the index marks
  // the first Hello and the first Hi as sources, the later copies as repeats,
  // and Goodbye as unique.
  const rows: IndexRow[] = [
    row(1, 10, { repetition: REPETITION_SOURCE }),
    row(2, 11, { repetition: REPETITION_REPEAT }),
    row(3, 12, { repetition: REPETITION_SOURCE }),
    row(4, 13, { repetition: REPETITION_REPEAT }),
    row(5, 14, { repetition: 0 }),
    row(6, 15, { repetition: REPETITION_REPEAT }),
  ]
  const segmentsShown = (repetitions: RepetitionFilter) =>
    filterSegments(rows, { ...DEFAULT_FILTERS, repetitions }, { qa: emptyQA, textMatches: null }).map(i => rows[i].segmentId)

  it.each<[RepetitionFilter, number[]]>([
    ['all', [1, 2, 3, 4, 5, 6]],
    ['first', [1, 3]],
    ['repeated', [1, 2, 3, 4, 6]],
    ['hide_repeats', [1, 3, 5]],
    ['repeats_only', [2, 4, 6]],
    ['unique', [5]],
  ])('%s shows segments %j', (repetitions, expected) => {
    expect(segmentsShown(repetitions)).toEqual(expected)
  })
})
