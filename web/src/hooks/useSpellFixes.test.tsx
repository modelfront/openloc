// Which spell corrections can be undone, and what their Undo saves back; and
// the fix menu waiting for the word segmenter in text written without spaces.
//
// Anti-tautology: passing `undoable` as false from `onApplyAll` or from
// `applyScope` makes the first test or "remembers a wide scope of the fix
// menu" fail; passing it as true from `onApply` makes "does not remember a
// single Change" fail.
import { readFileSync } from 'node:fs'
import type { ReactNode } from 'react'
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { act, renderHook, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

const mockBatch = vi.fn()
const mockRows = vi.fn()
const mockCandidates = vi.fn()
vi.mock('../api/spellcheck', () => ({
  batchDraftTranslations: (...args: unknown[]) => mockBatch(...args),
}))
vi.mock('../api', async importOriginal => ({
  ...(await importOriginal<typeof import('../api')>()),
  getEditorRows: (...args: unknown[]) => mockRows(...args),
  getWordCandidates: (...args: unknown[]) => mockCandidates(...args),
}))
vi.mock('sonner', () => ({
  toast: { success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn(), loading: vi.fn(() => 'undo-toast'), dismiss: vi.fn() },
}))

import { toast } from 'sonner'
import { useSpellFixes } from './useSpellFixes'
import { UNDO_TOAST_MS } from '../lib/undo-toast'
import type { SpellError } from '../lib/spellcheck-run'
import { WORDSEG_WASM_PATH } from '../test/wordseg'

const BEFORE = '2026-11-20T09:00:00Z'
const AFTER = '2026-11-24T10:00:00Z'

const typo = (translationId: number): SpellError => ({
  translationId, segmentId: translationId + 1000, segmentIndex: 0, offset: 0, length: 5, word: 'Hallo',
  message: 'typo', suggestions: ['Hello'], ruleCategory: 'TYPOS', targetText: `Hallo ${translationId}`, sourceText: '',
})

/** The server's rows before a write, and its answer to one. */
const row = (id: number) => ({ translation: { id, segment_id: id + 1000, active_text: `Hallo ${id}`, updated_at: BEFORE } })
const saved = (fixes: { translation_id: number }[]) => ({
  applied: fixes.map(f => ({ id: f.translation_id, updated_at: AFTER })),
  conflicts: [], locked: [], held: [], rejected: [], taskReopened: false,
})

function setup(useHook = useSpellFixes) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const beforeUndo = vi.fn().mockResolvedValue(undefined)
  const hook = renderHook(
    () => useHook({
      editorId: 5, pid: 1, fileOf: () => ({ jobId: 5, fileId: 11 }), targetLanguage: 'de', isAdmin: false,
      activeTranslationId: 9, scopeKey: '5', beforeUndo,
    }),
    { wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider> },
  )
  return { ...hook, beforeUndo }
}

/** The Undo of the last success toast that carries one. */
function toastUndo(): () => void {
  const withAction = [...vi.mocked(toast.success).mock.calls].reverse().find(c => c[1]?.action)
  const action = withAction?.[1]?.action as { label: string; onClick: () => void } | undefined
  if (!action) throw new Error('no success toast offers Undo')
  expect(action.label).toBe('Undo')
  return action.onClick
}

beforeEach(() => {
  mockBatch.mockReset().mockImplementation(async (_fileId: number, fixes: { translation_id: number }[]) => saved(fixes))
  mockRows.mockReset().mockImplementation(async (_editorId: number, segmentIds: number[]) => segmentIds.map(id => row(id - 1000)))
  mockCandidates.mockReset()
  vi.mocked(toast.success).mockClear()
  vi.mocked(toast.loading).mockClear()
})

afterEach(() => vi.restoreAllMocks())

/** The hook with a word segmenter of its own, not loaded yet (the modules are
 *  imported afresh); its download is served the real file. */
async function setupWithSegmenterNotLoaded() {
  const wasm = readFileSync(WORDSEG_WASM_PATH)
  vi.spyOn(globalThis, 'fetch').mockImplementation(async () => new Response(wasm, { headers: { 'Content-Type': 'application/wasm' } }))
  vi.resetModules()
  const { isWordSegReady } = await import('../lib/word-boundary')
  expect(isWordSegReady()).toBe(false)
  return setup((await import('./useSpellFixes')).useSpellFixes)
}

/** A word glued to Japanese: whole words there need the word segmenter. */
const GLUED = 'Windwosを開く'
const gluedCandidate = () => mockCandidates.mockResolvedValue([{ id: 1, segment_id: 1001, active_text: GLUED, locked: false }])

