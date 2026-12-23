import { useQuery } from '@tanstack/react-query'
import { Server } from 'lucide-react'
import { getMe } from '@/api'
import { useAppConfig } from '@/pages/docs/DocsHost'
import { queryKeys } from '@/lib/query-keys'
import { isAdminRole } from '@/lib/roles'
import { SOURCE_URL } from '@/lib/source-code'
import { SessionBanner, SessionBannerAction } from './SessionBanner'

/** The self-host guide's section on BASE_URL, in the public repo. */
export const BASE_URL_GUIDE = `${SOURCE_URL}/blob/main/deploy/README.md#2-configure`

/** The origin of `url`, or '' when it is not an http(s) URL. */
function originOf(url: string): string {
  try {
    const u = new URL(url)
    return u.protocol === 'http:' || u.protocol === 'https:' ? u.origin : ''
  } catch {
    return ''
  }
}

/**
 * For owners and admins while the browser is not at the server's own address
 * (BASE_URL): email links and the Store send people to that address, so a
 * wrong one breaks them while the app itself still works.
 */
export function ServerAddressBanner() {
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const { data: config } = useAppConfig()
  const set = config?.app_url?.trim() ?? ''
  const here = window.location.origin
  // An address that is not a full http(s) one is wrong too: shown as it is set.
  const server = originOf(set) || set
  if (!isAdminRole(me?.role) || !server || server === here) return null
  return (
    <SessionBanner
      icon={Server}
      data-testid="server-address-banner"
      action={<SessionBannerAction href={BASE_URL_GUIDE} newTab>Fix BASE_URL</SessionBannerAction>}
    >
      <strong>This server&rsquo;s address is set to {server}, but you opened it at {here}.</strong>
      {' '}Email links, the Store connection and some other things may not work.
    </SessionBanner>
  )
}
