import { describe, it, expect, vi } from 'vitest'
import { act, renderHook } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'

const mockRun = vi.fn()
const mockToast = vi.hoisted(() => vi.fn())
vi.mock('sonner', () => ({ toast: { success: mockToast, error: vi.fn() } }))
vi.mock('@/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api')>()
  return {
    ...actual,
    runEditorQA: (...a: unknown[]) => mockRun(...a),
    getEditorQAReport: async () => ({ summary: { error: 0, warning: 0, info: 0, ignored: 0 }, results: [], profile_assigned: true }),
  }
})

import { useScopeQARun } from './useScopeQARun'

describe('useScopeQARun', () => {
  it('runs a large editor\'s files in several requests and keeps every outcome', async () => {
    const jobIds = Array.from({ length: 30 }, (_, i) => i + 1)
    mockRun.mockImplementation(async (_id: string, opts: { jobIds: number[] }) =>
      opts.jobIds.map(job_id => ({ job_id, outcome: 'done', issues: 0, excluded: 0 })))
    const qc = new QueryClient({ defaultOptions: { mutations: { retry: false } } })
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
    const { result } = renderHook(() => useScopeQARun({
      editorId: '5:1,2', jobIds, fileName: String, beforeRun: () => Promise.resolve(),
    }), { wrapper })

    const out = await act(() => result.current.mutateAsync({}))
    expect(mockRun.mock.calls.map(c => c[1].jobIds.length)).toEqual([25, 5])
    expect(out.results.map(r => r.job_id)).toEqual(jobIds)
  })

  it('sends a one-off scope with every chunk of a run on every file, never with a selection', async () => {
    mockRun.mockReset()
    mockRun.mockImplementation(async (_id: string, opts: { jobIds?: number[] }) =>
      (opts.jobIds ?? [1]).map(job_id => ({ job_id, outcome: 'done', issues: 0, excluded: 2 })))
    const qc = new QueryClient({ defaultOptions: { mutations: { retry: false } } })
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
    const jobIds = Array.from({ length: 30 }, (_, i) => i + 1)
    const { result } = renderHook(() => useScopeQARun({
      editorId: '5:1,2', jobIds, fileName: String, beforeRun: () => Promise.resolve(),
    }), { wrapper })
    const scope = { exclude_locked: true, exclude_origins: ['ice'], exclude_statuses: [] }

    await act(() => result.current.mutateAsync({ scope }))
    expect(mockRun.mock.calls.map(c => c[1].scope)).toEqual([scope, scope])
    // Every file's left-out rows add up in the message: 30 files, 2 each.
    expect(mockToast).toHaveBeenLastCalledWith('QA completed: 0 issue(s) found; 60 segments left out by the QA scope')

    mockRun.mockClear()
    await act(() => result.current.mutateAsync({ ids: [7, 8] }))
    expect(mockRun.mock.calls[0][1]).toEqual({ translationIds: [7, 8] })
    // The selection's message names the rows the scope left out.
    expect(mockToast).toHaveBeenLastCalledWith('QA on 0 segments: 0 issue(s) found; 2 segments left out by the QA scope')
  })
})
