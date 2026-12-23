import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { renderHook, act } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import type { TMImport } from '@/api/tms'

import { useTMImport } from './useTMImport'
import { queryKeys } from '@/lib/query-keys'

const importTMFile = vi.fn()
const listTMImports = vi.fn()
vi.mock('@/api/tms', () => ({
  importTMFile: (...args: unknown[]) => importTMFile(...args),
  listTMImports: (...args: unknown[]) => listTMImports(...args),
}))

const toastError = vi.fn()
vi.mock('sonner', () => ({
  toast: { info: vi.fn(), error: (...args: unknown[]) => toastError(...args) },
}))

function imp(status: string): TMImport {
  return {
    id: 5, tm_id: 70, tenant_id: 1, file_name: 'file.tmx', status,
    total_units: 10, imported: status === 'completed' ? 10 : 0, skipped: 0, breakdown: {}, on_conflict: 'newest', error_message: null,
    created_at: '2026-11-30T10:00:00Z', updated_at: '2026-11-30T10:00:05Z',
  }
}

const file = new File(['<tmx/>'], 'file.tmx')

function renderImport() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  return { ...renderHook(() => useTMImport(70), { wrapper }), qc }
}

/** Lets the pending poll run, and the one a second later. */
const nextPoll = () => act(async () => { await vi.advanceTimersByTimeAsync(1000) })

beforeEach(() => {
  vi.useFakeTimers()
  importTMFile.mockReset()
  importTMFile.mockReturnValue({ promise: Promise.resolve(imp('processing')), abort: () => {} })
  listTMImports.mockReset()
  toastError.mockReset()
})
afterEach(() => {
  vi.useRealTimers()
})

describe('useTMImport', () => {
  it('follows the import until it completes, then names it as finished', async () => {
    listTMImports.mockResolvedValueOnce([imp('processing')]).mockResolvedValue([imp('completed')])
    const { result } = renderImport()
    await act(async () => { await result.current.start(file) })
    expect(result.current.activeImport?.status).toBe('processing')
    expect(result.current.finishedId).toBeNull()
    await nextPoll()
    expect(result.current.activeImport).toBeNull()
    expect(result.current.finishedId).toBe(5)
  })

  it('follows an import that waits to start until it completes', async () => {
    listTMImports.mockResolvedValueOnce([imp('pending')]).mockResolvedValueOnce([imp('pending')]).mockResolvedValue([imp('completed')])
    const { result } = renderImport()
    await act(async () => { await result.current.start(file) })
    await nextPoll()
    expect(result.current.activeImport?.status).toBe('pending')
    await nextPoll()
    expect(result.current.finishedId).toBe(5)
  })

  it("puts the running import in the TM's import list, for the menu and the history that read it", async () => {
    const older: TMImport = { ...imp('completed'), id: 4, file_name: 'older.tmx' }
    listTMImports.mockResolvedValue([imp('processing'), older])
    const { result, qc } = renderImport()
    qc.setQueryData(queryKeys.tm.imports(70), [older])
    await act(async () => { await result.current.start(file) })
    expect(result.current.activeImport?.status).toBe('processing')
    expect(qc.getQueryData(queryKeys.tm.imports(70))).toEqual([imp('processing'), older])
  })

  it('keeps following after a poll fails', async () => {
    listTMImports.mockRejectedValueOnce(new Error('network')).mockResolvedValue([imp('completed')])
    const { result } = renderImport()
    await act(async () => { await result.current.start(file) })
    expect(result.current.activeImport).not.toBeNull()
    expect(result.current.finishedId).toBeNull()
    await nextPoll()
    expect(result.current.finishedId).toBe(5)
    expect(result.current.activeImport).toBeNull()
    expect(toastError).not.toHaveBeenCalled()
  })

  it('gives up when the polls keep failing, and says where the result is', async () => {
    listTMImports.mockRejectedValue(new Error('network'))
    const { result } = renderImport()
    await act(async () => { await result.current.start(file) })
    for (let i = 0; i < 40; i++) await nextPoll()
    expect(result.current.activeImport).toBeNull()
    expect(result.current.finishedId).toBeNull()
    expect(toastError).toHaveBeenCalledTimes(1)
    expect(toastError.mock.calls[0][0]).toMatch(/Import history/)
    const calls = listTMImports.mock.calls.length
    await nextPoll()
    expect(listTMImports.mock.calls.length).toBe(calls)
  })

  it('stops following an import the TM no longer lists', async () => {
    listTMImports.mockResolvedValue([])
    const { result } = renderImport()
    await act(async () => { await result.current.start(file) })
    expect(result.current.activeImport).toBeNull()
    expect(result.current.finishedId).toBeNull()
    const calls = listTMImports.mock.calls.length
    await nextPoll()
    expect(listTMImports.mock.calls.length).toBe(calls)
  })

  it('stops polling once the page is left', async () => {
    listTMImports.mockResolvedValue([imp('processing')])
    const { result, unmount } = renderImport()
    await act(async () => { await result.current.start(file) })
    await nextPoll()
    const calls = listTMImports.mock.calls.length
    unmount()
    await vi.advanceTimersByTimeAsync(5000)
    expect(listTMImports.mock.calls.length).toBe(calls)
  })
})
