import { afterEach, describe, it, expect, vi, beforeEach } from 'vitest'

const mockBatch = vi.fn()
vi.mock('../api/spellcheck', () => ({
  batchDraftTranslations: (...args: unknown[]) => mockBatch(...args),
}))

import { ApiError, request } from '../api/request'
import { undoChanges, undoSummary, undoComplete, changedCount, type ChangedSegment, type FileChanges } from './bulk-undo'
import { SEGMENT_BULK_MAX } from './segment-bulk'

const seg = (id: number, over: Partial<ChangedSegment> = {}): ChangedSegment => ({
  translation_id: id, text: `before ${id}`, rich_text: null, updated_at: `2026-11-04T10:00:0${id % 10}Z`, ...over,
})
const file = (jobId: number, fileId: number, segments: ChangedSegment[]): FileChanges => ({ jobId, fileId, segments })
/** Saved rows, as the batch draft save answers them. */
const rows = (n: number) => Array.from({ length: n }, (_, i) => ({ id: i + 1 }))
const many = (from: number, n: number) => Array.from({ length: n }, (_, i) => seg(from + i))

const ok = (over: Partial<{ applied: unknown[]; conflicts: number[]; locked: number[]; held: number[]; rejected: number[]; taskReopened: boolean }> = {}) =>
  ({ applied: [], conflicts: [], locked: [], held: [], rejected: [], taskReopened: false, ...over })

const taskLocked = () => new ApiError(409, 'This task has an error.', { error: { code: 'task_errored', message: 'This task has an error.' } })

beforeEach(() => { mockBatch.mockReset() })

describe('undoChanges', () => {
  it('saves each segment back to its file with its old text and tags, against the updated_at the replace gave it', async () => {
    mockBatch.mockResolvedValue(ok({ applied: [{ id: 1 }, { id: 2 }] }))
    const out = await undoChanges([file(5, 11, [seg(1), seg(2, { rich_text: '<g id="1">before</g> 2' })])])

    expect(mockBatch).toHaveBeenCalledTimes(1)
    const [fileId, fixes, opts] = mockBatch.mock.calls[0]
    expect(fileId).toBe(11)
    expect(fixes).toEqual([
      { translation_id: 1, human_text: 'before 1', human_rich_text: null, expected_updated_at: '2026-11-04T10:00:01Z' },
      { translation_id: 2, human_text: 'before 2', human_rich_text: '<g id="1">before</g> 2', expected_updated_at: '2026-11-04T10:00:02Z' },
    ])
    // Never through a lock: a segment locked since the replace stays locked.
    expect(opts).toBeUndefined()
    expect(out).toMatchObject({ reverted: 2, revertedIds: [1, 2], changedSince: 0, writtenJobs: [5], remaining: [], locked: [] })
    expect(out.error).toBeUndefined()
  })

  it('reports after each request how many segments were sent', async () => {
    mockBatch.mockResolvedValue(ok({ applied: [{}] }))
    const progress = vi.fn()
    await undoChanges([file(5, 11, many(1, SEGMENT_BULK_MAX + 2)), file(6, 12, [seg(900)])], progress)
    expect(progress.mock.calls).toEqual([[SEGMENT_BULK_MAX], [SEGMENT_BULK_MAX + 2], [SEGMENT_BULK_MAX + 3]])
  })

  it('undoes every file, counts what changed or was locked since, and adds up the chunks', async () => {
    mockBatch
      .mockResolvedValueOnce(ok({ applied: rows(SEGMENT_BULK_MAX - 2), conflicts: [1], locked: [2] }))
      .mockResolvedValueOnce(ok({ held: [3], rejected: [4] }))
      .mockResolvedValueOnce(ok({ applied: [{}], taskReopened: true }))
    const out = await undoChanges([file(5, 11, many(1, SEGMENT_BULK_MAX + 2)), file(6, 12, [seg(900)])])

    expect(mockBatch.mock.calls.map(c => [c[0], c[1].length])).toEqual([[11, SEGMENT_BULK_MAX], [11, 2], [12, 1]])
    expect(out).toMatchObject({
      reverted: SEGMENT_BULK_MAX - 1, changedSince: 2, held: 1, failed: 1, writtenJobs: [5, 6], reopenedJobs: [6],
    })
  })

  // A file whose task refuses is named and kept to undo later; the others are
  // still undone.
  it('keeps a refused file to undo again, and still undoes the others', async () => {
    const err = taskLocked()
    mockBatch.mockRejectedValueOnce(err).mockResolvedValueOnce(ok({ applied: [{}] }))
    const out = await undoChanges([file(5, 11, [seg(1)]), file(6, 12, [seg(2)])])

    expect(out.locked).toEqual([{ jobId: 5, err }])
    expect(out.error).toBeUndefined()
    expect(out.remaining).toEqual([file(5, 11, [seg(1)])])
    expect(out).toMatchObject({ reverted: 1, writtenJobs: [6] })
  })

  // The chunks before the failure are saved; the rest of that file is handed
  // back so the user can press Undo again for it.
  it('hands back the rest of a file after a failed request', async () => {
    const boom = new Error('network down')
    mockBatch.mockResolvedValueOnce(ok({ applied: rows(SEGMENT_BULK_MAX) })).mockRejectedValueOnce(boom)
    const out = await undoChanges([file(5, 11, many(1, SEGMENT_BULK_MAX + 3))])

    expect(out.error).toBe(boom)
    expect(out.reverted).toBe(SEGMENT_BULK_MAX)
    expect(out.remaining).toHaveLength(1)
    expect(out.remaining[0].segments.map(c => c.translation_id)).toEqual([SEGMENT_BULK_MAX + 1, SEGMENT_BULK_MAX + 2, SEGMENT_BULK_MAX + 3])
  })
})

