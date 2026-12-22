import { useQuery } from '@tanstack/react-query'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { getMe } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { isVendorOrg, teamRoles } from '@/lib/roles'
import { MembersCard } from '../MembersCard'
import { LinguistsWithoutPairsBanner, VendorLimitsWarning } from '../MembersBanners'
import { TeamInviteDialog } from './TeamInviteDialog'

/**
 * The People tab's Team list: the org's own people, their roles, the invites
 * to join it and, in an org with an email domain, the requests to join it.
 * Customers have their own list. Owner/admin. A vendor org has only this
 * list, and no join requests: it has no email domain.
 */
export function TeamCard() {
  const { data: me, isPending } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const vendor = isVendorOrg(me)
  // The invite form and the role filter depend on the org's kind.
  if (isPending) return <LoadingPlaceholder />
  return (
    <>
      {vendor ? <VendorLimitsWarning /> : <LinguistsWithoutPairsBanner />}
      <MembersCard
        roles={teamRoles(vendor)}
        vendor={vendor}
        joinRequests={!vendor}
        actions={<TeamInviteDialog vendor={vendor} />}
      />
    </>
  )
}
