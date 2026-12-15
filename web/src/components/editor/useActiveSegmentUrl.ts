import { useEffect, useRef } from 'react'
import { useLocation, useSearchParams } from 'react-router-dom'
import type { IndexLookup } from '@/lib/editor-index'

interface Options {
  activeSegmentId: number | undefined
  /** True once the grid is on screen and the index is loaded. */
  ready: boolean
  indexLookup: IndexLookup
  scrollToRow: (segIdx: number) => Promise<boolean>
}

/**
 * The last opened segment stays in the URL (?seg=<segment id>), so a reload,
 * Back or a shared link returns to it. Replaced, not pushed: moving between
 * segments adds no history entries. A link may name an import position
 * instead (?pos=<position>, a part of a split task): the editor opens its
 * first segment, and `pos` leaves the URL.
 */
export function useActiveSegmentUrl({ activeSegmentId, ready, indexLookup, scrollToRow }: Options) {
  const [searchParams, setSearchParams] = useSearchParams()

  // A link followed while this editor is open (a comment notice for another
  // segment of the job: the bell navigates with FOLLOW_LINK_STATE) opens the
  // segment it names. Only such a navigation: the URL's own `seg` trails the
  // open row by a render on every move, which must not move it back. The
  // location the editor opened on is the restore's below.
  const location = useLocation()
  const followedKeyRef = useRef(location.key)
  useEffect(() => {
    if (!ready || followedKeyRef.current === location.key || !isFollowLink(location.state)) return
    followedKeyRef.current = location.key
    const idx = indexLookup.bySegment.get(Number(new URLSearchParams(location.search).get('seg')))
    if (idx !== undefined) void scrollToRow(idx)
  }, [ready, location.key, location.state, location.search, indexLookup, scrollToRow])

  // Once the grid is up, open the segment the URL names.
  const restoredRef = useRef(false)
  useEffect(() => {
    if (restoredRef.current || !ready) return
    restoredRef.current = true
    const pos = searchParams.get('pos')
    const idx = pos !== null
      ? indexLookup.byPosition.get(Number(pos))
      : indexLookup.bySegment.get(Number(searchParams.get('seg')))
    if (idx !== undefined) void scrollToRow(idx)
  }, [ready, indexLookup, searchParams, scrollToRow])

  // Then the URL follows the open row. This effect comes after the restore,
  // so in the render the grid turns ready the restore reads the URL first.
  useEffect(() => {
    if (!ready || !restoredRef.current || activeSegmentId === undefined) return
    if (searchParams.get('seg') === String(activeSegmentId) && !searchParams.has('pos')) return
    setSearchParams(prev => {
      const next = new URLSearchParams(prev)
      next.set('seg', String(activeSegmentId))
      next.delete('pos')
      return next
    }, { replace: true })
  }, [ready, activeSegmentId, searchParams, setSearchParams])
}

/** Navigation state that asks an open editor to follow the link's `seg`
 *  (and the comments panel its `comment`). */
export const FOLLOW_LINK_STATE = { followLink: true } as const

export function isFollowLink(state: unknown): boolean {
  return typeof state === 'object' && state !== null && (state as { followLink?: unknown }).followLink === true
}
