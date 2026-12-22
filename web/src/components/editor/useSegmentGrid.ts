import { useCallback, useLayoutEffect, useMemo, useRef, useState } from 'react'
import type { RefObject } from 'react'
import { defaultRangeExtractor, useVirtualizer, type Range, type Virtualizer } from '@tanstack/react-virtual'
import type { EditorRow } from '@/api'
import { useColumnBorderDrag } from '@/hooks/useColumnBorderDrag'
import { useClickAnchor } from './useClickAnchor'
import { EDITOR_PAGE_SIZE, useEditorPages, useEditorSortedPages } from '@/hooks/useEditorRows'
import { segmentColumnMins } from '@/lib/segment-columns'
import type { IndexLookup, IndexRow } from '@/lib/editor-index'
import type { LineCaret } from '@/lib/line-caret'
import type { ActiveSegment } from './useActiveSegment'
import type { EditorId } from '@/lib/editor-scope'
import { useGoToNextToConfirm } from './useGoToNextToConfirm'

/** Measures every grid row in the DOM, so the virtualizer places the rows by their current heights. */
function measureRowsOnScreen(scroller: HTMLElement | null, virtualizer: Virtualizer<HTMLDivElement, Element>) {
  scroller?.querySelectorAll<HTMLElement>('[data-segment-idx][data-index]').forEach(el => virtualizer.measureElement(el))
}

/** Rows within which a programmatic scroll is smooth; further ones jump. */
const SMOOTH_SCROLL_ROWS = 50

interface Options {
  jid: EditorId
  segmentScrollRef: RefObject<HTMLDivElement | null>
  /** The index rows; `rows` is the same list, empty while it loads. */
  indexRows: IndexRow[] | undefined
  rows: IndexRow[]
  indexLookup: IndexLookup
  filteredIndices: number[]
  extrasWidth: number
  gridShown: boolean
  active: Pick<ActiveSegment, 'activeSegmentIdx' | 'switchActiveSegment'>
  /** The grid shows the rows in document order (no sort). */
  documentOrder: boolean
}

/**
 * The segment grid's virtual list: the sticky header's measurements and
 * column drag, the row virtualizer, scrolling to a row, and the text of the
 * rows it shows.
 */
