import { describe, it, expect, vi, beforeEach } from 'vitest'
import { act, renderHook } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { queryKeys } from '@/lib/query-keys'

const calls: string[] = []
const mockRun = vi.fn()
const mockExport = vi.fn()
const toastWarning = vi.fn()
vi.mock('sonner', async (importOriginal) => {
  const actual = await importOriginal<typeof import('sonner')>()
  return { ...actual, toast: Object.assign(actual.toast, { warning: (m: string) => toastWarning(m) }) }
})
vi.mock('@/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api')>()
  return {
    ...actual,
    runEditorQA: (...a: unknown[]) => { calls.push('run'); return mockRun(...a) },
    exportEditorQAReport: (...a: unknown[]) => { calls.push('export'); return mockExport(...a) },
  }
})

import { useQAReportExport } from './useQAReportExport'

const staleReport = { summary: { error: 3, warning: 0, info: 0, ignored: 0 }, results: [], profile_assigned: true }

function setup(editorId: number | string, jobIds: number[], archived = false) {
  const qc = new QueryClient({ defaultOptions: { mutations: { retry: false } } })
  qc.setQueryData(queryKeys.job.qaReport(editorId), staleReport)
  for (const id of jobIds) qc.setQueryData(queryKeys.job.analysis(id), {})
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  const beforeRun = vi.fn(async () => { calls.push('save') })
  const { result } = renderHook(() => useQAReportExport({
    editorId, jobIds, fileName: id => `file-${id}`, beforeRun, archived,
  }), { wrapper })
  const reloaded = () => [queryKeys.job.qaReport(editorId), ...jobIds.map(id => queryKeys.job.analysis(id))]
    .every(key => qc.getQueryState(key)?.isInvalidated)
  return { result, reloaded }
}

beforeEach(() => {
  calls.length = 0
  mockRun.mockReset()
  mockExport.mockReset().mockResolvedValue(undefined)
  toastWarning.mockReset()
})

describe('useQAReportExport', () => {
  it('a multi-file editor saves, runs QA on every file in parts, then exports and reloads the findings', async () => {
    const jobIds = Array.from({ length: 30 }, (_, i) => i + 1)
    mockRun.mockImplementation(async (_id: string, opts: { jobIds: number[] }) =>
      opts.jobIds.map(job_id => ({ job_id, outcome: 'done', issues: 0 })))
    const { result, reloaded } = setup('5:1,2', jobIds)

    await act(() => result.current.mutateAsync())
    expect(calls).toEqual(['save', 'run', 'run', 'export'])
    expect(mockRun.mock.calls.flatMap(c => c[1].jobIds)).toEqual(jobIds)
    expect(mockExport).toHaveBeenCalledWith('5:1,2')
    expect(reloaded()).toBe(true)
  })

  it('downloads nothing when QA could not check a file, names it in a warning only, and reloads the findings', async () => {
    mockRun.mockResolvedValue([{ job_id: 1, outcome: 'done', issues: 0 }, { job_id: 2, outcome: 'failed', issues: 0 }])
    const { result, reloaded } = setup('5:1,2', [1, 2])

    const out = await act(() => result.current.mutateAsync())
    expect(mockExport).not.toHaveBeenCalled()
    expect(toastWarning).toHaveBeenCalledWith('QA could not check file-2. Run it again. The QA report was not downloaded.')
    // No error carries the name: errors go to error tracking.
    expect(result.current.error).toBeNull()
    expect(out.stopped).toContain('file-2')
    expect(reloaded()).toBe(true)
  })

  it('reloads the findings when the download fails after QA ran', async () => {
    mockRun.mockResolvedValue([{ job_id: 1, outcome: 'done', issues: 0 }])
    mockExport.mockRejectedValue(new Error('refused'))
    const { result, reloaded } = setup('5:1', [1])

    await expect(act(() => result.current.mutateAsync())).rejects.toThrow('refused')
    expect(reloaded()).toBe(true)
  })

  it('a multi-file editor of an archived project downloads the stored findings without a run', async () => {
    const { result } = setup('5:1,2', [1, 2], true)

    await act(() => result.current.mutateAsync())
    expect(calls).toEqual(['save', 'export'])
    expect(mockExport).toHaveBeenCalledWith('5:1,2')
  })

  it('one job exports after saving, and leaves the QA run to the server', async () => {
    const { result, reloaded } = setup(7, [7])

    await act(() => result.current.mutateAsync())
    expect(calls).toEqual(['save', 'export'])
    expect(mockExport).toHaveBeenCalledWith(7)
    expect(reloaded()).toBe(true)
  })
})
