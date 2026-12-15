import { useState } from 'react'
import { Users } from 'lucide-react'
import { updateMemberRoles, type MemberPageItem } from '@/api'
import ConfirmDialog from '@/components/ConfirmDialog'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { Button } from '@/components/ui/button'
import { ChoiceToggle } from '@/components/ui/choice-toggle'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'
import { roleLabel } from '@/lib/roles'
import { orgTeamMemberPath } from '../org-paths'
import { usePeopleNav } from './people-nav'

/** The team roles a customer can move to. Owner is given on the Team window, by an owner. */
const TEAM_ROLES = ['admin', 'project_manager', 'linguist'] as const
type TeamRole = (typeof TEAM_ROLES)[number]

/**
 * On a customer's window: makes them a member of the team with a role, after
 * a confirmation, and opens their team window. The server drops their own
 * portal right, which only a customer has.
 */
export function MoveToTeamCard({ member }: { member: MemberPageItem }) {
  const { go } = usePeopleNav()
  const [open, setOpen] = useState(false)
  const [role, setRole] = useState<TeamRole>('linguist')
  const move = useMutationWithToast({
    mutationFn: (next: TeamRole) => updateMemberRoles(member.id, [next]),
    successMessage: (_data, next) => `${member.name} is now ${roleLabel(next)}.`,
    errorMessage: 'Failed to move the customer to the team',
    invalidateKeys: [queryKeys.members.all],
    onSuccess: () => go(orgTeamMemberPath(member.id)),
  })
  return (
    <SettingsCard title="Team" icon={<Users />}>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-xs text-gray-500 dark:text-gray-400">
          Move this person to your team when they start working on projects. They leave the Customers list.
        </p>
        <Button variant="outline" size="sm" loading={move.isPending} onClick={() => setOpen(true)} data-testid="customer-move">
          Move to team
        </Button>
      </div>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={`Move ${member.name} to the team?`}
        description="Pick their role. Their past portal projects stay theirs."
        details={(
          <ChoiceToggle
            value={role}
            onChange={setRole}
            options={TEAM_ROLES.map(r => ({ value: r, label: roleLabel(r) }))}
            aria-label="Role"
            className="mt-2"
            data-testid="customer-move-role"
          />
        )}
        actionLabel="Move to team"
        variant="default"
        onConfirm={() => move.mutate(role)}
        testId="customer-move-confirm"
      />
    </SettingsCard>
  )
}
