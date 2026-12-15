import { useLayoutEffect, useState, type RefObject } from 'react'

/**
 * How many items of a row fit its width, the rest collapsing into a "+N"
 * chip. `measure` is a hidden copy of the row whose children are the items
 * at full width; `row` is the visible container whose width is available.
 * Re-measured whenever the row resizes or `key` (the items' text) changes.
 * Before the row is laid out (width 0) every item counts as shown, so a
 * control never looks empty.
 */
export function useFitCount({ row, measure, count, key, gap, reserve, enabled = true }: {
  row: RefObject<HTMLElement | null>
  measure: RefObject<HTMLElement | null>
  count: number
  /** Changes when an item's text changes: a longer label fits fewer. */
  key: string
  /** The space between two items, in pixels. */
  gap: number
  /** The width kept for the "+N" chip while more items remain. */
  reserve: number
  enabled?: boolean
}): number {
  const [visible, setVisible] = useState(count)
  useLayoutEffect(() => {
    if (!enabled) return
    const rowEl = row.current
    const measureEl = measure.current
    if (!rowEl || !measureEl) return

    const compute = () => {
      const avail = rowEl.clientWidth
      if (!avail) {
        setVisible(count)
        return
      }
      let used = 0
      let fit = 0
      const items = Array.from(measureEl.children) as HTMLElement[]
      for (let i = 0; i < items.length; i++) {
        const w = items[i].offsetWidth + gap
        const keep = i < items.length - 1 ? reserve : 0
        if (used + w + keep > avail) break
        used += w
        fit++
      }
      setVisible(fit)
    }

    compute()
    const ro = new ResizeObserver(compute)
    ro.observe(rowEl)
    return () => ro.disconnect()
  }, [row, measure, count, key, gap, reserve, enabled])
  return visible
}
