import { describe, it, expect, vi, beforeEach } from 'vitest'
import { act, renderHook, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'

const mockSplit = vi.fn()
const mockJoin = vi.fn()
const mockIndex = vi.fn()
const mockUnjoin = vi.fn()
vi.mock('@/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api')>()
  return {
    ...actual,
    unjoinSegment: (...a: unknown[]) => mockUnjoin(...a),
    splitSegment: (...a: unknown[]) => mockSplit(...a),
    joinSegments: (...a: unknown[]) => mockJoin(...a),
    getEditorIndex: (...a: unknown[]) => mockIndex(...a),
  }
})

const mockToastSuccess = vi.fn()
vi.mock('sonner', async (importOriginal) => {
  const actual = await importOriginal<typeof import('sonner')>()
  return { ...actual, toast: Object.assign((...a: unknown[]) => actual.toast(...(a as Parameters<typeof actual.toast>)), actual.toast, { success: (...a: unknown[]) => mockToastSuccess(...a) }) }
})

import { indexLookup, type IndexRow } from '@/lib/editor-index'
import { queryKeys } from '@/lib/query-keys'
import { useSegmentSplitJoin } from './useSegmentSplitJoin'

const SCOPE = '5:1,2'

/** Index rows of translations 21, 22, 23: 21 and 22 are sentences of one
 *  paragraph, 23 starts the next paragraph. */
const rows = [
  { translationId: 21, joinsNext: true, joinsNextParagraph: false, fileIdx: 0 },
  { translationId: 22, joinsNext: true, joinsNextParagraph: true, fileIdx: 0 },
  { translationId: 23, joinsNext: false, joinsNextParagraph: false, fileIdx: 0 },
] as IndexRow[]

function setup(fileFormat = 'docx', projectId: number | null = 5) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  const view = renderHook(
    () => useSegmentSplitJoin({ editorId: SCOPE, projectId, rows, files: [{ file_format: fileFormat }], lookup: indexLookup(rows), openTranslation: () => {} }),
    { wrapper },
  )
  qc.setQueryData([...queryKeys.job.editorRows(SCOPE), 0, 1], [
    { segment: { id: 1 }, translation: { id: 21, updated_at: 'v21' } },
    { segment: { id: 2 }, translation: { id: 22, updated_at: 'v22' } },
    { segment: { id: 3 }, translation: { id: 23, updated_at: 'v23' } },
  ])
  return { ...view, qc }
}

beforeEach(() => {
  mockSplit.mockReset().mockResolvedValue({ translation_ids: [30] })
  mockJoin.mockReset().mockResolvedValue({ translation_ids: [20] })
  mockIndex.mockReset().mockResolvedValue({ segment_ids: [], files: [] })
  mockUnjoin.mockReset().mockResolvedValue({ translation_ids: [21, 22] })
  mockToastSuccess.mockReset()
})

describe('useSegmentSplitJoin in a multi-file editor', () => {
  it('splits through the row\'s own job and reloads the editor\'s index', async () => {
    const { result } = setup()
    await act(() => result.current.split.mutateAsync({ jobId: 2, req: { translation_id: 21, offset: 3, expected_updated_at: 'v' } }))
    expect(mockSplit).toHaveBeenCalledWith(2, { translation_id: 21, offset: 3, expected_updated_at: 'v' })
    await waitFor(() => expect(mockIndex).toHaveBeenCalledWith(SCOPE))
  })

  it('joins through the job with the versions the editor\'s rows hold', async () => {
    const { result } = setup()
    act(() => result.current.joinTranslations(2, [21, 22]))
    expect(result.current.joinWarning.open).toBe(false)
    await waitFor(() => expect(mockJoin).toHaveBeenCalledWith(2, [
      { translation_id: 21, expected_updated_at: 'v21' },
      { translation_id: 22, expected_updated_at: 'v22' },
    ]))
    await waitFor(() => expect(mockIndex).toHaveBeenCalledWith(SCOPE))
  })
})

