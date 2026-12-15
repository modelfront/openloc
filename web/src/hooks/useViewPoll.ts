import { useCallback, useRef } from 'react'
import { viewPollInterval, type ViewPoll } from '@/lib/filtered-view'

/** A query's refetchInterval while filtered views work in the background,
 *  given what the last read shows: every 3 s while one is being created or
 *  cancelled; while one moves its files on, every 3 s for its first two
 *  minutes and every 30 s after, each view by its own clock; no reads once
 *  none works. */
export function useViewPoll() {
  const since = useRef(new Map<number, number>())
  return useCallback((views: readonly ViewPoll[]): number | false => {
    const now = Date.now()
    const moving = new Set(views.filter(v => v.movingOn).map(v => v.id))
    for (const id of [...since.current.keys()]) if (!moving.has(id)) since.current.delete(id)
    for (const id of moving) if (!since.current.has(id)) since.current.set(id, now)
    if (views.some(v => v.busy)) return 3000
    if (moving.size === 0) return false
    return Math.min(...[...moving].map(id => viewPollInterval(since.current.get(id)!, now)))
  }, [])
}
