import { useState } from 'react'
import { Navigate, useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { ShieldCheck } from 'lucide-react'
import { ApiError, getMember, getOrgSettings, setMemberPortalRights, type MemberPageItem, type OrgSettings } from '@/api'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { Button, NOTHING_CHANGED_REASON } from '@/components/ui/button'
import { ChoiceToggle, type ChoiceToggleOption } from '@/components/ui/choice-toggle'
import { TextLink } from '@/components/ui/text-link'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { formatDate } from '@/lib/datetime-format'
import { queryKeys } from '@/lib/query-keys'
import { isCustomerRole } from '@/lib/roles'
import { PersonDialog } from './PeoplePage'
import { ORG_CUSTOMERS_PATH, orgTeamMemberPath } from '../org-paths'
import { MemberAccess, MemberTwoStep } from './MemberAccess'
import { MoveToTeamCard } from './MoveToTeamCard'
import { PortalRightsRows } from './PortalRightsRows'
import { usePeopleNav } from './people-nav'

/** The customer's own right to human workflows, or the domain's ('domain'). */
type RightsPick = 'domain' | 'yes' | 'no'

const toPick = (human: boolean | null | undefined): RightsPick => human == null ? 'domain' : human ? 'yes' : 'no'
const fromPick = (pick: RightsPick): boolean | null => pick === 'domain' ? null : pick === 'yes'

/** How the customer joined, and when. */
function joinedLine(member: MemberPageItem, domain: string | null | undefined): string {
  const date = formatDate(member.created_at)
  if (member.joined_via === 'domain') return `Joined through ${domain ? `@${domain}` : 'the email domain'} on ${date}`
  if (member.joined_via === 'invite') return `Joined by invitation on ${date}`
  return `Joined on ${date}`
}

/**
 * What the customer may use in the portal, one row each: AI translation,
 * always on, and human translation, which follows the organization default
 * (the email domain's setting) or is set for this customer. With no email
 * domain there is no organization default to follow.
 */
function PortalRightsCard({ settings, pick, onPick }: { settings: OrgSettings; pick: RightsPick; onPick: (p: RightsPick) => void }) {
  const options: ChoiceToggleOption<RightsPick>[] = [
    ...(settings.domain ? [{ value: 'domain' as const, label: 'Default' }] : []),
    { value: 'yes', label: 'Yes' },
    { value: 'no', label: 'No' },
  ]
  return (
    <SettingsCard title="Portal rights" icon={<ShieldCheck />}>
      <PortalRightsRows humanNote={settings.domain ? `Default for the organization: ${settings.domain_portal_human ? 'yes' : 'no'}` : 'Setups where a person works on a step'}>
        <ChoiceToggle value={pick} onChange={onPick} options={options} size="sm" aria-label="Human translation" data-testid="customer-rights" />
      </PortalRightsRows>
    </SettingsCard>
  )
}

/** One customer's window: their rights, saved with the window's Save, and their access. */
function CustomerEditor({ member, settings }: { member: MemberPageItem; settings: OrgSettings }) {
  const { go } = usePeopleNav()
  // Without a domain there is nothing to follow: the domain's default is shown as their own.
  const saved = settings.domain ? toPick(member.portal_human) : toPick(member.portal_human ?? settings.domain_portal_human)
  const [pick, setPick] = useState<RightsPick>(saved)
  const save = useMutationWithToast({
    mutationFn: (next: boolean | null) => setMemberPortalRights(member.id, next),
    successMessage: 'Portal rights saved',
    errorMessage: 'Failed to save the portal rights',
    invalidateKeys: [queryKeys.members.all],
    onSuccess: () => go(ORG_CUSTOMERS_PATH),
  })
  return (
    <PersonDialog
      title={member.name}
      saving={save.isPending}
      actions={
        <Button
          onClick={() => save.mutate(fromPick(pick))}
          disabled={pick === saved}
          disabledReason={NOTHING_CHANGED_REASON}
          loading={save.isPending}
          data-testid="customer-rights-save"
        >
          Save
        </Button>
      }
    >
      <div className="space-y-5">
        <div className="text-sm text-gray-500 dark:text-gray-400">
          <p className="text-gray-900 dark:text-gray-100" data-testid="customer-email">{member.email}</p>
          <p data-testid="customer-joined">{joinedLine(member, settings.domain)}</p>
        </div>
        <PortalRightsCard settings={settings} pick={pick} onPick={setPick} />
        <MoveToTeamCard member={member} />
        <MemberTwoStep member={member} vendor={false} />
        <MemberAccess member={member} vendor={false} />
      </div>
    </PersonDialog>
  )
}

/** Not in the org: a short note and the way back. */
function NotFound() {
  const { href } = usePeopleNav()
  return (
    <EmptyState
      message="This customer is not in your organization."
      action={<TextLink to={href(ORG_CUSTOMERS_PATH)}>Back to customers</TextLink>}
    />
  )
}

/**
 * People > Customers > one customer (owner/admin): how they joined, what they
 * may use in the portal, a move to the team, and their access. A member who is not a customer
 * opens on the team member's page.
 */
export default function CustomerPage() {
  const userId = Number(useParams().userId)
  const valid = Number.isInteger(userId) && userId > 0
  const memberQuery = useQuery({
    queryKey: queryKeys.members.detail(userId),
    queryFn: () => getMember(userId),
    enabled: valid,
  })
  const settingsQuery = useQuery({ queryKey: queryKeys.orgSettings.general, queryFn: getOrgSettings })
  const { href } = usePeopleNav()
  const member = memberQuery.data
  const settings = settingsQuery.data

  if (member && !isCustomerRole(member.role)) return <Navigate to={href(orgTeamMemberPath(member.id))} replace />

  const notFound = !valid || (memberQuery.error instanceof ApiError && memberQuery.error.status === 404)
  if (member && settings) return <CustomerEditor key={`${member.id}:${String(member.portal_human)}`} member={member} settings={settings} />
  const body = () => {
    if (notFound) return <NotFound />
    if (memberQuery.isError) return <LoadFailed what="customer" error={memberQuery.error} onRetry={() => void memberQuery.refetch()} />
    if (settingsQuery.isError) return <LoadFailed what="email domain settings" error={settingsQuery.error} onRetry={() => void settingsQuery.refetch()} />
    return <LoadingPlaceholder />
  }

  return (
    <PersonDialog title={member?.name ?? (notFound ? 'Not found' : 'Customer')}>
      {body()}
    </PersonDialog>
  )
}
