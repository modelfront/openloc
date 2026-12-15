import type { ReactNode } from 'react'
import { Building2, Clock, Mail } from 'lucide-react'
import type { UserProfile } from '@/api'
import { AuthCard } from './AuthCard'
import { emailDomain } from '@/lib/email-domain'

export type SignupBlock = NonNullable<UserProfile['signup_blocked']>

/** The card's heading, also the page's title. */
export const ASK_ADMIN_TITLE: Record<SignupBlock, string> = {
  domain_taken: 'Ask an admin to invite you',
  domain_pending: 'Your organization is under review',
  domain_inactive: 'Your organization is not active',
}

const ICON: Record<SignupBlock, ReactNode> = {
  domain_taken: <Mail />,
  domain_pending: <Clock />,
  domain_inactive: <Building2 />,
}

function text(block: SignupBlock, domain: ReactNode): ReactNode {
  switch (block) {
    case 'domain_taken':
      return <>{domain} already has an organization on OpenLoc. Ask one of its admins for an invite.</>
    case 'domain_pending':
      return <>Someone from {domain} already created an organization. Once our team approves it, ask them to invite you.</>
    case 'domain_inactive':
      return <>The organization for {domain} isn&rsquo;t currently available. If you think this is a mistake, contact our team.</>
  }
}

/**
 * The org picker for a person with no org whose email domain already has one:
 * they can't create another, so it says whom to ask. The children are the
 * card's foot.
 */
export function AskAdminCard({ block, email, children }: { block: SignupBlock; email: string; children: ReactNode }) {
  const domain = <strong className="font-medium text-gray-700 dark:text-gray-300 wrap-anywhere">{emailDomain(email)}</strong>
  return (
    <AuthCard
      icon={ICON[block]}
      iconTone={block === 'domain_pending' ? 'amber' : 'grey'}
      title={ASK_ADMIN_TITLE[block]}
      subtitle={(
        <span data-testid="ask-admin">
          {text(block, domain)}
          {block !== 'domain_inactive' && <>{' '}<span className="block mt-4 text-xs">You&rsquo;ll get an email when they invite you.</span></>}
        </span>
      )}
    >
      <div className="border-t border-gray-200 dark:border-gray-800 pt-4">{children}</div>
    </AuthCard>
  )
}
