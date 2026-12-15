import { Navigate, useLocation } from 'react-router-dom'

/**
 * Sends an old address to its new one and keeps the query and hash, so a
 * bookmarked or shared link such as `/ai/calls?job_id=7` still opens with its
 * filter. A plain `<Navigate to="…">` would drop both. With `from` (on a
 * `/old/*` route) the path after it is kept too: `/old/42` → `/new/42`. The
 * tail is cut from the address, not read from the `*` param, which also
 * carries the parent routes' catch-all.
 */
export function MovedRoute({ to, from }: { to: string; from?: string }) {
  const { pathname, search, hash } = useLocation()
  const tail = from && pathname.startsWith(from) ? pathname.slice(from.length) : ''
  return <Navigate to={{ pathname: to + tail, search, hash }} replace />
}