describe('useSegmentSplitJoin, a join of two paragraphs', () => {
  const twoRows = (first = 'v22') => [
    { translation_id: 22, expected_updated_at: first },
    { translation_id: 23, expected_updated_at: 'v23' },
  ]

  it('asks the server first, then warns, and joins once confirmed', async () => {
    const { result } = setup()
    act(() => result.current.joinTranslations(2, [22, 23], { 22: 'saved' }))
    await waitFor(() => expect(result.current.joinWarning.open).toBe(true))
    expect(mockJoin).toHaveBeenCalledTimes(1)
    expect(mockJoin).toHaveBeenCalledWith(2, twoRows('saved'), { dryRun: true })

    act(() => result.current.joinWarning.onConfirm())
    await waitFor(() => expect(mockJoin).toHaveBeenCalledTimes(2))
    expect(mockJoin).toHaveBeenLastCalledWith(2, twoRows('saved'))
  })

  it('warns at once in a PDF, whose check would read the scan again', async () => {
    const { result } = setup('pdf')
    act(() => result.current.joinTranslations(2, [22, 23], { 22: 'saved' }))
    expect(result.current.joinWarning.open).toBe(true)
    expect(mockJoin).not.toHaveBeenCalled()

    act(() => result.current.joinWarning.onConfirm())
    await waitFor(() => expect(mockJoin).toHaveBeenCalledWith(2, twoRows('saved')))
    expect(mockJoin).toHaveBeenCalledTimes(1)
  })

  it('shows no warning for a join the server refuses', async () => {
    mockJoin.mockRejectedValueOnce(new Error('These paragraphs cannot be joined'))
    const { result } = setup()
    const onJoined = vi.fn()
    act(() => result.current.joinTranslations(2, [22, 23], {}, onJoined))
    await waitFor(() => expect(mockJoin).toHaveBeenCalledTimes(1))
    await waitFor(() => expect(result.current.pending).toBe(false))
    expect(result.current.joinWarning.open).toBe(false)
    expect(mockJoin).toHaveBeenCalledTimes(1)
    expect(onJoined).not.toHaveBeenCalled()
  })

  it('joins nothing when cancelled, and leaves the selection alone', async () => {
    const { result } = setup()
    const onJoined = vi.fn()
    act(() => result.current.joinTranslations(2, [22, 23], {}, onJoined))
    await waitFor(() => expect(result.current.joinWarning.open).toBe(true))
    act(() => result.current.joinWarning.onOpenChange(false))
    expect(result.current.joinWarning.open).toBe(false)
    expect(mockJoin).toHaveBeenCalledTimes(1) // the dry run only
    expect(onJoined).not.toHaveBeenCalled()
  })
})

describe('useSegmentSplitJoin, the selection', () => {
  it('is cleared once a join succeeds', async () => {
    const { result } = setup()
    const onJoined = vi.fn()
    act(() => result.current.joinTranslations(2, [21, 22], {}, onJoined))
    await waitFor(() => expect(onJoined).toHaveBeenCalledOnce())
  })

  it('stays when the join fails', async () => {
    mockJoin.mockRejectedValueOnce(new Error('Only rows that follow each other can be joined.'))
    const { result } = setup()
    const onJoined = vi.fn()
    act(() => result.current.joinTranslations(2, [21, 22], {}, onJoined))
    await waitFor(() => expect(mockJoin).toHaveBeenCalledTimes(1))
    await waitFor(() => expect(result.current.pending).toBe(false))
    expect(onJoined).not.toHaveBeenCalled()
  })
})

