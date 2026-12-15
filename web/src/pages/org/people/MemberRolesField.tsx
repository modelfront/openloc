import { useState } from 'react'
import { UserCog } from 'lucide-react'
import type { MemberPageItem } from '@/api'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { MultiCombobox } from '@/components/ui/combobox'
import { FormField } from '@/components/ui/form-field'
import { isLinguistRole, isManagerRole, mayChangeAccess, normalizeRole, roleLabel, teamRoles } from '@/lib/roles'
import { useMemberAccessRights } from './MemberAccess'

/** The same roles in the same order: the main one first. */
export const sameRoles = (a: readonly string[], b: readonly string[]) =>
  a.length === b.length && a.every((r, i) => normalizeRole(r) === normalizeRole(b[i]))

/**
 * Roles in the shape Save sends: the management role (Owner, Admin or Project
 * manager) first, then Linguist when it is picked too; Linguist alone otherwise.
 */
function shapeRoles(roles: readonly string[]): string[] {
  const manager = roles.find(isManagerRole)
  const linguist = roles.some(isLinguistRole)
  if (!manager) return linguist ? ['linguist'] : []
  return linguist ? [manager, 'linguist'] : [manager]
}

/**
 * The picks after one click in the Roles picker. It keeps what the server
 * stores (one management role, plus Linguist): a newly picked management role
 * replaces the other one, and removing the last role is ignored.
 */
export function nextRolePicks(current: readonly string[], picked: readonly string[]): string[] {
  if (picked.length === 0) return [...current]
  const added = picked.find(r => isManagerRole(r) && !current.includes(r))
  return shapeRoles(added ? picked.filter(r => !isManagerRole(r) || r === added) : picked)
}

/**
 * A member's roles as picked on their page: at most one of Owner, Admin and
 * Project manager, and Linguist next to it or alone. `next` is what Save
 * sends, the main role first.
 */
export function useMemberRoles(member: MemberPageItem, vendor: boolean) {
  const { me, disabledReason, accessChangeable } = useMemberAccessRights(member, vendor)
  const saved = shapeRoles(member.roles)
  const [picks, setPicks] = useState(saved)
  // A disabled member's role changes only when the viewer outranks both their
  // role and the new one, as the server's CheckRoleChange requires. Picks that
  // disabling made unavailable fall back to the saved roles.
  const allowed = (role: string) => !disabledReason || role === member.role || mayChangeAccess(me?.role, role, vendor)
  const next = picks.every(allowed) ? picks : saved
  return {
    next,
    setPicks: (picked: string[]) => setPicks(nextRolePicks(next, picked)),
    locked: !!disabledReason && !accessChangeable,
    options: teamRoles(vendor).map(value => ({ value, label: roleLabel(value), disabled: !allowed(value) })),
  }
}

/**
 * The Roles card of a member's page: one picker for all their roles. A team
 * member never becomes a customer here.
 */
export function MemberRolesField({ roles }: { roles: ReturnType<typeof useMemberRoles> }) {
  return (
    <SettingsCard title="Roles" icon={<UserCog />}>
      <FormField label="Roles" description="Linguist can be added to any other role." className="max-w-sm">
        <MultiCombobox
          value={roles.next}
          onChange={roles.setPicks}
          options={roles.options}
          searchable={false}
          disabled={roles.locked}
          className="w-full"
          data-testid="member-roles"
        />
      </FormField>
    </SettingsCard>
  )
}