describe('useSpellFixes', () => {
  it('remembers a Change all, offers Undo in its toast, and Undo saves the old text back', async () => {
    const { result, beforeUndo } = setup()

    await act(async () => { await result.current.spellReview.onApplyAll([typo(1), typo(2)], 'Hello', false) })

    expect(result.current.spellReview.undo?.count).toBe(2)
    // One toast, the one with Undo: not a second plain one beside it.
    expect(toast.success).toHaveBeenCalledTimes(1)
    expect(toast.success).toHaveBeenCalledWith('Corrected 2 segments', expect.objectContaining({ duration: UNDO_TOAST_MS }))

    act(() => toastUndo()())
    await waitFor(() => expect(mockBatch).toHaveBeenCalledTimes(2))

    expect(beforeUndo).toHaveBeenCalledTimes(1)
    // The text from before the correction, against the version the correction wrote.
    expect(mockBatch.mock.calls[1]).toEqual([11, [
      { translation_id: 1, human_text: 'Hallo 1', human_rich_text: null, expected_updated_at: AFTER },
      { translation_id: 2, human_text: 'Hallo 2', human_rich_text: null, expected_updated_at: AFTER },
    ]])
    await waitFor(() => expect(result.current.spellReview.undo?.count).toBe(0))
    expect(toast.loading).toHaveBeenCalledWith('Undoing Change all: 0 of 2 segments…')
  })

  it('does not remember a single Change, and a later one leaves the last Change all undoable', async () => {
    const { result } = setup()

    await act(async () => { await result.current.spellReview.onApply(typo(1), 'Hello', false) })
    expect(result.current.spellReview.undo?.count).toBe(0)
    expect(toast.success).toHaveBeenCalledWith('Corrected 1 segment')

    await act(async () => { await result.current.spellReview.onApplyAll([typo(2), typo(3)], 'Hello', false) })
    await act(async () => { await result.current.spellReview.onApply(typo(4), 'Hello', false) })
    expect(result.current.spellReview.undo?.count).toBe(2)
  })

  // Every file's task refused the write: nothing changed, so the earlier
  // Change all is still the one to undo.
  it('keeps the last Change all when the next one is refused by the task', async () => {
    const { result } = setup()
    await act(async () => { await result.current.spellReview.onApplyAll([typo(1), typo(2)], 'Hello', false) })

    const { ApiError } = await import('../api/request')
    mockBatch.mockRejectedValueOnce(new ApiError(409, 'This task is completed.', { error: { code: 'task_completed' } }))
    await act(async () => { await result.current.spellReview.onApplyAll([typo(3)], 'Hello', false) })

    expect(result.current.spellReview.undo?.count).toBe(2)
  })

  // The fix menu's wide scopes write the other segments; the open one (9) is
  // the editor's own.
  it('remembers a wide scope of the fix menu', async () => {
    mockCandidates.mockResolvedValue([9, 1, 2].map(id => ({ id, segment_id: id + 1000, active_text: `Hallo ${id}`, locked: false })))
    const { result } = setup()

    await act(async () => { await result.current.spellFixActions.applyScope('Hallo', 'Hello', 'nonlocked') })

    expect(mockBatch.mock.calls[0][1].map((f: { translation_id: number }) => f.translation_id)).toEqual([1, 2])
    expect(result.current.spellReview.undo?.count).toBe(2)
    expect(toastUndo()).toBeTypeOf('function')
  })

  // The fix menu waits for the segmenter instead of finding no word.
  it('waits for the word segmenter before fixing a word written against Japanese', async () => {
    gluedCandidate()
    mockRows.mockResolvedValue([{ translation: { id: 1, segment_id: 1001, active_text: GLUED, updated_at: BEFORE } }])
    const { result } = await setupWithSegmenterNotLoaded()

    await act(async () => { await result.current.spellFixActions.applyScope('Windwos', 'Windows', 'nonlocked') })

    expect(mockBatch).toHaveBeenCalledTimes(1)
    expect(mockBatch.mock.calls[0][1]).toEqual([expect.objectContaining({ translation_id: 1, human_text: 'Windowsを開く' })])
  })

  it('waits for the word segmenter before counting a word written against Japanese', async () => {
    gluedCandidate()
    const { result } = await setupWithSegmenterNotLoaded()

    expect(await result.current.spellFixActions.counts('Windwos')).toEqual({ all: 1, nonlocked: 1, locked: 0 })
  })
})
