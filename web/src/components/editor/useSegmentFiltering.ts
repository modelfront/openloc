import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useStableArray } from '@/hooks/useStableArray'
import { useEditorEdits, useEditorSearch } from '@/hooks/useEditorRows'
import { filterSegments, isEditFilterActive, DEFAULT_FILTERS, type SegmentFilters } from '@/lib/segment-filters'
import { inSortOrder, sortColumn, sortKeys, sortOrder, type SegmentSort } from '@/lib/segment-sort'
import { reloadEditorIndexAfterSaves } from '@/lib/query-invalidation'
import type { IndexLookup, IndexRow } from '@/lib/editor-index'
import type { QaFinding } from '@/lib/qa-findings'
import type { EditorId } from '@/lib/editor-scope'
import type { ActiveSegment } from './useActiveSegment'

interface Options {
  jid: EditorId
  rows: IndexRow[]
  /** The index's lookup: a new one means the index loaded again. */
  lookup: IndexLookup | undefined
  qaResultsByTranslation: Map<number, QaFinding[]>
  commentCountByTranslation: Map<number, number>
  predictedBeforeStep: Set<number>
  commentCountsFailed: boolean
  qaReportFailed: boolean
  /** The open row: a change that may hide it saves its typing first. */
  active: Pick<ActiveSegment, 'activeSegmentIdxRef' | 'activeRowDirtyRef' | 'flushActiveDraft'>
}

/**
 * The filter row's state, the sort, and the rows they leave, as positions in
 * the index, in the order the grid shows them. The text search runs on the
 * server over the whole file; the other filters run here over the index.
 */
export function useSegmentFiltering({
  jid, rows, lookup, qaResultsByTranslation, commentCountByTranslation, predictedBeforeStep, commentCountsFailed, qaReportFailed, active,
}: Options) {
  const [segmentFilters, setSegmentFilters] = useState<SegmentFilters>(DEFAULT_FILTERS)
  const [segmentSort, setSort] = useState<SegmentSort>('document')
  // Counts the picks, so picking the sort shown again re-sorts the rows.
  const [sortPicks, setSortPicks] = useState(0)
  const segmentSearchRef = useRef<HTMLInputElement>(null)
  const queryClient = useQueryClient()

  // `apply` runs only after the open row's draft is saved: a filter that
  // hides the row would take its unsaved edit along. With nothing to save it
  // runs at once, in the same event. A change made while the save runs waits
  // behind it, and each lands on the state as it is then, so none undoes
  // another.
  const { activeSegmentIdxRef, activeRowDirtyRef, flushActiveDraft } = active
  const pendingSave = useRef<Promise<void> | null>(null)
  const afterOpenRowSaved = useCallback((apply: () => void) => {
    if (!pendingSave.current && (activeSegmentIdxRef.current === null || !activeRowDirtyRef.current)) {
      apply()
      return
    }
    if (!pendingSave.current) {
      const save = flushActiveDraft().finally(() => { if (pendingSave.current === save) pendingSave.current = null })
      pendingSave.current = save
    }
    void pendingSave.current.then(apply)
  }, [activeSegmentIdxRef, activeRowDirtyRef, flushActiveDraft])

  const changeFilters = useCallback((patch: Partial<SegmentFilters>) => {
    afterOpenRowSaved(() => setSegmentFilters(f => ({ ...f, ...patch })))
  }, [afterOpenRowSaved])

  // A save keeps a row's target rank as loaded, so a translation sort loads
  // the index again, once the open row and every save still running are
  // stored; the rows edited since the last load then sort by their new text.
  const setSegmentSort = useCallback((sort: SegmentSort) => {
    setSort(sort)
    setSortPicks(n => n + 1)
    if (sortColumn(sort) === 'target') afterOpenRowSaved(() => void reloadEditorIndexAfterSaves(queryClient, jid))
  }, [afterOpenRowSaved, queryClient, jid])

  // A failed counts fetch is indistinguishable from "nothing has comments":
  // indicators disappear and the Commented filter matches zero rows, which
  // reads as fact rather than as a broken request. Drop the filter and let the
  // bar disable the pill so the absence is legible.
  useEffect(() => {
    if (commentCountsFailed) {
      // eslint-disable-next-line react-hooks/set-state-in-effect -- a one-way reset on a failed fetch, not derived state
      setSegmentFilters(f => (f.hasComments ? { ...f, hasComments: false } : f))
    }
  }, [commentCountsFailed])

  // A failed report fetch is indistinguishable from "this job is clean": the
  // dots disappear and the QA filters match either every row (No issues) or
  // none, which reads as fact rather than as a broken request. Drop the filter
  // and let the bar disable the pills so the absence is legible.
  //
  // isLoadingError, not isError: a refetch that fails while cached findings are
  // still on screen leaves the dots rendering, so disabling the pills there
  // would contradict them — and the filter reset is one-way, the user's choice
  // does not come back when the next refetch succeeds.
  useEffect(() => {
    if (qaReportFailed) {
      // eslint-disable-next-line react-hooks/set-state-in-effect -- a one-way reset on a failed fetch, not derived state
      setSegmentFilters(f => (f.qaFilters.length === 0 ? f : { ...f, qaFilters: [] }))
    }
  }, [qaReportFailed])

  const textSearch = useMemo(() => (segmentFilters.searchText === '' ? null : {
    text: segmentFilters.searchText,
    source: segmentFilters.searchSource,
    target: segmentFilters.searchTarget,
    caseSensitive: segmentFilters.caseSensitive,
    regex: segmentFilters.useRegex,
  }), [segmentFilters])
  const { matches: textMatches, state: searchState } = useEditorSearch(jid, textSearch)
  const { data: edits } = useEditorEdits(jid, isEditFilterActive(segmentFilters))

  // The order is taken when a sort is picked or the index loads again, not
  // on a save: a save replaces an index row and may change its match or its
  // translation, and the row stays where it is while the person works. A
  // filter change then costs one pass.
  const keys = useSortKeys(rows, lookup, segmentSort, sortPicks)
  const order = useMemo(() => (segmentSort === 'document' ? null : sortOrder(keys)), [keys, segmentSort])

  // Stable while the visible rows and their order stay the same: a save
  // replaces an index row, and a new array here would make the row
  // virtualizer recompute every row position (its getItemKey depends on it).
  const filteredIndices = useStableArray(useMemo(
    () => inSortOrder(filterSegments(rows, segmentFilters, {
      qa: qaResultsByTranslation, textMatches, commentCounts: commentCountByTranslation, predictedBeforeStep,
      edits: edits?.bySegment ?? null,
    }), order),
    [rows, qaResultsByTranslation, segmentFilters, textMatches, commentCountByTranslation, predictedBeforeStep, edits, order],
  ))

  return { segmentFilters, changeFilters, segmentSort, setSegmentSort, segmentSearchRef, searchState, filteredIndices }
}

/** The sort keys of `rows`, taken again only when the lookup, the sort or the pick count changes. */
function useSortKeys(rows: IndexRow[], lookup: IndexLookup | undefined, sort: SegmentSort, picks: number): number[] {
  const [taken, setTaken] = useState(() => ({ lookup, sort, picks, keys: sortKeys(rows, sort) }))
  if (taken.lookup === lookup && taken.sort === sort && taken.picks === picks) return taken.keys
  const next = { lookup, sort, picks, keys: sortKeys(rows, sort) }
  setTaken(next)
  return next.keys
}