describe('useSegmentSplitJoin, undo of a join', () => {
  it('remembers the row a join made, undoes it through its job, then forgets it', async () => {
    mockJoin.mockResolvedValue({ translation_ids: [21] })
    const { result } = setup()
    expect(result.current.lastJoinedId).toBeNull()
    act(() => result.current.joinTranslations(2, [21, 22]))
    await waitFor(() => expect(result.current.lastJoinedId).toBe(21))

    act(() => result.current.undoJoin(2, 21))
    await waitFor(() => expect(mockUnjoin).toHaveBeenCalledWith(2, 21))
    await waitFor(() => expect(result.current.lastJoinedId).toBeNull())
    await waitFor(() => expect(mockIndex).toHaveBeenCalledWith(SCOPE))
  })

  it('drops the cached pages, whose versions an undo makes too new', async () => {
    const { result, qc } = setup()
    expect(qc.getQueriesData({ queryKey: queryKeys.job.editorRows(SCOPE) })).toHaveLength(1)
    act(() => result.current.undoJoin(2, 21))
    await waitFor(() => expect(mockUnjoin).toHaveBeenCalled())
    await waitFor(() => expect(qc.getQueriesData({ queryKey: queryKeys.job.editorRows(SCOPE) }).every(([, d]) => d === undefined)).toBe(true))
  })

  it('forgets the joined row after a split', async () => {
    mockJoin.mockResolvedValue({ translation_ids: [21] })
    const { result } = setup()
    act(() => result.current.joinTranslations(2, [21, 22]))
    await waitFor(() => expect(result.current.lastJoinedId).toBe(21))
    await act(() => result.current.split.mutateAsync({ jobId: 2, req: { translation_id: 21, offset: 3, expected_updated_at: 'v' } }))
    expect(result.current.lastJoinedId).toBeNull()
  })

  it('leaves Ctrl+Z alone once the row was saved after the join', async () => {
    mockJoin.mockResolvedValue({ translation_ids: [21] })
    const { result } = setup()
    act(() => result.current.joinTranslations(2, [21, 22]))
    await waitFor(() => expect(mockIndex).toHaveBeenCalled())
    await act(() => new Promise(r => setTimeout(r, 0)))

    let handled = true
    act(() => { handled = result.current.undoJoin(2, 21, 'v21-saved') })
    expect(handled).toBe(false)
    expect(mockUnjoin).not.toHaveBeenCalled()
    expect(result.current.lastJoinedId).toBeNull()
  })

  it('undoes while the row is as the join left it', async () => {
    mockJoin.mockResolvedValue({ translation_ids: [21] })
    const { result } = setup()
    act(() => result.current.joinTranslations(2, [21, 22]))
    await waitFor(() => expect(mockIndex).toHaveBeenCalled())
    await act(() => new Promise(r => setTimeout(r, 0)))

    let handled = false
    act(() => { handled = result.current.undoJoin(2, 21, 'v21') })
    expect(handled).toBe(true)
    await waitFor(() => expect(mockUnjoin).toHaveBeenCalledWith(2, 21))
  })

  it('compares with the version of the newest join when two joins overlap', async () => {
    let firstRefetch: (v: unknown) => void = () => {}
    mockIndex.mockImplementationOnce(() => new Promise(r => { firstRefetch = r }))
    mockJoin.mockResolvedValueOnce({ translation_ids: [21] }).mockResolvedValueOnce({ translation_ids: [23] })
    const { result } = setup()
    act(() => result.current.joinTranslations(2, [21, 22]))
    await waitFor(() => expect(result.current.lastJoinedId).toBe(21))
    act(() => result.current.joinTranslations(2, [21, 22])) // the server's answer names the new row
    await waitFor(() => expect(result.current.lastJoinedId).toBe(23))
    await act(() => new Promise(r => setTimeout(r, 0)))
    // The first join's page load ends last.
    await act(async () => { firstRefetch({ segment_ids: [], files: [] }); await new Promise(r => setTimeout(r, 0)) })

    let handled = false
    act(() => { handled = result.current.undoJoin(2, 23, 'v23') })
    expect(handled).toBe(true)
    await waitFor(() => expect(mockUnjoin).toHaveBeenCalledWith(2, 23))
  })

  it('leaves the decision to the server when it has no version to compare', async () => {
    const { result } = setup()
    let handled = false
    act(() => { handled = result.current.undoJoin(2, 21, 'v21-saved') })
    expect(handled).toBe(true)
    await waitFor(() => expect(mockUnjoin).toHaveBeenCalledWith(2, 21))
  })

  it('offers Undo on the message a join shows', async () => {
    mockJoin.mockResolvedValue({ translation_ids: [21] })
    const { result } = setup()
    act(() => result.current.joinTranslations(2, [21, 22]))
    await waitFor(() => expect(mockToastSuccess).toHaveBeenCalled())
    const [message, opts] = mockToastSuccess.mock.calls[0] as [string, { action: { label: string; onClick: () => void } }]
    expect(message).toBe('Segments joined.')
    expect(opts.action.label).toBe('Undo')

    act(() => opts.action.onClick())
    await waitFor(() => expect(mockUnjoin).toHaveBeenCalledWith(2, 21))
  })
})
