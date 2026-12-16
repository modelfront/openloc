import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { KeyRound, PowerOff } from 'lucide-react'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Chip } from '@/components/ui/chip'
import ConfirmDialog from '@/components/ConfirmDialog'
import { ResetTwoStepButton } from '@/components/auth/ResetTwoStepButton'
import { disableMember, enableMember, getMe, resetMemberTwoStep, type MemberDisabledReason, type MemberPageItem } from '@/api'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'
import { count } from '@/lib/plural'
import { isCustomerRole, mayChangeAccess, mayEnable } from '@/lib/roles'
import { EnableAccessButton } from '../EnableAccessButton'

/** What lists a member as an assignee, or holds their tasks and step defaults. */
export const ASSIGNEE_KEYS = [queryKeys.usersByPair.all, queryKeys.assignCandidates.all, queryKeys.tasks.all, queryKeys.workflows.all, queryKeys.projects.all] as const

/** Why the member's access is off, for the notice. */
const DISABLED_NOTICE: Record<MemberDisabledReason, string> = {
  inactive: 'A member who does not sign in for 90 days is disabled.',
  offboarded: 'An admin turned this access off.',
  archived: 'An admin archived this member: the work together ended.',
  email_changed: 'They changed their sign-in email. Enable them only if the new email is theirs.',
}

/**
 * What the viewer may do with a member's access: turn it off or on for a
 * member whose role ranks below theirs (mayChangeAccess); nobody turns their
 * own off. A member whose own email change disabled them is enabled under
 * mayEnable. In a vendor org the member's Status does both (canDisable is
 * false there; MemberPage shows VendorStatusSection).
 */
export function useMemberAccessRights(member: MemberPageItem, vendor: boolean) {
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const disabledReason: MemberDisabledReason | null = member.disabled_at ? (member.disabled_reason ?? 'inactive') : null
  const other = !!me && me.id !== member.id
  const accessChangeable = other && mayChangeAccess(me.role, member.role, vendor)
  return {
    me,
    disabledReason,
    accessChangeable,
    // A vendor org sets its members' status instead (VendorStatusSection).
    canDisable: accessChangeable && !disabledReason && !vendor,
    canEnable: other && mayEnable(me.role, member.role, vendor, disabledReason),
  }
}

/**
 * A member's access to the org, on their page: while it is off, why, and
 * Enable for a viewer who may; while it is on, Disable access (offboarding)
 * behind a confirm. Renders nothing for an enabled member the viewer may not
 * disable. In a vendor org it only says why access is off: the Status section
 * changes it. The member's page reloads after either.
 */
export function MemberAccess({ member, vendor }: { member: MemberPageItem; vendor: boolean }) {
  const { disabledReason, canDisable, canEnable } = useMemberAccessRights(member, vendor)
  const [confirmOpen, setConfirmOpen] = useState(false)
  // A customer's texts speak of the portal and their projects.
  const customer = isCustomerRole(member.role)
  const disableMut = useMutationWithToast({
    mutationFn: () => disableMember(member.id),
    successMessage: r => `${member.name} can no longer use this organization.${r.returned_tasks > 0
      ? ` ${count(r.returned_tasks, 'task')} went back to the queue.` : ''}`,
    errorMessage: 'Failed to disable access',
    // Disabling unassigns their tasks, clears step defaults and takes them
    // out of the pickers.
    invalidateKeys: [queryKeys.members.all, queryKeys.vendorWork.all, ...ASSIGNEE_KEYS],
  })
  if (!disabledReason && !canDisable) return null

  return (
    <SettingsCard title="Access" icon={<PowerOff />}>
      {disabledReason ? (
        <Alert tone="warning" title="Access disabled" data-testid="member-access-disabled">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <span>
              {DISABLED_NOTICE[disabledReason]}
              {disabledReason === 'email_changed' && member.previous_email && (
                <span className="mt-1 grid grid-cols-[auto_1fr] gap-x-2 break-all">
                  <span>Previous email:</span><span data-testid="member-previous-email">{member.previous_email}</span>
                  <span>New email:</span><span data-testid="member-new-email">{member.email}</span>
                </span>
              )}
              {!canEnable && (
                <span data-testid="member-role-locked">{disabledReason === 'email_changed'
                  ? ' Only an owner can enable an owner.'
                  : ' Only someone whose role is above theirs can enable them or change their role.'}</span>
              )}
            </span>
            {canEnable && !vendor && (
              <EnableAccessButton email={member.email} enable={() => enableMember(member.id)} invalidateKeys={vendor ? [...ASSIGNEE_KEYS, queryKeys.vendorWork.all] : ASSIGNEE_KEYS} />
            )}
          </div>
        </Alert>
      ) : (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <p className="text-xs text-gray-500 dark:text-gray-400">
            {customer
              ? 'Disable access to stop this customer from using the portal at once, for example when they leave. Their account and past projects stay.'
              : 'Disable access to stop their work here at once, for example when they leave. Their account and past work stay.'}
          </p>
          <Button
            size="sm"
            variant="destructive"
            startIcon={<PowerOff />}
            onClick={() => setConfirmOpen(true)}
            loading={disableMut.isPending}
            data-testid="member-disable"
          >
            Disable access
          </Button>
        </div>
      )}
      <ConfirmDialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title={`Disable ${member.name}?`}
        description={customer
          ? `${member.name} loses access to this organization now. Their open tasks become unassigned. Their account and past projects stay, and you can enable them again.`
          : `${member.name} loses access to this organization now. ${vendor
            ? 'Their open tasks go back to the queue; tasks they handed in still wait for delivery.'
            : 'Their open tasks become unassigned.'} Their account and past work stay, and you can enable them again.`}
        actionLabel="Disable access"
        onConfirm={() => disableMut.mutate()}
        testId="member-disable-confirm"
      />
    </SettingsCard>
  )
}

/**
 * A member's two-step sign-in, on their page: only while it is on, and only
 * for a viewer who may turn their access off too. The server refuses a person
 * who is also in another organization.
 */
export function MemberTwoStep({ member, vendor }: { member: MemberPageItem; vendor: boolean }) {
  const { accessChangeable } = useMemberAccessRights(member, vendor)
  if (!member.two_step_enabled || !accessChangeable) return null
  return (
    <SettingsCard
      title="Two-step sign-in"
      icon={<KeyRound />}
      summary={<Chip color="green" size="small">On</Chip>}
      action={<ResetTwoStepButton name={member.name} reset={() => resetMemberTwoStep(member.id)} />}
      data-testid="member-two-step"
    >
      <p className="text-xs text-gray-500 dark:text-gray-400">
        Reset it if they lost both their phone and their backup codes and can't sign in.
      </p>
    </SettingsCard>
  )
}
