import { useEffect, useEffectEvent, useRef } from 'react'

/** Calls `onSettled` when a filtered view that was busy (viewBusy) on the
 *  last read is gone or no longer busy: the background has created or
 *  cancelled it, and what it changed is to be read again. `busyIds` are the
 *  views busy now. */
export function useViewsSettled(busyIds: readonly number[], onSettled: () => void) {
  const settle = useEffectEvent(onSettled)
  const before = useRef<ReadonlySet<number>>(new Set())
  const key = [...new Set(busyIds)].sort((a, b) => a - b).join(',')
  useEffect(() => {
    const now = new Set(key === '' ? [] : key.split(',').map(Number))
    const settled = [...before.current].some(id => !now.has(id))
    before.current = now
    if (settled) settle()
  }, [key])
}
