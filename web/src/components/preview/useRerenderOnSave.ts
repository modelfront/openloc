import { useEffect, useRef } from 'react'
import { useLatestRef } from '@/hooks/useLatestRef'

/**
 * Wait after the last save before the preview renders the file again: one
 * render for a burst of saves (Tab through a few segments), and none while
 * the export of a large Word file would still be running.
 */
export const RERENDER_DELAY_MS = 1500

/**
 * Calls rerender once the editor's text of a segment it already held changes
 * (a save), after RERENDER_DELAY_MS without another one. A segment that only
 * appears (a page of rows loading) is no save. Off while enabled is false
 * (the source side, where saves change nothing).
 */
export function useRerenderOnSave(saved: ReadonlyMap<number, string>, enabled: boolean, rerender: () => void): void {
  const previous = useRef(saved)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const rerenderRef = useLatestRef(rerender)

  useEffect(() => {
    const before = previous.current
    previous.current = saved
    if (!enabled) return
    let changed = false
    for (const [id, text] of saved) {
      const old = before.get(id)
      if (old !== undefined && old !== text) {
        changed = true
        break
      }
    }
    if (!changed) return
    clearTimeout(timer.current)
    timer.current = setTimeout(() => rerenderRef.current(), RERENDER_DELAY_MS)
  }, [saved, enabled, rerenderRef])

  useEffect(() => () => clearTimeout(timer.current), [])
}
