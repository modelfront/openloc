import { useQuery, type UseQueryResult } from '@tanstack/react-query'
import { getOtherRegion, type AuthConfig, type HostingInstance } from '@/api'
import { queryKeys } from '@/lib/query-keys'

/**
 * The hosted server in another region that has the person's organization.
 * `wanted` says the page needs to know; a server that links to no other
 * region never asks. `checking` is true until the server's settings and the
 * answer are in. A failed check finds nothing, so the page shows what it
 * shows without it.
 */
export function useOtherRegion(config: UseQueryResult<AuthConfig>, wanted: boolean): { instance: HostingInstance | null; checking: boolean } {
  const enabled = wanted && !!config.data?.hosting_instances?.length
  const query = useQuery({ queryKey: queryKeys.auth.otherRegion, queryFn: getOtherRegion, enabled, retry: false, staleTime: 5 * 60_000 })
  return { instance: (enabled && query.data) || null, checking: wanted && (config.isLoading || query.isLoading) }
}