describe('undoSummary', () => {
  const counts = { reverted: 0, changedSince: 0, held: 0, failed: 0 }

  it('says how many came back', () => {
    expect(undoSummary({ ...counts, reverted: 43 })).toBe('Reverted 43 segments.')
    expect(undoComplete({ ...counts, reverted: 43 })).toBe(true)
  })

  it('names the segments it left as they are', () => {
    expect(undoSummary({ ...counts, reverted: 41, changedSince: 2 }))
      .toBe('Reverted 41 segments. 2 were changed since and were left as they are.')
    expect(undoSummary({ ...counts, reverted: 1, changedSince: 1, held: 1, failed: 1 }))
      .toBe('Reverted 1 segment. 1 was changed since and was left as it is. 1 segment was skipped because someone else is editing it. 1 segment could not be saved.')
    expect(undoComplete({ ...counts, reverted: 41, changedSince: 2 })).toBe(false)
  })

  it('says so when nothing came back', () => {
    expect(undoSummary({ ...counts, changedSince: 3 }))
      .toBe('Nothing was reverted. 3 were changed since and were left as they are.')
  })
})

describe('changedCount', () => {
  it('counts the segments of every file', () => {
    expect(changedCount([file(5, 11, [seg(1), seg(2)]), file(6, 12, [seg(3)])])).toBe(3)
    expect(changedCount([])).toBe(0)
  })
})

describe('one undo over several files', () => {
  afterEach(() => vi.unstubAllGlobals())

  /** Each save goes through the real request(), which answers `status(n)` to the nth one. */
  function sendThroughFetch(status: (n: number) => number = () => 200) {
    const headers: (string | undefined)[] = []
    vi.stubGlobal('fetch', vi.fn(async (_url: string, init?: RequestInit) => {
      headers.push((init?.headers as Record<string, string>)['X-Feature-Use'])
      return new Response(JSON.stringify({}), { status: status(headers.length) })
    }))
    mockBatch.mockImplementation((fileId: number) => request(`/files/${fileId}/translations/batch-draft`, { method: 'PUT' }).then(() => ok()))
    return headers
  }

  it('is one action: every request after the first carries the continued mark', async () => {
    const headers = sendThroughFetch()
    await undoChanges([file(1, 11, [seg(1)]), file(2, 22, [seg(2)]), file(3, 33, [seg(3)])])
    expect(headers).toEqual([undefined, 'continued', 'continued'])
  })

  it('a first file that fails does not use up the count', async () => {
    const headers = sendThroughFetch(n => (n === 1 ? 500 : 200))
    await undoChanges([file(1, 11, [seg(1)]), file(2, 22, [seg(2)]), file(3, 33, [seg(3)])])
    expect(headers).toEqual([undefined, undefined, 'continued'])
  })
})
