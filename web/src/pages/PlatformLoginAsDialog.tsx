import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { listPlatformOrgMembers, loginAsOrg, loginAsUser, platformResetTwoStep, type PlatformMember } from '../api'
import { queryKeys } from '../lib/query-keys'
import { roleLabel } from '../lib/roles'
import { useDebounce } from '@/hooks/useDebounce'
import { useMutationWithToast } from '../hooks/use-mutation-with-toast'
import { Button } from '@/components/ui/button'
import { ResetTwoStepButton } from '@/components/auth/ResetTwoStepButton'
import { Combobox, type ComboboxOption } from '@/components/ui/combobox'
import { FormField } from '@/components/ui/form-field'
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription } from '@/components/ui/dialog'

/** The picker's first row: the operator opens the org as themselves. */
const YOURSELF = 'yourself'
/** A greyed row under Members: searching, failed, or no match. */
const MEMBERS_STATE = 'members-state'

export interface LoginAsOrg {
  tenantId: number
  name: string
  /** The operator is a member: the org switcher is the way in as themselves. */
  isSelf: boolean
}

// Platform console: log in to an org as yourself (owner access, your changes
// under your name) or as one of its members (their role and access, changes
// under their name). A picked member's two-step sign-in can be reset here too.
export function PlatformLoginAsDialog({ org, onClose }: { org: LoginAsOrg | null; onClose: () => void }) {
  const [search, setSearch] = useState('')
  const [picked, setPicked] = useState<PlatformMember | typeof YOURSELF | null>(null)
  const q = useDebounce(search.trim(), 250)
  const tenantId = org?.tenantId ?? 0
  const { data: members, isFetching, isError } = useQuery({
    queryKey: queryKeys.platform.orgMembers(tenantId, q),
    queryFn: () => listPlatformOrgMembers(tenantId, q),
    enabled: org !== null,
  })
  const pickedMember = picked !== null && picked !== YOURSELF ? picked : null
  const options = useMemo(() => {
    const list = members ?? []
    // The pick stays among the options so the field can still name it.
    const all = pickedMember && !list.some(m => m.id === pickedMember.id) ? [pickedMember, ...list] : list
    const people: ComboboxOption[] = all.map(m => ({
      value: String(m.id),
      label: `${m.name} (${m.email})`,
      chip: roleLabel(m.role),
      group: 'Members',
    }))
    // The list always holds the Yourself row, so the combobox's own empty text
    // never shows: the members' state is a row of its own.
    const state = isError ? 'Could not load the users' : isFetching ? 'Searching…' : people.length === 0 ? 'No matching users' : null
    if (state) people.push({ value: MEMBERS_STATE, label: state, group: 'Members', disabled: true })
    if (org?.isSelf) return people
    return [{ value: YOURSELF, label: 'Yourself — owner access', chip: 'Operator', group: 'Operator' }, ...people]
  }, [members, pickedMember, org?.isSelf, isError, isFetching])

  const login = useMutationWithToast({
    mutationFn: (pick: PlatformMember | typeof YOURSELF) =>
      pick === YOURSELF ? loginAsOrg(tenantId) : loginAsUser(tenantId, pick.id),
    successMessage: 'Logging in…',
    errorMessage: 'Could not log in',
    // Full reload so every cached query refetches under the new session.
    onSuccess: () => { window.location.href = '/' },
  })

  const close = () => { setSearch(''); setPicked(null); onClose() }
  const pick = (v: string) =>
    setPicked(v === YOURSELF ? YOURSELF : (members ?? []).find(m => String(m.id) === v) ?? picked)

  return (
    <Dialog open={org !== null} keepOpen={login.isPending} onOpenChange={(o) => { if (!o) close() }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Log in to {org?.name}</DialogTitle>
          <DialogDescription>
            {picked === null
              ? (org?.isSelf
                ? 'Pick a user to see and do what they do. Your changes are saved under their name.'
                : 'Pick yourself for owner access with your changes under your name, or a user to see and do what they do with your changes under their name.')
              : picked === YOURSELF
                ? 'You open the organization with owner access. Your changes are saved under your name.'
                : 'You see and do what this user does, with their role. Your changes are saved under their name.'}
          </DialogDescription>
        </DialogHeader>
        <form className="space-y-3" onSubmit={(e) => { e.preventDefault(); if (picked) login.mutate(picked) }}>
          <FormField label="Log in as">
            <Combobox
              value={picked === YOURSELF ? YOURSELF : pickedMember ? String(pickedMember.id) : ''}
              options={options}
              onSearchChange={setSearch}
              onChange={pick}
              placeholder="Pick yourself or a user"
              searchPlaceholder="Search by name or email"
              className="w-full"
              aria-label="Log in as"
              data-testid="platform-login-as-select"
            />
          </FormField>
          {pickedMember?.two_step_enabled && (
            <div className="flex flex-wrap items-center justify-between gap-3">
              <p className="text-xs text-gray-500 dark:text-gray-400">Two-step sign-in is on.</p>
              <ResetTwoStepButton
                key={pickedMember.id}
                name={pickedMember.name}
                reset={() => platformResetTwoStep(tenantId, pickedMember.id)}
                onReset={() => setPicked(p => p === pickedMember ? { ...pickedMember, two_step_enabled: false } : p)}
              />
            </div>
          )}
          <div className="flex justify-end gap-2 pt-1">
            <Button type="button" variant="outline" onClick={close} disabled={login.isPending}>Cancel</Button>
            <Button type="submit" disabled={!picked || login.isPending} disabledReason={picked ? undefined : 'Pick yourself or a user first.'}>
              {login.isPending ? 'Logging in…' : 'Log in'}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}
