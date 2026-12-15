import { describe, expect, it, vi } from 'vitest'
import { act, renderHook, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { useSegmentFiltering } from './useSegmentFiltering'
import { queryKeys } from '@/lib/query-keys'
import { trackPropagation } from '@/lib/propagation-guard'
import { indexLookup, type IndexLookup, type IndexRow } from '@/lib/editor-index'

vi.mock('@/hooks/useEditorRows', () => ({
  useEditorSearch: () => ({ matches: null, state: null }),
  useEditorEdits: () => ({ data: undefined }),
}))

const NONE = new Map()

/** A wrapper with its own query client, so each test reads its own cache. */
function withClient(qc = new QueryClient()) {
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  return { qc, wrapper }
}

/** The filtering of an empty editor whose open row has unsaved typing; its save waits for `release`. */
function renderDirty() {
  let release = () => {}
  const flushActiveDraft = vi.fn(() => new Promise<void>(r => { release = r }))
  const active = { activeSegmentIdxRef: { current: 0 }, activeRowDirtyRef: { current: true }, flushActiveDraft }
  const hook = renderHook(() => useSegmentFiltering({
    jid: 1, rows: [], lookup: undefined, qaResultsByTranslation: NONE, commentCountByTranslation: NONE, predictedBeforeStep: new Set(),
    commentCountsFailed: false, qaReportFailed: false, active,
  }), { wrapper: withClient().wrapper })
  return { hook, flushActiveDraft, release: () => release() }
}

describe('useSegmentFiltering changeFilters', () => {
  // The search commits on blur while the open row's typing saves; a pill
  // clicked in the same gesture must not undo it when both land.
  it('keeps every change made while the open row saves, in order', async () => {
    const { hook, flushActiveDraft, release } = renderDirty()
    act(() => hook.result.current.changeFilters({ searchText: 'hello' }))
    act(() => hook.result.current.changeFilters({ statuses: ['approved'] }))
    expect(hook.result.current.segmentFilters.searchText).toBe('')

    await act(async () => release())
    await waitFor(() => expect(hook.result.current.segmentFilters).toMatchObject({ searchText: 'hello', statuses: ['approved'] }))
    expect(flushActiveDraft).toHaveBeenCalledTimes(1)
  })
})

/** Index rows with a TM percentage each, in document order. */
function matchRows(percents: number[]): IndexRow[] {
  return percents.map((p, i) => ({
    segmentId: i + 1, translationId: i + 1, fileIdx: 0, origin: 'tm', tmMatch: p, targetRank: 0,
  }) as IndexRow)
}

describe('useSegmentFiltering sort', () => {
  function renderSorted(initial: IndexRow[], lookup: IndexLookup, wrapper = withClient().wrapper) {
    const idle = { activeSegmentIdxRef: { current: null }, activeRowDirtyRef: { current: false }, flushActiveDraft: vi.fn() }
    return renderHook(({ rows, lookup }) => useSegmentFiltering({
      jid: 1, rows, lookup, qaResultsByTranslation: NONE, commentCountByTranslation: NONE, predictedBeforeStep: new Set(),
      commentCountsFailed: false, qaReportFailed: false, active: idle,
    }), { initialProps: { rows: initial, lookup }, wrapper })
  }

  // A save replaces an index row and keeps the lookup: the row stays where
  // it is, until the sort is picked again or the index loads again.
  it('keeps a saved row in place until the sort is picked or the index loads again', () => {
    const loaded = matchRows([80, 95, 70])
    const lookup = indexLookup(loaded)
    const hook = renderSorted(loaded, lookup)
    act(() => hook.result.current.setSegmentSort('match_desc'))
    expect(hook.result.current.filteredIndices).toEqual([1, 0, 2])

    const saved = loaded.slice()
    saved[2] = { ...saved[2], tmMatch: 100 }
    hook.rerender({ rows: saved, lookup })
    expect(hook.result.current.filteredIndices).toEqual([1, 0, 2])

    act(() => hook.result.current.setSegmentSort('match_desc'))
    expect(hook.result.current.filteredIndices).toEqual([2, 1, 0])

    saved[0] = { ...saved[0], tmMatch: 101 }
    hook.rerender({ rows: saved.slice(), lookup: indexLookup(saved) })
    expect(hook.result.current.filteredIndices).toEqual([0, 2, 1])
  })

  // A save keeps a row's target rank as loaded, so a translation sort asks
  // for the index again: the rows edited since it loaded then sort by their
  // new text. The match sort reads what a save already updated.
  it('loads the index again when a translation sort is picked', async () => {
    const { qc, wrapper } = withClient()
    qc.setQueryData(queryKeys.job.editorIndex(1), 'loaded')
    const loaded = matchRows([80])
    const hook = renderSorted(loaded, indexLookup(loaded), wrapper)
    const stale = () => qc.getQueryState(queryKeys.job.editorIndex(1))?.isInvalidated

    act(() => hook.result.current.setSegmentSort('match_desc'))
    await act(async () => { await Promise.resolve() })
    expect(stale()).toBe(false)
    act(() => hook.result.current.setSegmentSort('target_asc'))
    await waitFor(() => expect(stale()).toBe(true))
  })

  // A reload that starts before a save is stored can answer with the row as
  // it was and overwrite the save's patch; it waits for the saves first.
  it('reloads the index for a translation sort only after the saves running then', async () => {
    const { qc, wrapper } = withClient()
    qc.setQueryData(queryKeys.job.editorIndex(1), 'loaded')
    let release = () => {}
    void qc.getMutationCache().build(qc, { mutationFn: () => new Promise<void>(r => { release = r }) }).execute(undefined)
    const loaded = matchRows([80])
    const hook = renderSorted(loaded, indexLookup(loaded), wrapper)
    const stale = () => qc.getQueryState(queryKeys.job.editorIndex(1))?.isInvalidated

    act(() => hook.result.current.setSegmentSort('target_asc'))
    await act(async () => { await Promise.resolve() })
    expect(stale()).toBe(false)
    await act(async () => release())
    await waitFor(() => expect(stale()).toBe(true))
  })

  it('saves the open row before reloading the index for a translation sort', async () => {
    const { qc, wrapper } = withClient()
    qc.setQueryData(queryKeys.job.editorIndex(1), 'loaded')
    let release = () => {}
    const flushActiveDraft = vi.fn(() => new Promise<void>(r => { release = r }))
    const dirty = { activeSegmentIdxRef: { current: 0 }, activeRowDirtyRef: { current: true }, flushActiveDraft }
    const hook = renderHook(() => useSegmentFiltering({
      jid: 1, rows: [], lookup: undefined, qaResultsByTranslation: NONE, commentCountByTranslation: NONE, predictedBeforeStep: new Set(),
      commentCountsFailed: false, qaReportFailed: false, active: dirty,
    }), { wrapper })
    const stale = () => qc.getQueryState(queryKeys.job.editorIndex(1))?.isInvalidated

    act(() => hook.result.current.setSegmentSort('target_desc'))
    expect(flushActiveDraft).toHaveBeenCalledTimes(1)
    expect(hook.result.current.segmentSort).toBe('target_desc')
    await act(async () => { await Promise.resolve() })
    expect(stale()).toBe(false)
    await act(async () => release())
    await waitFor(() => expect(stale()).toBe(true))
  })

  // A confirm's copy to its repetitions runs after the save's mutation ends;
  // the reload waits for it too, or its answer could undo the copies' patch.
  it('reloads the index for a translation sort only after the copies to repetitions', async () => {
    const { qc, wrapper } = withClient()
    qc.setQueryData(queryKeys.job.editorIndex(1), 'loaded')
    let release = () => {}
    trackPropagation(1, 'Hello', new Promise(r => { release = () => r(new Map()) }))
    const loaded = matchRows([80])
    const hook = renderSorted(loaded, indexLookup(loaded), wrapper)
    const stale = () => qc.getQueryState(queryKeys.job.editorIndex(1))?.isInvalidated

    act(() => hook.result.current.setSegmentSort('target_asc'))
    await act(async () => { await Promise.resolve() })
    expect(stale()).toBe(false)
    await act(async () => release())
    await waitFor(() => expect(stale()).toBe(true))
  })

  // A confirm made while the reload waits for a copy starts a save the
  // reload must wait for as well.
  it('waits again for a save that starts while it waits for a copy', async () => {
    const { qc, wrapper } = withClient()
    qc.setQueryData(queryKeys.job.editorIndex(1), 'loaded')
    let releaseCopy = () => {}
    trackPropagation(1, 'Bye', new Promise(r => { releaseCopy = () => r(new Map()) }))
    const loaded = matchRows([80])
    const hook = renderSorted(loaded, indexLookup(loaded), wrapper)
    const stale = () => qc.getQueryState(queryKeys.job.editorIndex(1))?.isInvalidated

    act(() => hook.result.current.setSegmentSort('target_asc'))
    await act(async () => { await Promise.resolve() })
    let releaseSave = () => {}
    void qc.getMutationCache().build(qc, { mutationFn: () => new Promise<void>(r => { releaseSave = r }) }).execute(undefined)
    await act(async () => releaseCopy())
    await act(async () => { await new Promise(r => setTimeout(r, 20)) })
    expect(stale()).toBe(false)
    await act(async () => releaseSave())
    await waitFor(() => expect(stale()).toBe(true))
  })
})
