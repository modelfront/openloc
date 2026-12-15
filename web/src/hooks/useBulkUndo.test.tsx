import { describe, it, expect, vi, beforeEach } from 'vitest'
import { act, renderHook } from '@testing-library/react'

const mockBatch = vi.fn()
vi.mock('../api/spellcheck', () => ({
  batchDraftTranslations: (...args: unknown[]) => mockBatch(...args),
}))
vi.mock('sonner', () => ({
  toast: { success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn(), loading: vi.fn(() => 'undo-toast'), dismiss: vi.fn() },
}))

import { toast } from 'sonner'
import { ApiError } from '../api/request'
import { useBulkUndo } from './useBulkUndo'
import type { ChangedSegment, FileChanges } from '../lib/bulk-undo'
import { SEGMENT_BULK_MAX } from '../lib/segment-bulk'

const seg = (id: number): ChangedSegment =>
  ({ translation_id: id, text: `before ${id}`, rich_text: null, updated_at: '2026-11-04T10:00:00Z' })
const file = (jobId: number, fileId: number, segments: ChangedSegment[]): FileChanges => ({ jobId, fileId, segments })

const ok = (over: Record<string, unknown> = {}) =>
  ({ applied: [], conflicts: [], locked: [], held: [], rejected: [], taskReopened: false, ...over })

/** Saved rows, as the batch draft save answers them. */
const rows = (n: number) => Array.from({ length: n }, (_, i) => ({ id: i + 1 }))

const sentIds = (call: number) => mockBatch.mock.calls[call][1].map((f: { translation_id: number }) => f.translation_id)

function setup(scopeKey = '5', action: 'Replace all' | 'Change all' = 'Replace all') {
  const beforeUndo = vi.fn().mockResolvedValue(undefined)
  const onWritten = vi.fn()
  const onTaskLocked = vi.fn()
  const hook = renderHook(
    ({ scopeKey }) => useBulkUndo({ action, scopeKey, beforeUndo, onWritten, onTaskLocked }),
    { initialProps: { scopeKey } },
  )
  return { ...hook, beforeUndo, onWritten, onTaskLocked }
}

beforeEach(() => {
  mockBatch.mockReset()
  vi.mocked(toast.success).mockClear()
  vi.mocked(toast.warning).mockClear()
  vi.mocked(toast.error).mockClear()
  vi.mocked(toast.loading).mockClear()
  vi.mocked(toast.dismiss).mockClear()
})

const inToast = { id: 'undo-toast' }

