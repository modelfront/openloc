import { useQuery } from '@tanstack/react-query'
import { getAppStoreStatus } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { SessionBanner, SessionBannerAction } from './SessionBanner'

/**
 * The instance admin's notice that this server's Store access
 * needs a look (a trial, an ended license, a revoked or run-out key). Mount it
 * for instance admins only: the status route refuses everyone else.
 */
export function StoreAccessBanner() {
  const { data: status } = useQuery({ queryKey: queryKeys.appStore.status, queryFn: getAppStoreStatus })
  if (!status?.warn) return null
  return (
    <SessionBanner action={<SessionBannerAction to="/integrations-store">OpenLoc Integration Store</SessionBannerAction>}>
      {status.line}
    </SessionBanner>
  )
}
