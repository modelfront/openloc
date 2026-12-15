import { useQuery } from '@tanstack/react-query'
import { UserPlus } from 'lucide-react'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { getMe } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { inviteRoles, isCustomerRole, isVendorOrg, teamRoles } from '@/lib/roles'
import { InviteDialog } from '../InviteDialog'
import { MembersCard } from '../MembersCard'
import { LinguistsWithoutPairsBanner, VendorLimitsWarning } from '../MembersBanners'

/**
 * The People tab's Team list: the org's own people, their roles, and the
 * invites to join it. Customers have their own list. Owner/admin. A vendor org
 * has only this list.
 */
export function TeamCard() {
  const { data: me, isPending } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const vendor = isVendorOrg(me)
  // The invite form and the role filter depend on the org's kind.
  if (isPending) return <LoadingPlaceholder />
  const roles = inviteRoles(vendor).filter(r => !isCustomerRole(r)) as [string, ...string[]]
  return (
    <>
      {vendor ? <VendorLimitsWarning /> : <LinguistsWithoutPairsBanner />}
      <MembersCard
        roles={teamRoles(vendor)}
        vendor={vendor}
        actions={
          <InviteDialog
            title="Add member"
            submitLabel="Add"
            description="Someone new gets an email with a link to join. If the email belongs to one of your customers, they join the team right away, with no email."
            icon={<UserPlus />}
            roles={roles}
            placeholder="colleague@example.com"
            testIdPrefix="member-invite"
            guide="org.invite"
          />
        }
      />
    </>
  )
}