describe('useBulkUndo', () => {
  it('closes the open segment, puts the last run back, and has nothing left to undo', async () => {
    mockBatch.mockResolvedValue(ok({ applied: [{}, {}] }))
    const { result, beforeUndo, onWritten } = setup()
    act(() => result.current.remember([file(5, 11, [seg(1), seg(2)])]))
    expect(result.current.undoCount).toBe(2)

    await act(() => result.current.undo())

    expect(beforeUndo).toHaveBeenCalledTimes(1)
    expect(beforeUndo.mock.invocationCallOrder[0]).toBeLessThan(mockBatch.mock.invocationCallOrder[0])
    expect(sentIds(0)).toEqual([1, 2])
    expect(onWritten).toHaveBeenCalledWith(expect.objectContaining({ writtenJobs: [5], reopenedJobs: [] }))
    // The result replaces the progress toast.
    expect(toast.loading).toHaveBeenCalledWith('Undoing Replace all: 0 of 2 segments…')
    expect(toast.success).toHaveBeenCalledWith('Reverted 2 segments.', inToast)
    expect(result.current.undoCount).toBe(0)

    // A second click has nothing to put back.
    await act(() => result.current.undo())
    expect(mockBatch).toHaveBeenCalledTimes(1)
  })

  // The spell check dialog checks the segments that came back again, so the
  // hook says which ones did: not the one changed since.
  it('says which translations it put back, and names its action while it runs', async () => {
    mockBatch.mockResolvedValue(ok({ applied: [{ id: 1 }, { id: 3 }], conflicts: [2] }))
    const { result } = setup('5', 'Change all')
    act(() => result.current.remember([file(5, 11, [seg(1), seg(2), seg(3)])]))
    expect(result.current.reverted).toEqual([])

    await act(() => result.current.undo())

    expect(result.current.reverted).toEqual([1, 3])
    expect(toast.loading).toHaveBeenCalledWith('Undoing Change all: 0 of 3 segments…')
  })

  // A view that already caught up must not do it again.
  it('keeps the same list when an Undo puts nothing back', async () => {
    mockBatch.mockResolvedValueOnce(ok({ applied: [{ id: 1 }] })).mockResolvedValueOnce(ok({ conflicts: [2] }))
    const { result } = setup()
    act(() => result.current.remember([file(5, 11, [seg(1)])]))
    await act(() => result.current.undo())
    const first = result.current.reverted

    act(() => result.current.remember([file(5, 11, [seg(2)])]))
    await act(() => result.current.undo())

    expect(result.current.reverted).toBe(first)
  })

  // The toast's button keeps the callback of the render that showed it.
  it('undoes the latest run through a callback taken before it', async () => {
    mockBatch.mockResolvedValue(ok({ applied: [{}] }))
    const { result } = setup()
    const undoFromAnOldRender = result.current.undo
    act(() => result.current.remember([file(5, 11, [seg(1)])]))
    act(() => result.current.remember([file(5, 11, [seg(7)])]))

    await act(() => undoFromAnOldRender())

    expect(sentIds(0)).toEqual([7])
  })

  it('warns when some segments were changed since', async () => {
    mockBatch.mockResolvedValue(ok({ applied: [{}], conflicts: [2] }))
    const { result } = setup()
    act(() => result.current.remember([file(5, 11, [seg(1), seg(2)])]))
    await act(() => result.current.undo())
    expect(toast.warning).toHaveBeenCalledWith('Reverted 1 segment. 1 was changed since and was left as it is.', inToast)
  })

  it('shows how far a large undo is', async () => {
    mockBatch.mockResolvedValue(ok({ applied: [{}] }))
    const { result } = setup()
    act(() => result.current.remember([file(5, 11, Array.from({ length: SEGMENT_BULK_MAX + 1 }, (_, i) => seg(i + 1)))]))
    await act(() => result.current.undo())
    expect(toast.loading).toHaveBeenCalledWith(`Undoing Replace all: ${SEGMENT_BULK_MAX} of ${SEGMENT_BULK_MAX + 1} segments…`, inToast)
  })

  it('sends the run once when Undo is pressed again while it is still running', async () => {
    let release: (v: unknown) => void = () => {}
    mockBatch.mockReturnValue(new Promise(r => { release = r }))
    const { result } = setup()
    act(() => result.current.remember([file(5, 11, [seg(1)])]))

    let first: Promise<unknown> = Promise.resolve()
    act(() => { first = result.current.undo() })
    await act(() => result.current.undo())
    await act(async () => { release(ok({ applied: [{}] })); await first })

    expect(mockBatch).toHaveBeenCalledTimes(1)
    expect(result.current.undoCount).toBe(0)
  })

  // The strip stays open while an Undo runs, so a new Replace all can land
  // before it ends: that newer run is the one left to undo.
  it.each([
    ['ends', true],
    ['fails', false],
  ])('keeps a Replace all that lands while an Undo runs, when the Undo %s', async (_name, succeeds) => {
    let settle: () => void = () => {}
    mockBatch.mockReturnValueOnce(new Promise((resolve, reject) => {
      settle = () => (succeeds ? resolve(ok({ applied: [{}] })) : reject(new Error('Network down')))
    }))
    const { result } = setup()
    act(() => result.current.remember([file(5, 11, [seg(1)])]))

    let running: Promise<unknown> = Promise.resolve()
    act(() => { running = result.current.undo() })
    act(() => result.current.remember([file(5, 11, [seg(7), seg(8)])]))
    await act(async () => { settle(); await running })

    expect(result.current.undoCount).toBe(2)
    mockBatch.mockResolvedValue(ok({ applied: [{}, {}] }))
    await act(() => result.current.undo())
    expect(sentIds(1)).toEqual([7, 8])
  })

  it('keeps a Replace all that lands while the open segment closes for an Undo that then fails', async () => {
    const { result, beforeUndo } = setup()
    let fail: () => void = () => {}
    beforeUndo.mockReturnValueOnce(new Promise((_, reject) => { fail = () => reject(new Error('Save failed')) }))
    act(() => result.current.remember([file(5, 11, [seg(1)])]))

    let running: Promise<unknown> = Promise.resolve()
    act(() => { running = result.current.undo() })
    act(() => result.current.remember([file(5, 11, [seg(7), seg(8)])]))
    await act(async () => { fail(); await running })

    expect(mockBatch).not.toHaveBeenCalled()
    expect(result.current.undoCount).toBe(2)
  })

  it('keeps what it could not send undoable after a failed request', async () => {
    mockBatch.mockResolvedValueOnce(ok({ applied: rows(SEGMENT_BULK_MAX) })).mockRejectedValueOnce(new Error('Network down'))
    const { result, onWritten } = setup()
    act(() => result.current.remember([file(5, 11, Array.from({ length: SEGMENT_BULK_MAX + 2 }, (_, i) => seg(i + 1)))]))

    await act(() => result.current.undo())

    expect(onWritten).toHaveBeenCalledTimes(1)
    expect(toast.error).toHaveBeenCalledWith('Network down', expect.objectContaining({ id: 'undo-toast', description: expect.stringContaining('Undo again') }))
    expect(result.current.undoCount).toBe(2)
  })

  it('hands a file its task refused to onTaskLocked, undoes the others, and keeps the refused one undoable', async () => {
    const err = new ApiError(409, 'This task has an error.', { error: { code: 'task_errored', message: 'This task has an error.' } })
    mockBatch.mockRejectedValueOnce(err).mockResolvedValueOnce(ok({ applied: [{}] }))
    const { result, onTaskLocked, onWritten } = setup()
    act(() => result.current.remember([file(5, 11, [seg(1)]), file(6, 12, [seg(2)])]))

    await act(() => result.current.undo())

    expect(onTaskLocked).toHaveBeenCalledWith(err, 5)
    expect(onWritten).toHaveBeenCalledWith(expect.objectContaining({ writtenJobs: [6], reopenedJobs: [] }))
    expect(toast.error).not.toHaveBeenCalled()
    expect(toast.warning).toHaveBeenCalledWith('Reverted 1 segment.', inToast)
    expect(result.current.undoCount).toBe(1)
  })

  // Every file refused: the refusal notices say it all, and the progress
  // toast must not stay behind.
  it('takes the progress toast away when every file\'s task refuses', async () => {
    const err = new ApiError(409, 'This task has an error.', { error: { code: 'task_errored', message: 'This task has an error.' } })
    mockBatch.mockRejectedValue(err)
    const { result, onTaskLocked, onWritten } = setup()
    act(() => result.current.remember([file(5, 11, [seg(1)]), file(6, 12, [seg(2)])]))

    await act(() => result.current.undo())

    expect(onTaskLocked.mock.calls).toEqual([[err, 5], [err, 6]])
    expect(toast.dismiss).toHaveBeenCalledWith('undo-toast')
    expect(toast.success).not.toHaveBeenCalled()
    expect(toast.warning).not.toHaveBeenCalled()
    expect(onWritten).not.toHaveBeenCalled()
    expect(result.current.undoCount).toBe(2)
  })

  it('forgets the run when the editor moves to other files', () => {
    const { result, rerender } = setup('5')
    act(() => result.current.remember([file(5, 11, [seg(1)])]))
    rerender({ scopeKey: '6' })
    expect(result.current.undoCount).toBe(0)
  })
})
