import { describe, expect, it } from 'vitest'
import { indexLookup, nextToConfirm, rowForNumber, segmentNumber, type IndexRow } from './editor-index'

const row = (position: number, subPosition = 0) => ({ position, subPosition })

describe('segmentNumber', () => {
  it('is the import number, with the piece of a split after a dot', () => {
    expect(segmentNumber(row(0))).toBe('1')
    expect(segmentNumber(row(2, 1))).toBe('3.1')
  })
})

describe('rowForNumber', () => {
  // 1, 1.1, 2, then 4: row 3 was joined into row 2.
  const rows = [row(0), row(0, 1), row(1), row(3)]

  it('finds the row showing the number', () => {
    expect(rowForNumber(rows, '1')).toBe(0)
    expect(rowForNumber(rows, ' 1.1 ')).toBe(1)
    expect(rowForNumber(rows, '4')).toBe(3)
  })

  it('finds the row a joined number went into', () => {
    expect(rowForNumber(rows, '3')).toBe(2)
  })

  it('finds nothing for a number the file does not have', () => {
    expect(rowForNumber(rows, '5')).toBeUndefined()
    expect(rowForNumber(rows, '1.2')).toBeUndefined()
    expect(rowForNumber(rows, '0')).toBeUndefined()
    expect(rowForNumber(rows, 'abc')).toBeUndefined()
    expect(rowForNumber([], '1')).toBeUndefined()
  })
})

describe('indexLookup byPosition', () => {
  it('finds the first piece of a position', () => {
    const rows = [row(0), row(1), row(1, 1), row(3)].map((r, i) => ({ ...r, segmentId: i + 10, translationId: null })) as unknown as IndexRow[]
    const { byPosition } = indexLookup(rows)
    expect(byPosition.get(1)).toBe(1)
    expect(byPosition.get(3)).toBe(3)
    expect(byPosition.get(2)).toBeUndefined()
  })
})

describe('toIndexData files', () => {
  it('gives each row the file whose rows it falls in', async () => {
    const { toIndexData } = await import('./editor-index')
    const n = 5
    const col = <T,>(v: T) => Array.from({ length: n }, () => v)
    const data = toIndexData({
      segment_ids: [1, 2, 3, 4, 5], translation_ids: [1, 2, 3, 4, 5], positions: [0, 1, 0, 1, 2], sub_positions: col(0),
      word_counts: col(1), statuses: col('needs_review'), has_target: col(false), step_edited: col(false), predicted: col(false),
      origins: col(''), tm_match: col(undefined), locked: col(false), in_flight: col(''), confirmed_via: col(''), qe_note_heads: col(''), has_notes: [false, true, false, false, true],
      joins_next: col(false), joins_next_paragraph: col(false), repetition: col(0), source_ranks: col(0), source_lengths: col(0), target_ranks: col(0), repetition_stats: { segments: 0, words: 0, characters: 0 },
      files: [
        { job_id: 7, file_id: 70, file_name: 'a', file_format: 'txt', inline_html: true, first_row: 0, row_count: 2, step_name: '', has_previous_step: false, step_handed_in: false },
        { job_id: 8, file_id: 80, file_name: 'b', file_format: 'txt', inline_html: true, first_row: 2, row_count: 3, step_name: '', has_previous_step: false, step_handed_in: false },
      ],
    })
    expect(data.rows.map(r => r.fileIdx)).toEqual([0, 0, 1, 1, 1])
    expect(data.files.map(f => f.job_id)).toEqual([7, 8])
    expect(data.rows.map(r => r.hasNotes)).toEqual([false, true, false, false, true])
  })
})

describe('nextToConfirm', () => {
  const r = (status: string, more: Partial<IndexRow> = {}) => ({ translationId: 1, status, locked: false, ...more }) as IndexRow
  // Rows 0..5: approved, needs_review, approved, auto_approved, locked needs_review, no translation.
  const rows = [r('approved'), r('needs_review'), r('approved'), r('auto_approved'), r('needs_review', { locked: true }), r('needs_review', { translationId: null })]
  const all = rows.map((_, i) => i)

  it('skips approved, auto-approved and locked rows', () => {
    expect(nextToConfirm(rows, all, 1)).toBe(5)
  })

  it('wraps to the top when nothing below waits', () => {
    expect(nextToConfirm(rows, all, 5)).toBe(1)
  })

  it('never returns the row it starts from', () => {
    expect(nextToConfirm([r('needs_review'), r('approved')], [0, 1], 0)).toBeNull()
  })

  it('follows the order the grid shows, by position in it', () => {
    // A sorted grid shows rows 5, 2, 1, 0: from position 1 (row 2) the next is position 2 (row 1).
    expect(nextToConfirm(rows, [5, 2, 1, 0], 1)).toBe(2)
    expect(nextToConfirm(rows, [5, 2, 1, 0], 2)).toBe(0)
  })

  it('returns null when every other row is confirmed', () => {
    expect(nextToConfirm([r('approved'), r('auto_approved')], [0, 1], 0)).toBeNull()
  })
})
