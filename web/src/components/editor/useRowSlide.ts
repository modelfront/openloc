import { useLayoutEffect, useRef } from 'react'
import type { Key } from 'react'

const SLIDE = 'transform 150ms ease-out'

/**
 * The CSS transition for a grid row placed at `start`. A row that moves up
 * slides there. A row that moves down jumps: it moves down because a row
 * above it grew, and sliding would draw that row over it until it arrives.
 */
export function useRowSlide(items: readonly { key: Key; start: number }[]) {
  const starts = useRef(new Map<Key, number>())
  useLayoutEffect(() => {
    starts.current = new Map(items.map(item => [item.key, item.start]))
  })
  return (key: Key, start: number) => {
    const before = starts.current.get(key)
    return before !== undefined && start > before ? 'none' : SLIDE
  }
}
