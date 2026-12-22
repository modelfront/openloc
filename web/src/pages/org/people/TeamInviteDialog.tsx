import type { ReactNode } from 'react'
import { UserPlus } from 'lucide-react'
import { inviteRoles, isCustomerRole } from '@/lib/roles'
import { InviteDialog } from '../InviteDialog'

/**
 * The Team list's Add member popup: the header's button, or, with `email` and
 * `trigger`, a join request's Invite, where no role is picked yet: the admin
 * chooses one for a person they may not know.
 */
export function TeamInviteDialog({ vendor, email, trigger }: {
  vendor: boolean
  email?: string
  trigger?: (open: () => void) => ReactNode
}) {
  const roles = inviteRoles(vendor).filter(r => !isCustomerRole(r)) as [string, ...string[]]
  return (
    <InviteDialog
      title="Add member"
      submitLabel="Add"
      description="Someone new gets an email with a link to join. If the email belongs to one of your customers, they join the team right away, with no email."
      icon={<UserPlus />}
      roles={roles}
      placeholder="colleague@example.com"
      testIdPrefix="member-invite"
      guide="org.invite"
      email={email}
      role={email ? '' : undefined}
      trigger={trigger}
    />
  )
}
