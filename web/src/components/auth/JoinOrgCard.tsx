import { useState, type ReactNode } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Building2, Check, Mail, UserPlus } from 'lucide-react'
import { ApiError, requestToJoin, type UserProfile } from '@/api'
import { Button } from '@/components/ui/button'
import { Chip } from '@/components/ui/chip'
import { emailDomain } from '@/lib/email-domain'
import { queryKeys } from '@/lib/query-keys'
import { SUPPORT_EMAIL } from '@/lib/store-plan'
import { AuthCard } from './AuthCard'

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
      <RequestToJoin requestedAt={me.join_requested_at} />
      {contact}
    </AuthCard>
  )
}

/** The server tells the admins of one request a day; after that the person may ask again. */
const ASK_AGAIN_AFTER_MS = 24 * 60 * 60 * 1000

/** Whether the person asked less than a day ago, so the admins have the request. */
export function askedRecently(requestedAt: string | undefined, now = Date.now()): boolean {
  return !!requestedAt && now - Date.parse(requestedAt) < ASK_AGAIN_AFTER_MS
}

/** The Request to join button, and once sent, what happens next. */
function RequestToJoin({ requestedAt }: { requestedAt?: string }) {
  const qc = useQueryClient()
  const [error, setError] = useState('')
  const ask = useMutation({
    mutationFn: requestToJoin,
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.auth.me }),
    onError: (err: unknown) => {
      setError(err instanceof ApiError ? err.message : 'Could not send the request. Try again.')
      // Already in the org, or it was turned off: the page shows the right thing.
      void qc.invalidateQueries({ queryKey: queryKeys.auth.me })
      void qc.invalidateQueries({ queryKey: queryKeys.auth.orgs })
    },
  })
  const sent = askedRecently(requestedAt) || ask.isSuccess
  if (sent) {
    return (
      <div className="space-y-2" data-testid="join-request-sent">
        <Chip color="green" size="large" icon={<Check />}>Request sent</Chip>
        <Note>You’ll get an email when an admin approves your request.</Note>
      </div>
    )
  }
  return (
    <div className="space-y-2">
      <Button
        className="w-full"
        startIcon={<UserPlus />}
        onClick={() => { setError(''); ask.mutate() }}
        disabled={ask.isPending}
        loading={ask.isPending}
        data-testid="request-to-join"
      >
        Request to join
      </Button>
      <Note>Notifies the admins. They decide who joins.</Note>
      {error && <p className="text-sm text-red-600 dark:text-red-400" role="alert">{error}</p>}
    </div>
  )
}

/** An email to our team; the person writes the subject. */
function ContactTeam() {
  return (
    <Button
      variant="ghost"
      size="sm"
      className="mt-4"
      startIcon={<Mail />}
      nativeButton={false}
      role="link"
      render={<a href={`mailto:${SUPPORT_EMAIL}`} />}
      data-testid="contact-team"
    >
      Contact the OpenLoc team
    </Button>
  )
}

function Note({ children }: { children: ReactNode }) {
  return <p className="text-xs text-pretty text-gray-500 dark:text-gray-400" data-testid="join-org-note">{children}</p>
}
