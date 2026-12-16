import { useState } from 'react'
import { Navigate, useParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { Globe, ListChecks } from 'lucide-react'
import {
  ApiError,
  getMe,
  getMember,
  listUserLanguagePairs,
  replaceUserLanguagePairs,
  setMemberLimits,
  setMemberStatus,
  updateMemberRoles,
  type LanguagePair,
  type MemberPageItem,
  type VendorStatusChange,
} from '@/api'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { TextLink } from '@/components/ui/text-link'
import { Button, NOTHING_CHANGED_REASON } from '@/components/ui/button'
import { MemberStateChip } from '@/components/ui/chip-presets'
import ConfirmDialog from '@/components/ConfirmDialog'
import LanguagePairsEditor, { MAX_PAIRS, pairsFromRows, rowsFromPairs, type PairRow } from '@/components/userpair/LanguagePairsEditor'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'
import { isAdminOnly, isCustomerRole, isLinguistRole, isVendorOrg, roleLabel } from '@/lib/roles'
import { PersonDialog } from './PeoplePage'
import { MemberLimitsFields, limitIds, sameLimits, useLimitOptions, type LimitIds } from '../MemberLimitsFields'
import { ORG_TEAM_PATH, orgCustomerPath } from '../org-paths'
import { ASSIGNEE_KEYS, MemberAccess, MemberTwoStep, useMemberAccessRights } from './MemberAccess'
import { usePeopleNav } from './people-nav'
import { MemberRolesField, sameRoles, useMemberRoles } from './MemberRolesField'
import { VendorStatusSection, statusCopy, useVendorStatusDraft } from '../VendorStatusSection'

const pairKey = (p: LanguagePair) => `${p.source_lang}|${p.target_lang}|${p.row_group ?? 0}`

/** Same pairs in the same rows, in any order. */
function samePairs(a: LanguagePair[], b: LanguagePair[]): boolean {
  if (a.length !== b.length) return false
  const keys = new Set(a.map(pairKey))
  return b.every(p => keys.has(pairKey(p)))
}

/** What one Save sends: null for the part that did not change. */
interface MemberChanges {
  roles: string[] | null
  pairs: LanguagePair[] | null
  limits: LimitIds | null
  /** A vendor org member's new status. */
  status: VendorStatusChange | null
}


/**
 * One team member's page: their roles, language pairs, steps and domains,
 * saved together, and their access to the org; in a vendor org also their
 * status (testing, active, on hold, disabled, archived), saved with the rest,
 * for a member the viewer may change the access of. A customer's id opens the
 * customer's page instead. Owner/admin, like the Team list that links here.
 */
export default function MemberPage() {
  const userId = Number(useParams().userId)
  const { href } = usePeopleNav()
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const query = useQuery({
    queryKey: queryKeys.members.detail(userId),
    queryFn: () => getMember(userId),
    enabled: userId > 0,
  })
  const member = query.data

  if (query.isLoading) return <PersonDialog title="Team member"><LoadingPlaceholder /></PersonDialog>
  if (!member) {
    const missing = !(userId > 0) || (query.error instanceof ApiError && query.error.status === 404)
    return (
      <PersonDialog title="Not found">
        {missing
          ? <EmptyState message="This person is not a member of the organization." action={<TextLink to={href(ORG_TEAM_PATH)}>Back to the team</TextLink>} />
          : <LoadFailed what="member" error={query.error} onRetry={() => void query.refetch()} />}
      </PersonDialog>
    )
  }
  if (isCustomerRole(member.role)) return <Navigate to={href(orgCustomerPath(member.id))} replace />
  return <MemberEditor key={member.id} member={member} vendor={isVendorOrg(me)} />
}

function MemberEditor({ member, vendor }: { member: MemberPageItem; vendor: boolean }) {
  const { go } = usePeopleNav()
  const queryClient = useQueryClient()
  const { me, disabledReason, accessChangeable, canEnable } = useMemberAccessRights(member, vendor)
  const roles = useMemberRoles(member, vendor)

  const { data: serverPairs, isLoading, isError, error, refetch } = useQuery({
    queryKey: queryKeys.userLanguagePairs.byUser(member.id),
    queryFn: () => listUserLanguagePairs(member.id),
  })
  // null until the user edits a row: until then the rows follow the saved pairs.
  const [editedRows, setEditedRows] = useState<PairRow[] | null>(null)
  const rows = editedRows ?? (serverPairs ? rowsFromPairs(serverPairs) : null)
  const pairs = rows ? pairsFromRows(rows) : null

  const limitOptions = useLimitOptions(vendor)
  const savedLimits = limitIds(member.limits)
  const [limits, setLimits] = useState<LimitIds>(savedLimits)

  // An owner or admin alone in a client org takes no tasks: no pairs, steps
  // or domains to set.
  const takesTasks = !isAdminOnly(roles.next, vendor)
  const rolesChanged = !sameRoles(roles.next, member.roles)
  // The pairs replace the whole saved set, so they only count once that set
  // has loaded: before then the rows are a placeholder that would erase it.
  const pairsChanged = takesTasks && !!pairs && !!serverPairs && !samePairs(pairs, serverPairs)
  const limitsChanged = takesTasks && !sameLimits(limits, savedLimits)
  // A vendor org sets its members' status here too, saved with the rest.
  const statusShown = vendor && me?.id !== member.id
  const statusCanChange = disabledReason ? canEnable : accessChangeable
  const status = useVendorStatusDraft(member.status)
  const statusChanged = statusShown && statusCanChange && status.changed
  const changes: MemberChanges = {
    roles: rolesChanged ? roles.next : null,
    pairs: pairsChanged ? pairs : null,
    limits: limitsChanged ? limits : null,
    status: statusChanged ? status.change() : null,
  }

  const becomesLinguist = rolesChanged && isLinguistRole(roles.next[0]) && !isLinguistRole(member.role)
  const warnings = [
    // A member switched down to linguist loses the project-manager pages.
    becomesLinguist && `${member.name} will lose project-manager access and see only the tasks assigned to them.`,
    pairsChanged && pairs.length === 0 &&
      `All ${serverPairs.length} language pair${serverPairs.length === 1 ? '' : 's'} will be removed. ${member.name} will no longer appear in workflow-assignment dropdowns filtered by language pair until pairs are re-added.`,
    statusChanged && status.losesAccess && statusCopy.confirm(member.name, 'member'),
  ].filter((w): w is string => !!w)
  const [confirmOpen, setConfirmOpen] = useState(false)

  // Each part reloads the member as soon as it is stored, so a pairs failure
  // after a role change still shows the new role.
  const reloadMembers = () => queryClient.invalidateQueries({ queryKey: queryKeys.members.all })
  const saveMut = useMutationWithToast({
    mutationFn: async (c: MemberChanges) => {
      if (c.roles) {
        await updateMemberRoles(member.id, c.roles)
        await reloadMembers()
      }
      if (c.pairs) {
        await replaceUserLanguagePairs(member.id, c.pairs)
      }
      if (c.limits) {
        await setMemberLimits(member.id, { step_definition_ids: c.limits.steps, domain_value_ids: c.limits.domains })
      }
      return c.status ? statusCopy.saved(member.name, status, 'member', await setMemberStatus(member.id, c.status)) : ''
    },
    successMessage: (statusText, c) => [
      c.roles && `${member.name} is now ${c.roles.map(roleLabel).join(' and ')}.`,
      c.pairs && 'Language pairs saved.',
      c.limits && 'Steps and domains saved.',
      statusText,
    ].filter(Boolean).join(' '),
    errorMessage: 'Failed to save the member',
    invalidateKeys: [
      queryKeys.members.all,
      queryKeys.userLanguagePairs.byUser(member.id),
      // Qualified-member lists for any source/target combination may have changed.
      queryKeys.usersByPair.all,
      // Who may take a task: pairs, steps and domains decide it.
      queryKeys.assignCandidates.all,
      // A vendor org's warning and its assign dialog read its members' limits
      // and statuses; a status change moves tasks too.
      ...(vendor ? [queryKeys.vendorWork.all, ...ASSIGNEE_KEYS] : []),
    ],
    onSuccess: () => go(ORG_TEAM_PATH),
  })

  const handleSave = () => {
    if (pairsChanged && pairs.length > MAX_PAIRS) {
      toast.error(`Max ${MAX_PAIRS} pairs per user — that's ${pairs.length}. Trim some rows.`)
      return
    }
    if (warnings.length > 0) {
      setConfirmOpen(true)
      return
    }
    saveMut.mutate(changes)
  }
  const onlyStatusWarning = warnings.length === 1 && statusChanged && status.losesAccess
  const onlyLinguistWarning = warnings.length === 1 && becomesLinguist

  return (
    <PersonDialog
      title={member.name}
      trailing={disabledReason && <MemberStateChip reason={disabledReason} />}
      saving={saveMut.isPending}
      actions={
        <Button
          onClick={handleSave}
          disabled={!rolesChanged && !pairsChanged && !limitsChanged && !statusChanged}
          disabledReason={NOTHING_CHANGED_REASON}
          loading={saveMut.isPending}
          data-testid="member-save"
        >
          Save
        </Button>
      }
    >
      <div data-testid="member-page">
        <p className="mb-5 break-all text-sm text-gray-500 dark:text-gray-400">{member.email}</p>

        <div className="space-y-5">
          <MemberRolesField roles={roles} />

          {takesTasks && (
            <SettingsCard title="Language pairs" icon={<Globe />}>
              {isLoading ? (
                <div className="py-6 text-sm text-gray-500">Loading…</div>
              ) : isError && !serverPairs ? (
                <LoadFailed what="language pairs" error={error} onRetry={() => refetch()} />
              ) : rows && (
                <LanguagePairsEditor rows={rows} onChange={setEditedRows} />
              )}
            </SettingsCard>
          )}

          {takesTasks && limitOptions && (
            <SettingsCard title="Steps and domains" icon={<ListChecks />}>
              <MemberLimitsFields value={limits} onChange={setLimits} options={limitOptions} current={member.limits} testIdPrefix="member" />
            </SettingsCard>
          )}

          <MemberTwoStep member={member} vendor={vendor} />

          <MemberAccess member={member} vendor={vendor} />

          {statusShown && (
            <VendorStatusSection
              draft={status}
              scope="member"
              canChange={statusCanChange}
              lockedReason={disabledReason === 'email_changed'
                ? 'Only an owner can enable an owner.'
                : 'Only someone whose role is at least theirs can change their status.'}
              testId="member-status"
            />
          )}
        </div>
      </div>

      <ConfirmDialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title={
          warnings.length > 1 ? 'Save these changes?'
            : onlyStatusWarning ? statusCopy.confirmTitle(member.name, status)
            : onlyLinguistWarning ? 'Change role to Linguist?'
            : `Remove all language pairs for ${member.name}?`
        }
        description={warnings.join(' ')}
        actionLabel={warnings.length > 1 ? 'Save'
          : onlyStatusWarning ? (status.status === 'archived' ? 'Archive' : 'Disable')
          : onlyLinguistWarning ? 'Change to linguist' : 'Remove all'}
        variant={onlyLinguistWarning ? 'default' : undefined}
        onConfirm={() => saveMut.mutate(changes)}
        testId="member-save-confirm"
      />
    </PersonDialog>
  )
}
