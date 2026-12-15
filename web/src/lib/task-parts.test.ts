import { describe, expect, it } from 'vitest'
import type { TaskPart } from '@/api/task-parts'
import { OUTSIDE_PART_REASON, equalStarts, partLockReason, partRanges, partsDue, startsProblem } from './task-parts'

// Positions with a gap after a join: 0, 1, 4, 5, 6.
const positions = [
  { position: 0, words: 10 },
  { position: 1, words: 5 },
  { position: 4, words: 5 },
  { position: 5, words: 2 },
  { position: 6, words: 3 },
]

describe('task parts', () => {
  it('gives each part its segment numbers and words, as the editor numbers them', () => {
    expect(partRanges(positions, [0, 4])).toEqual([
      { from: 1, to: 2, words: 15 },
      { from: 5, to: 7, words: 10 },
    ])
  })

  it('refuses starts that leave a part empty or out of order', () => {
    expect(startsProblem(positions, [0, 4])).toBeNull()
    expect(startsProblem(positions, [0, 2])).toBeNull()
    expect(startsProblem(positions, [0])).toMatch(/at least 2/)
    expect(startsProblem(positions, [0, 4, 4])).toBe('Part 3 must start between segment 6 and 7.')
    expect(startsProblem(positions, [0, 2, 3])).toMatch(/Part 2 has no segments/)
  })

  it('names the part whose start is past the last segment or not a whole number', () => {
    // Part 2 past the end, part 3 after it: the message is about part 2.
    expect(startsProblem(positions, [0, 7, 3])).toBe('Part 2 must start between segment 2 and 7.')
    expect(startsProblem(positions, [0, 1.5])).toBe('Part 2 must start between segment 2 and 7.')
    expect(startsProblem(positions, [0, -1])).toBe('Part 2 must start between segment 2 and 7.')
  })
})

const pw = (...words: number[]) => words.map((w, i) => ({ position: i, words: w }))

describe('equalStarts', () => {
  it.each([
    ['even words', pw(10, 10, 10, 10), 2, [0, 2]],
    ['the words decide, not the count', pw(100, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10), 2, [0, 1]],
    ['three parts', pw(5, 5, 5, 5, 5, 5), 3, [0, 2, 4]],
    ['more parts than positions', pw(5, 5), 4, [0, 1]],
    ['no words splits by count', pw(0, 0, 0, 0), 2, [0, 2]],
    ['one huge position keeps every part non-empty', pw(1000, 1, 1), 3, [0, 1, 2]],
    ['no positions', [], 3, []],
  ])('%s', (_name, positions, n, want) => {
    const got = equalStarts(positions, n)
    expect(got).toEqual(want)
    if (got.length >= 2) expect(startsProblem(positions, got)).toBeNull()
  })

  it('starts on real positions when a join left gaps', () => {
    expect(equalStarts([{ position: 0, words: 10 }, { position: 3, words: 10 }, { position: 7, words: 10 }, { position: 9, words: 10 }], 2)).toEqual([0, 7])
  })
})

describe('partRanges on a large file', () => {
  it('measures 50 parts of a 100,000-segment file with gaps, starts between positions included', () => {
    // Every third position is missing, as after joins.
    const big = Array.from({ length: 150_000 }, (_, i) => i).filter(i => i % 3 !== 2).map(i => ({ position: i, words: 1 }))
    const starts = Array.from({ length: 50 }, (_, i) => i * 3000 + (i === 0 ? 0 : 2))
    const ranges = partRanges(big, starts)
    expect(ranges).toHaveLength(50)
    // Each middle part spans 3,000 numbers, 1,000 of them missing.
    expect(ranges.slice(1, 49).every(r => r.words === 2000)).toBe(true)
    expect(ranges[0]).toEqual({ from: 1, to: 3002, words: 2002 })
    expect(ranges[1]).toEqual({ from: 3003, to: 6002, words: 2000 })
    expect(ranges[49]).toEqual({ from: 147_003, to: 149_999, words: 1998 })
  })
})

describe('partLockReason', () => {
  const part = (id: number, start: number, end: number | null, who: number | null, name: string | null, status: 'open' | 'completed' = 'open'): TaskPart => ({
    id, start_position: start, end_position: end, assigned_to: who, assignee_name: name, deadline: null,
    status, completed_at: null, segments: 0, words: 0, confirmed: 0,
  })
  const parts = [part(1, 0, 5, 7, 'Ivy Inhouse'), part(2, 5, 10, 8, 'Remy Reviewer'), part(3, 10, null, null, null)]

  it('says nothing for a row of the user\'s own open part', () => {
    expect(partLockReason(parts, 7, 3)).toBeNull()
  })

  it('gives the same reason for every row outside the user\'s parts, naming nobody', () => {
    for (const position of [6, 12]) expect(partLockReason(parts, 7, position)).toBe(OUTSIDE_PART_REASON)
    expect(partLockReason(parts.slice(1), 7, 2)).toBe(OUTSIDE_PART_REASON)
  })

  it('tells the user their own part is completed', () => {
    const done = [part(1, 0, 5, 7, 'Ivy Inhouse', 'completed'), parts[1]]
    expect(partLockReason(done, 7, 2)).toBe('You completed your part. A manager can reopen it.')
  })
})

describe('partsDue', () => {
  it('is the first due date among the open parts, else among all parts', () => {
    const p = (status: 'open' | 'completed', deadline: string | null) => ({ status, deadline })
    expect(partsDue([p('completed', '2030-01-01T00:00:00Z'), p('open', '2030-03-01T00:00:00Z'), p('open', '2030-02-01T00:00:00Z')]))
      .toBe('2030-02-01T00:00:00Z')
    expect(partsDue([p('completed', '2030-02-01T00:00:00Z'), p('completed', '2030-01-01T00:00:00Z')])).toBe('2030-01-01T00:00:00Z')
    expect(partsDue([p('open', null)])).toBeNull()
  })
})
