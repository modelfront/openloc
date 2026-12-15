import { useEffect, useRef } from 'react'

/**
 * Runs `refresh` each time the window gets focus, for data that changes
 * outside OpenLoc, such as an AI tool that connects in another window. Not
 * React Query's `refetchOnWindowFocus`: that one fires only when a hidden tab
 * shows again, so it misses two windows side by side. For a tab the page opens
 * itself, see useRefreshOnReturn.
 */
export function useRefreshOnFocus(refresh: () => void): void {
  const refreshRef = useRef(refresh)
  useEffect(() => { refreshRef.current = refresh })
  useEffect(() => {
    const onFocus = () => refreshRef.current()
    window.addEventListener('focus', onFocus)
    return () => window.removeEventListener('focus', onFocus)
  }, [])
}
