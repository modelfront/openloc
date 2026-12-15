// Ctrl+Enter's move reads the statuses the index cache holds when it runs. A
// repetition's propagation patches the cache just before the move, and the
// grid has not re-rendered yet: the move must still skip that repetition.

import { describe, it, expect, vi } from 'vitest'
import type { ReactNode } from 'react'
import { renderHook } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { queryKeys } from '@/lib/query-keys'
import { indexLookup, type EditorIndexData, type IndexRow } from '@/lib/editor-index'

const toastInfo = vi.fn()
vi.mock('sonner', () => ({ toast: { info: (...a: unknown[]) => toastInfo(...a) } }))

import { useGoToNextToConfirm } from './useGoToNextToConfirm'

const JOB_ID = 7
const row = (status: string) => ({ translationId: 1, status, locked: false }) as IndexRow
const indexData = (rows: IndexRow[]): EditorIndexData =>
  ({ rows, lookup: indexLookup(rows), repetitionStats: { segments: 0, words: 0, characters: 0 }, files: [] })

describe('useGoToNextToConfirm', () => {
  it('skips a row the cache shows approved before the grid re-renders', () => {
    const qc = new QueryClient()
    qc.setQueryData(queryKeys.job.editorIndex(JOB_ID), indexData([row('approved'), row('needs_review'), row('needs_review')]))
    const switchActiveSegment = vi.fn()
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
    const { result } = renderHook(() => useGoToNextToConfirm(JOB_ID, switchActiveSegment), { wrapper })

    // The propagation approved row 1, the repetition right after the confirmed row 0.
    qc.setQueryData(queryKeys.job.editorIndex(JOB_ID), indexData([row('approved'), row('approved'), row('needs_review')]))
    result.current([0, 1, 2], 0)

    expect(switchActiveSegment).toHaveBeenCalledExactlyOnceWith(2)
  })

  // Ctrl+Enter on the last segment to confirm stays put: a message says why,
  // so the key does not look broken.
  it('stays and says so when no other row awaits a confirm', () => {
    toastInfo.mockClear()
    const qc = new QueryClient()
    qc.setQueryData(queryKeys.job.editorIndex(JOB_ID), indexData([row('needs_review'), row('approved')]))
    const switchActiveSegment = vi.fn()
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
    const { result } = renderHook(() => useGoToNextToConfirm(JOB_ID, switchActiveSegment), { wrapper })

    result.current([0, 1], 0)

    expect(switchActiveSegment).not.toHaveBeenCalled()
    expect(toastInfo).toHaveBeenCalledExactlyOnceWith('No other segment to confirm.', expect.anything())
  })

  it('says the message covers only the rows a filter shows', () => {
    toastInfo.mockClear()
    const qc = new QueryClient()
    // Row 2 awaits a confirm but the filter hides it.
    qc.setQueryData(queryKeys.job.editorIndex(JOB_ID), indexData([row('needs_review'), row('approved'), row('needs_review')]))
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
    const { result } = renderHook(() => useGoToNextToConfirm(JOB_ID, vi.fn()), { wrapper })

    result.current([0, 1], 0)

    expect(toastInfo).toHaveBeenCalledExactlyOnceWith('No other segment to confirm in the rows shown.', expect.anything())
  })
})
