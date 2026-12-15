import { useCallback, useEffect, useRef, type RefObject } from 'react'
import type { Virtualizer } from '@tanstack/react-virtual'

/** The parts of the grid's virtualizer the settle loop reads. */
export type AnchorVirtualizer = Pick<Virtualizer<HTMLDivElement, Element>, 'measurementsCache' | 'options'>

/**
 * Keeps a clicked row where it was clicked while the layout changes under it
 * (the previously active row collapsing, the new editor opening).
 *
 * Anchors via the row element's `getBoundingClientRect()`, not TanStack's
 * `item.start`: the previously-active row's height collapse only resolves
 * after its `measureElement` ref fires in a later frame, so `start` values
 * are stale in the first rAF. `captureAnchorBeforeActivate` takes the clicked
 * row's screen-relative top before activeSegmentIdx changes; a settle loop
 * (multiple rAFs) then restores it by adjusting scrollTop. A new activation
 * stops the previous loop. `skipNextSettle(idx)` hands the activation of row
 * `idx` to a caller that positions the row itself (Find & Replace, Jump to
 * segment).
 */
export function useClickAnchor(
  activeSegmentIdx: number | null,
  segmentScrollRef: RefObject<HTMLDivElement | null>,
  rowVirtualizer: AnchorVirtualizer,
) {
  const prevActiveRef = useRef<number | null>(null)
  const skipRef = useRef<number | null>(null)
  const pendingAnchorRef = useRef<{ idx: number; clientTop: number } | null>(null)

  // Called on the row's mousedown, BEFORE React renders the new state.
  const captureAnchorBeforeActivate = useCallback((idx: number) => {
    const row = document.querySelector<HTMLElement>(`[data-segment-idx="${idx}"]`)
    if (row) {
      pendingAnchorRef.current = { idx, clientTop: row.getBoundingClientRect().top }
    }
  }, [])

  const skipNextSettle = useCallback((idx: number) => { skipRef.current = idx }, [])

  useEffect(() => {
    if (activeSegmentIdx === prevActiveRef.current) return
    const scrollEl = segmentScrollRef.current

    // A hand-over covers only the activation it names: a scroll that never
    // opens its row must not leave the next click unanchored.
    const skip = skipRef.current
    skipRef.current = null
    if (skip !== null && skip === activeSegmentIdx) {
      prevActiveRef.current = activeSegmentIdx
      return
    }

    prevActiveRef.current = activeSegmentIdx
    if (activeSegmentIdx == null || !scrollEl) return

    const anchor = pendingAnchorRef.current
    pendingAnchorRef.current = null

    // A rendered row that is not where the virtualizer puts it yet: a size
    // change it has not measured, or measured but not rendered (that
    // re-render comes some frames later), or a move still animating (the
    // rows' transform transition starts a frame or two after the move).
    const layoutPending = (el: HTMLElement) => [...el.querySelectorAll<HTMLElement>('[data-index]')].some(r => {
      const item = rowVirtualizer.measurementsCache[Number(r.dataset.index)]
      if (!item) return false
      const top = new DOMMatrixReadOnly(r.style.transform).m42
      const shown = new DOMMatrixReadOnly(getComputedStyle(r).transform).m42
      return Math.abs(r.offsetHeight - item.size) > 1
        || Math.abs(top - (item.start - rowVirtualizer.options.scrollMargin)) > 1
        || Math.abs(shown - top) > 1
    })

    // Settle loop: adjust on each rAF for a bounded number of frames so
    // late measureElement flushes (previously-active row collapsing back
    // to compact, newly-active editor rendering) can be absorbed. Stop
    // EARLY once the row's position is stable across two consecutive
    // checks — prevents the loop from chasing oscillating measurements
    // when the layout never quite settles.
    let frames = 0
    const MAX_FRAMES = 40 // ~660ms at 60fps, covers measurement + 150ms transition
    let lastTop: number | null = null
    let lastHeight = -1
    let stableFrames = 0
    let frame = 0
    const settle = () => {
      const row = document.querySelector<HTMLElement>(`[data-segment-idx="${activeSegmentIdx}"]`)
      if (!row) {
        if (frames++ < MAX_FRAMES) frame = requestAnimationFrame(settle)
        return
      }
      const rect = row.getBoundingClientRect()
      // The virtualizer's total size, which drops when the row that just
      // deactivated collapses back to compact.
      const contentHeight = scrollEl.scrollHeight

      // Stability check: the row hasn't moved, the list has stopped resizing,
      // AND the rendered rows match the virtualizer's sizes and places. The
      // deactivated row collapses in the DOM some frames before the
      // virtualizer moves the rows below it; until then the clicked row and
      // the list size both hold still, and exiting there leaves the anchor
      // to be undone by a shift of the collapsed row's full height.
      if (lastTop !== null && Math.abs(rect.top - lastTop) < 1 && contentHeight === lastHeight && !layoutPending(scrollEl)) {
        stableFrames++
        if (stableFrames >= 2) return // settled for 2 consecutive frames
      } else {
        stableFrames = 0
      }
      lastTop = rect.top
      lastHeight = contentHeight

      if (anchor && anchor.idx === activeSegmentIdx) {
        const delta = rect.top - anchor.clientTop
        if (Math.abs(delta) > 1) {
          scrollEl.scrollTop += delta
          lastTop = anchor.clientTop // expected post-adjustment position
        }
      } else {
        const containerRect = scrollEl.getBoundingClientRect()
        const rowTopInContainer = rect.top - containerRect.top
        const rowBottomInContainer = rect.bottom - containerRect.top
        if (rowTopInContainer < 0 || rowBottomInContainer > scrollEl.clientHeight) {
          row.scrollIntoView({ block: 'center', behavior: 'auto' })
        }
      }

      if (frames++ < MAX_FRAMES) frame = requestAnimationFrame(settle)
    }
    frame = requestAnimationFrame(settle)
    // The loop anchors this activation's row; the next one has its own.
    return () => cancelAnimationFrame(frame)
  }, [activeSegmentIdx, segmentScrollRef, rowVirtualizer])

  return { captureAnchorBeforeActivate, skipNextSettle }
}