export function useSegmentGrid({
  jid, segmentScrollRef, indexRows, rows, indexLookup, filteredIndices, extrasWidth, gridShown, active, documentOrder,
}: Options) {
  const { activeSegmentIdx, switchActiveSegment } = active
  const filteredCount = filteredIndices.length

  // Navigate to next/previous within filtered results
  const goToSegment = useCallback((idx: number, caret?: LineCaret) => {
    if (idx >= 0 && idx < filteredCount) {
      void switchActiveSegment(filteredIndices[idx], { caret })
    }
  }, [filteredCount, filteredIndices, switchActiveSegment])

  // The column header lives INSIDE the scroll container as a sticky row so
  // it shares the exact same (scrollbar-reduced) content width as the body
  // rows — otherwise the Source/Translation columns drift out of alignment when
  // the vertical scrollbar appears. Because the header occupies flow space at
  // the top of the scroll content, the virtualizer needs its height as
  // `scrollMargin` (content-before-the-list), and each row's transform
  // subtracts it. We measure the header rather than hardcoding so font/zoom
  // changes stay correct.
  const headerRef = useRef<HTMLDivElement>(null)
  const columnMins = useMemo(() => segmentColumnMins(extrasWidth), [extrasWidth])
  const columnDrag = useColumnBorderDrag(headerRef, columnMins)
  const [headerHeight, setHeaderHeight] = useState(0)
  useLayoutEffect(() => {
    const el = headerRef.current
    if (!el) return
    const measure = () => setHeaderHeight(el.getBoundingClientRect().height)
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => ro.disconnect()
  }, [gridShown])
  // Position of the active segment in the filtered list. The
  // virtualizer's `rangeExtractor` (below) appends this index to the visible
  // range so the active SegmentRow stays mounted regardless of scroll position.
  // Unmounting it would destroy the in-memory edit not yet auto-saved by the
  // 3s draft-save debounce, and on scroll-back the editor would re-initialize
  // from the stale React Query cache. Keeping the row mounted preserves the
  // ProseMirror doc and the React state holding `editText` / `originalText` /
  // baselineRef.
  const activeRowKeeperRef = useRef<number>(-1)
  activeRowKeeperRef.current = activeSegmentIdx == null ? -1 : filteredIndices.indexOf(activeSegmentIdx)
  const wasScrollingRef = useRef(false)
  const rowVirtualizer = useVirtualizer({
    count: filteredCount,
    getScrollElement: () => segmentScrollRef.current,
    // A one-line row (index.css --seg-row-min-h), the same for every row.
    // TanStack caches a measured size only when it differs from the estimate,
    // so an estimate that changed with the active row would replace the real
    // height of every row that measured exactly 33px.
    estimateSize: () => 33,
    // Measured heights are cached per segment, not per list position: a filter
    // or search moves segments to new positions, and a row that stays mounted
    // through that is never measured again.
    getItemKey: useCallback(
      (idx: number) => rows[filteredIndices[idx]]?.segmentId ?? idx,
      [rows, filteredIndices],
    ),
    overscan: 10,
    // A smooth scroll ignores the size changes of rows far from where it goes
    // (TanStack's shouldMeasureDuringScroll), and a row whose text arrived
    // then never changes size again, so it would keep overlapping the next.
    // Once a scroll ends, the rows on screen are measured again.
    onChange: useCallback((instance: Virtualizer<HTMLDivElement, Element>) => {
      const scrolling = instance.isScrolling
      if (wasScrollingRef.current && !scrolling) {
        requestAnimationFrame(() => measureRowsOnScreen(segmentScrollRef.current, instance))
      }
      wasScrollingRef.current = scrolling
    }, [segmentScrollRef]),
    // Sticky header occupies this many px at the top of the scroll content.
    scrollMargin: headerHeight,
    // The header also covers the top of the view: a row scrolled to lands
    // below it, not under it.
    scrollPaddingStart: headerHeight,
    rangeExtractor: useCallback((range: Range) => {
      const base = defaultRangeExtractor(range)
      const keeper = activeRowKeeperRef.current
      if (keeper < 0 || base.includes(keeper)) return base
      // Insert the active index in sorted order so virtual items stay ordered.
      const merged = [...base, keeper].sort((a, b) => a - b)
      return merged
    }, []),
  })

  // Keeps a clicked row where it was clicked while the layout settles.
  const { captureAnchorBeforeActivate, skipNextSettle } = useClickAnchor(activeSegmentIdx, segmentScrollRef, rowVirtualizer)

  // Scroll to a row by its index position (Find & Replace, spell check,
  // cross-references, Jump to segment, a reload). Explicitly scrolls the
  // virtualizer — does NOT rely on the activeSegmentIdx effect, which has
  // "restore position" logic that fights programmatic navigation. Only scrolls
  // when the row is off-screen or clipped; smooth only over a short distance,
  // since a smooth scroll across thousands of rows of estimated height misses.
  // Returns false when the filter hides the row.
  const scrollToRow = useCallback(async (
    segIdx: number,
    opts: { activate?: boolean; instant?: boolean } = {},
  ): Promise<boolean> => {
    const activate = opts.activate ?? true
    const filteredPos = filteredIndices.indexOf(segIdx)
    if (filteredPos === -1) return false
    skipNextSettle(segIdx) // this call positions the row itself
    // Route through the chokepoint so the previously-active row's draft
    // is flushed before we navigate to the F&R match.
    //
    // `activate: false` scrolls without opening an editor. The spell check
    // dialog needs that: it writes corrections through the bulk draft endpoint,
    // and an open editor on a row being written to would race its own autosave
    // against those writes.
    if (activate) await switchActiveSegment(segIdx)
    requestAnimationFrame(() => {
      const scrollEl = segmentScrollRef.current
      const items = rowVirtualizer.getVirtualItems()
      const behavior = !opts.instant && Math.abs(filteredPos - (items[0]?.index ?? 0)) < SMOOTH_SCROLL_ROWS ? 'smooth' : 'auto'
      if (!scrollEl) {
        rowVirtualizer.scrollToIndex(filteredPos, { align: 'center', behavior })
        return
      }
      // Check if the target row is already fully visible
      const item = items.find(v => v.index === filteredPos)
      if (item) {
        const rowTop = item.start - scrollEl.scrollTop
        const rowBottom = rowTop + item.size
        const viewportHeight = scrollEl.clientHeight
        // Fully visible with some padding (active row expands, so add margin)
        const pad = 40
        if (rowTop >= pad && rowBottom <= viewportHeight - pad) {
          return // already in view — no scroll needed
        }
      }
      // 'auto' = minimal scroll to bring item into view (TanStack's equivalent of 'nearest')
      rowVirtualizer.scrollToIndex(filteredPos, { align: 'auto', behavior })
    })
    return true
  }, [filteredIndices, rowVirtualizer, switchActiveSegment, segmentScrollRef, skipNextSettle])

  // Ctrl+Enter's target can be far from the confirmed row (a wrap, a run of
  // approved rows), so it opens through scrollToRow, which brings it on screen.
  // Instantly: the opened editor's focus would cut a smooth scroll short.
  const openRowNow = useCallback((idx: number) => scrollToRow(idx, { instant: true }), [scrollToRow])
  const goToNextToConfirm = useGoToNextToConfirm(jid, openRowNow)

  const scrollToTranslation = useCallback(async (translationId: number, opts: { activate?: boolean } = {}) => {
    const segIdx = indexLookup.byTranslation.get(translationId)
    if (segIdx !== undefined) await scrollToRow(segIdx, opts)
  }, [indexLookup, scrollToRow])

  // Text of the rows on screen, plus the open row wherever it is, by segment
  // id. A row whose page has not arrived yet renders as a placeholder. A
  // sorted grid loads its rows in the order it shows them, so a screen of
  // rows is a page or two, not a page per row.
  const virtualItems = rowVirtualizer.getVirtualItems()
  const shownIndices = useMemo(() => {
    const out = documentOrder ? virtualItems.map(v => filteredIndices[v.index]) : []
    // Unfiltered and in document order, the page past each edge of the view
    // loads too, so a short scroll finds its rows ready.
    if (out.length > 0 && filteredIndices.length === rows.length) {
      out.push(Math.max(0, out[0] - EDITOR_PAGE_SIZE / 2), Math.min(rows.length - 1, out[out.length - 1] + EDITOR_PAGE_SIZE / 2))
    }
    if (activeSegmentIdx != null) out.push(activeSegmentIdx)
    return out
  }, [virtualItems, filteredIndices, activeSegmentIdx, rows.length, documentOrder])
  const documentRows = useEditorPages(jid, indexRows, shownIndices)
  const sortedRows = useEditorSortedPages(jid, indexRows, documentOrder ? null : filteredIndices, virtualItems.map(v => v.index))
  const rowAt = (idx: number): EditorRow | undefined => {
    const row = rows[idx]
    return row ? sortedRows.get(row.segmentId) ?? documentRows.get(row.segmentId) : undefined
  }
  // Every loaded row by segment id, a sorted page's copy first as in rowAt.
  const loadedRows: ReadonlyMap<number, EditorRow> = useMemo(
    () => (sortedRows.size === 0 ? documentRows : new Map([...documentRows, ...sortedRows])),
    [documentRows, sortedRows],
  )
  // A row's text arrives after the row mounts, and the ResizeObserver reports
  // the new height a frame late: measure the rows on screen before the paint,
  // so no row is drawn over the one under it in between.
  useLayoutEffect(() => {
    measureRowsOnScreen(segmentScrollRef.current, rowVirtualizer)
  }, [loadedRows, segmentScrollRef, rowVirtualizer])

  return {
    segmentScrollRef,
    headerRef,
    headerHeight,
    columnDrag,
    rowVirtualizer,
    captureAnchorBeforeActivate,
    goToSegment,
    goToNextToConfirm,
    scrollToRow,
    scrollToTranslation,
    rowAt,
    loadedRows,
  }
}

export type SegmentGridState = ReturnType<typeof useSegmentGrid>
