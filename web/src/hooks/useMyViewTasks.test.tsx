// Which of a filtered view's tasks the multi-file editor works on: the
// user's own tasks whatever their role, the one the Tasks card named, and
// none when several are open and no card named one.
import { afterEach, describe, expect, it, vi } from 'vitest'
import { act, renderHook, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'

import { ApiError, type FilteredView, type FilteredViewTask } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { findViewTaskIds, useMyViewTasks } from './useMyViewTasks'

const task = (id: number, assignedTo: number, status: 'open' | 'completed' = 'open'): FilteredViewTask => ({
  id, order: id, kind: id === 1 ? 'repetitions' : 'rest', min_match: null, max_match: null, assigned_to: assignedTo,
  assignee_name: null, deadline: null, status, completed_at: null, segments: 0, words: 0, confirmed: 0,
})
const view: FilteredView = {
  id: 9, project_id: 1, target_language: 'de', workflow_step_id: 1, step_name: 'Translate', state: 'ready', failure_reason: null, done_at: null, created_at: '',
  members: [{ task_id: 50, job_id: 100, file_id: 1, file_name: 'a', status: 'in_progress' }],
  tasks: [task(1, 7), task(2, 7)],
}
const getFilteredView = vi.fn()
vi.mock('@/api', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api')>()),
  getFilteredView: (...a: unknown[]) => getFilteredView(...a),
}))

function run(userId: number, writesAnywhere: boolean, viewTaskId: number | null, qc = new QueryClient()) {
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  return renderHook(() => useMyViewTasks(9, userId, writesAnywhere, viewTaskId), { wrapper })
}

afterEach(() => vi.useRealTimers())

describe('useMyViewTasks', () => {
  it("gives a manager their own tasks of the view, without limiting their writes", async () => {
    getFilteredView.mockResolvedValue({ ...view, tasks: [task(1, 7), task(2, 8)] })
    const { result } = run(7, true, null)
    await waitFor(() => expect(result.current.view).not.toBeNull())
    expect(result.current.limited).toBe(false)
    expect(result.current.mine.map(t => t.id)).toEqual([1])
    expect(result.current.current?.id).toBe(1)
    expect(result.current.lockReason({ viewTaskId: 2 })).toBeNull()
  })

  it('works on the task the Tasks card named, and may write any open task of theirs', async () => {
    getFilteredView.mockResolvedValue(view)
    const { result } = run(7, false, 2)
    await waitFor(() => expect(result.current.view).not.toBeNull())
    expect(result.current.current?.id).toBe(2)
    expect(result.current.ambiguous).toBe(false)
    expect(result.current.lockReason({ viewTaskId: 1 })).toBeNull()
    expect(result.current.lockReason({ viewTaskId: 2 })).toBeNull()
  })

  it('works on no task when several are open and no card named one', async () => {
    getFilteredView.mockResolvedValue(view)
    const { result } = run(7, false, null)
    await waitFor(() => expect(result.current.view).not.toBeNull())
    expect(result.current.current).toBeNull()
    expect(result.current.ambiguous).toBe(true)
  })

  it('works on the one open task when only one is open', async () => {
    getFilteredView.mockResolvedValue({ ...view, tasks: [task(1, 7, 'completed'), task(2, 7)] })
    const { result } = run(7, false, null)
    await waitFor(() => expect(result.current.view).not.toBeNull())
    expect(result.current.current?.id).toBe(2)
  })
})

describe('useMyViewTasks while the view is busy', () => {
  // The joined job's detail stands for the editor's data: it names the view.
  const jobKey = queryKeys.job.detail(100)
  function withJobCached() {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    qc.setQueryData(jobKey, { id: 100 })
    return qc
  }

  it('locks every row of a view being cancelled, then reads the joined jobs again once it is gone', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    getFilteredView.mockReset().mockResolvedValue({ ...view, state: 'cancelling' })
    const qc = withJobCached()
    const { result } = run(7, false, null, qc)
    await waitFor(() => expect(result.current.view?.state).toBe('cancelling'))
    expect(result.current.lockReason({ viewTaskId: 1 })).toContain('being cancelled')
    expect(qc.getQueryState(jobKey)?.isInvalidated).toBe(false)

    getFilteredView.mockRejectedValue(new ApiError(404, 'not found'))
    await act(() => vi.advanceTimersByTimeAsync(3100))
    await waitFor(() => expect(qc.getQueryState(jobKey)?.isInvalidated).toBe(true))
  })

  it('reads the joined jobs again once a view being created is ready', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    getFilteredView.mockReset().mockResolvedValue({ ...view, state: 'creating' })
    const qc = withJobCached()
    const { result } = run(7, false, null, qc)
    await waitFor(() => expect(result.current.view?.state).toBe('creating'))

    getFilteredView.mockResolvedValue(view)
    await act(() => vi.advanceTimersByTimeAsync(3100))
    await waitFor(() => expect(result.current.view?.state).toBe('ready'))
    expect(qc.getQueryState(jobKey)?.isInvalidated).toBe(true)
  })

  it('reads the view again while its files move on, then the joined jobs once they have', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const allDone = { ...view, tasks: view.tasks.map(t => ({ ...t, status: 'completed' as const })) }
    getFilteredView.mockReset().mockResolvedValue(allDone)
    const qc = withJobCached()
    const { result } = run(7, false, null, qc)
    await waitFor(() => expect(result.current.view).not.toBeNull())
    const before = getFilteredView.mock.calls.length
    await act(() => vi.advanceTimersByTimeAsync(3100))
    expect(getFilteredView.mock.calls.length).toBeGreaterThan(before)
    expect(qc.getQueryState(jobKey)?.isInvalidated).toBe(false)

    getFilteredView.mockResolvedValue({ ...allDone, done_at: '2026-12-10T10:00:00Z', members: view.members.map(m => ({ ...m, status: 'completed' })) })
    await act(() => vi.advanceTimersByTimeAsync(3100))
    await waitFor(() => expect(qc.getQueryState(jobKey)?.isInvalidated).toBe(true))
  })

  it('leaves the joined jobs alone while the view stays ready', async () => {
    getFilteredView.mockReset().mockResolvedValue(view)
    const qc = withJobCached()
    const { result } = run(7, false, null, qc)
    await waitFor(() => expect(result.current.view).not.toBeNull())
    expect(qc.getQueryState(jobKey)?.isInvalidated).toBe(false)
  })
})

describe('findViewTaskIds', () => {
  it('names the task the editor was opened on', () => {
    expect(findViewTaskIds(2, { limited: true, mine: [task(1, 7), task(2, 7)] })).toEqual([2])
  })
  it("names a linguist's open tasks when no task was opened, and none for a manager", () => {
    expect(findViewTaskIds(null, { limited: true, mine: [task(1, 7), task(2, 7, 'completed')] })).toEqual([1])
    expect(findViewTaskIds(null, { limited: true, mine: [] })).toBeUndefined()
    expect(findViewTaskIds(null, { limited: false, mine: [task(1, 7)] })).toBeUndefined()
  })
})
