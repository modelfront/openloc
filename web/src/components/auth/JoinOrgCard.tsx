import { Building2 } from 'lucide-react'
import { requestToJoin, type UserProfile } from '@/api'
import { emailDomain } from '@/lib/email-domain'
import { AskAdmins } from './AskAdmins'
import { AuthCard } from './AuthCard'
import { ContactTeam } from './ContactTeam'

export type SignupBlock = NonNullable<UserProfile['signup_blocked']>

/** The card's heading, also the page's title. */
export function joinOrgTitle(block: SignupBlock): string {
  return block === 'domain_inactive' ? 'Your organization is not active' : 'Looks like your team’s already on OpenLoc.'
}

/**
 * The create organization page when the person's email domain already has an
 * organization: they can't create another, so they ask its owners and admins
 * to invite them, whatever state the organization is in. On a server we host,
 * they can also write to our team. A turned-off organization takes no
 * requests: only our team can help.
 */
export function JoinOrgCard({ block, me, hosted }: { block: SignupBlock; me: UserProfile; hosted: boolean }) {
  const domain = emailDomain(me.email)
  const strong = (text: string) => <strong className="font-medium text-gray-700 dark:text-gray-300 wrap-anywhere">{text}</strong>
  const contact = hosted && <ContactTeam />
  if (block === 'domain_inactive') {
    return (
      <AuthCard
        icon={<Building2 />}
        title={joinOrgTitle(block)}
        subtitle={<span data-testid="join-org">The organization for {strong(domain)} isn&rsquo;t currently available. If you think this is a mistake, contact our team.</span>}
      >
        {contact}
      </AuthCard>
    )
  }
  return (
    <AuthCard
      icon={<Building2 />}
      title={joinOrgTitle(block)}
      subtitle={<span data-testid="join-org">There is already a {strong(domain)} organization on OpenLoc.</span>}
    >
      <AskAdmins label="Request to join" ask={requestToJoin} requestedAt={me.join_requested_at} testId="request-to-join" />
      {contact}
    </AuthCard>
  )
}
