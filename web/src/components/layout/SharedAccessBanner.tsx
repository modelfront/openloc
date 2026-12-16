import { useQuery } from '@tanstack/react-query'
import { Gift } from 'lucide-react'
import { getMe, type SharedAccess } from '@/api'
import { formatDate } from '@/lib/datetime-format'
import { queryKeys } from '@/lib/query-keys'
import { isAdminRole } from '@/lib/roles'
import { BUY_HOSTING, TRIAL_DAYS } from '@/lib/store-plan'
import { ORG_USAGE_PATH } from '@/pages/org/org-paths'
import { SessionBanner, SessionBannerAction } from './SessionBanner'

/** The banner's text for the org's state, or null when it says nothing. */
export function sharedAccessLine(access: SharedAccess | undefined, admin: boolean): string | null {
  if (!access) return null
  switch (access.state) {
    case 'trial': {
      const n = access.days_left
      if (!admin || n === undefined) return null
      const ends = access.access_ends_at ? `, ending ${formatDate(access.access_ends_at, { style: 'medium', timeZone: 'UTC' })}` : ''
      const trial = access.trial_days === TRIAL_DAYS ? `${TRIAL_DAYS}-day free trial` : 'free trial'
      return `Free trial: You've got ${n === 1 ? '1 day' : `${n} days`} left on your ${trial} of OpenLoc managed hosting${ends}. Ping support@openloc.com to buy managed hosting and support.`
    }
    case 'trial_refused':
    case 'expired':
    case 'revoked': {
      const why = access.state === 'trial_refused' ? 'the Store refused its trial' : 'its trial or managed hosting ended'
      const deleted = access.delete_at ? ` It will be deleted on ${formatDate(access.delete_at, { timeZone: 'UTC' })}.` : ''
      return `This organization is read-only: ${why}. You can still export or delete your data.${deleted} ${BUY_HOSTING}`
    }
  }
  return null
}

/**
 * On a server we host and share: the trial's days left and end date (owners and admins),
 * and the read-only state of an org whose trial or managed hosting ended (everyone).
 */
export function SharedAccessBanner() {
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const admin = isAdminRole(me?.role)
  const line = sharedAccessLine(me?.shared_access, admin)
  if (!line) return null
  const trial = me?.shared_access?.state === 'trial'
  return (
    <SessionBanner icon={trial ? Gift : undefined} action={admin ? <SessionBannerAction to={ORG_USAGE_PATH}>Usage</SessionBannerAction> : undefined}>
      {line}
    </SessionBanner>
  )
}
