import { useRef, useState } from 'react'
import { useParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { TextLink } from '@/components/ui/text-link'
import { Button, NOTHING_CHANGED_REASON } from '@/components/ui/button'
import { chipStripeClass, chipSurfaceClass } from '@/components/ui/chip'
import { MEMBER_STATE_PRESETS, VendorStatusChip } from '@/components/ui/chip-presets'
import { Hint } from '@/components/ui/tooltip'
import ConfirmDialog from '@/components/ConfirmDialog'
import { ApiError, enableVendorAdmin, getVendorOrg, setVendorLimits, setVendorStatus, type VendorOrg } from '@/api'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { formatDate } from '@/lib/datetime-format'
import { queryKeys } from '@/lib/query-keys'
import { cn } from '@/lib/utils'
import { PersonDialog } from './PeoplePage'
import { usePeopleNav } from './people-nav'
import { EnableAccessButton } from '../EnableAccessButton'
import { VendorAIAccessSection } from '../VendorAIAccessSection'
import { VendorLimitsSection } from '../VendorLimitsSection'
import { VendorOnlineOnlySection } from '../VendorOnlineOnlySection'
import { VendorSignInRuleSection } from '@/components/org/SignInRules'
import { VendorLinguistCommentsSection } from '../VendorLinguistCommentsSection'
import { VendorStatusSection, statusCopy, useVendorStatusDraft } from '../VendorStatusSection'
import { limitIds, sameLimits } from '../MemberLimitsFields'
import { ORG_VENDORS_LIST_PATH } from '../org-paths'

// What the page's Save can make stale: the Vendors list and the assign
// pickers, the tasks the vendor held, and the History of their projects.
const VENDOR_SAVE_KEYS = [
  queryKeys.vendorOrgs.all,
  queryKeys.assignCandidates.all,
  queryKeys.tasks.all,
  queryKeys.jobs.all,
  queryKeys.workflows.all,
  queryKeys.projectEvents.all,
]

/**
 * A vendor org's admins, with Enable on each admin the vendor disabled for
 * disuse (the client may enable them whatever the vendor's other admins do,
 * but not one the vendor turned off or archived itself, nor one who changed
 * their own email).
 */
function VendorAdminsSection({ org }: { org: VendorOrg }) {
  const disabled = org.admins.filter(a => a.disabled).length
  const disabledColor = MEMBER_STATE_PRESETS.disabled.color
  return (
    <SettingsCard title="Admins">
      <div className="space-y-2">
        {disabled > 0 && (
          <p className="text-xs text-gray-500 dark:text-gray-400">
            An admin who does not sign in for 90 days is disabled, and you can enable them again. Only the vendor can enable an admin it disabled or archived, or one who changed their sign-in email.
          </p>
        )}
        {org.admins.length === 0 ? (
          <p className="text-sm text-gray-500 dark:text-gray-400">No active admin.</p>
        ) : (
          <ul className="divide-y divide-gray-100 overflow-hidden rounded-md border border-gray-200 dark:divide-gray-800 dark:border-gray-800">
            {org.admins.map(a => (
              <li
                key={a.user_id}
                className={cn('relative flex min-h-11 items-center gap-2 px-3 py-1.5', a.disabled && chipSurfaceClass(disabledColor))}
                data-testid={`vendor-dialog-admin-${a.user_id}`}
                data-disabled={a.disabled || undefined}
              >
                {/* A disabled admin: the Disabled chip's colour as a tint and an edge stripe. */}
                {a.disabled && (
                  <span
                    aria-hidden="true"
                    className={cn('pointer-events-none absolute inset-y-0 left-0 w-0.5 before:absolute before:inset-0', chipStripeClass(disabledColor))}
                  />
                )}
                <Hint label={a.email}><span className="min-w-0 flex-1 truncate text-sm text-gray-700 dark:text-gray-300">{a.email}</span></Hint>
                {/* Enable alone marks a disabled admin; the line above says why. */}
                {a.disabled && !a.offboarded && !a.archived && !a.email_changed && <EnableAccessButton email={a.email} enable={() => enableVendorAdmin(org.id, a.user_id)} />}
                {a.offboarded && (
                  <span className="text-xs text-gray-500 dark:text-gray-400" data-testid={`vendor-dialog-admin-offboarded-${a.user_id}`}>
                    Disabled by the vendor
                  </span>
                )}
                {a.archived && (
                  <span className="text-xs text-gray-500 dark:text-gray-400" data-testid={`vendor-dialog-admin-archived-${a.user_id}`}>
                    Archived by the vendor
                  </span>
                )}
                {a.email_changed && (
                  <span className="text-xs text-gray-500 dark:text-gray-400" data-testid={`vendor-dialog-admin-email-changed-${a.user_id}`}>
                    Changed their email; the vendor enables them
                  </span>
                )}
              </li>
            ))}
          </ul>
        )}
      </div>
    </SettingsCard>
  )
}

/**
 * One vendor org's page, opened from its row in the Vendors list: its admins,
 * what the vendor may do with AI channels, whether it works online only,
 * whether its linguists may write comments you read (these switches save as
 * they change), and the steps and domains it may
 * take and its status, which the page's Save sends together (a status that
 * ends access asks to confirm first). Owner/admin, customer orgs only.
 */
export default function VendorOrgPage() {
  const vendorId = Number(useParams().vendorId)
  const { href } = usePeopleNav()
  const query = useQuery({
    queryKey: queryKeys.vendorOrgs.detail(vendorId),
    queryFn: () => getVendorOrg(vendorId),
    enabled: vendorId > 0,
  })
  const org = query.data

  if (query.isLoading) return <PersonDialog title="Vendor"><LoadingPlaceholder /></PersonDialog>
  if (!org) {
    const missing = !(vendorId > 0) || (query.error instanceof ApiError && query.error.status === 404)
    return (
      <PersonDialog title="Not found">
        {missing
          ? <EmptyState message="This vendor is not one of yours." action={<TextLink to={href(ORG_VENDORS_LIST_PATH)}>Back to the vendors</TextLink>} />
          : <LoadFailed what="vendor" error={query.error} onRetry={() => void query.refetch()} />}
      </PersonDialog>
    )
  }
  return <VendorOrgEditor key={org.id} org={org} />
}

function VendorOrgEditor({ org }: { org: VendorOrg }) {
  const { go } = usePeopleNav()
  const queryClient = useQueryClient()
  const savedLimits = limitIds(org.limits)
  const [limits, setLimits] = useState(savedLimits)
  const limitsChanged = !sameLimits(limits, savedLimits)
  const status = useVendorStatusDraft(org.status)
  const [confirmOpen, setConfirmOpen] = useState(false)
  // The limits saved by this Save, so a status that then fails does not hide them.
  const limitsSaved = useRef(false)

  const save = useMutationWithToast({
    mutationFn: async () => {
      const done: string[] = []
      limitsSaved.current = false
      if (limitsChanged) {
        await setVendorLimits(org.id, { step_definition_ids: limits.steps, domain_value_ids: limits.domains })
        limitsSaved.current = true
        void queryClient.invalidateQueries({ queryKey: queryKeys.vendorOrgs.all })
        done.push('Steps and domains saved.')
      }
      if (status.changed) {
        done.push(statusCopy.saved(org.name, status, 'vendor', await setVendorStatus(org.id, status.change())))
      }
      return done.join(' ')
    },
    successMessage: text => text,
    errorMessage: 'Failed to save the vendor',
    invalidateKeys: VENDOR_SAVE_KEYS,
    onSuccess: () => go(ORG_VENDORS_LIST_PATH),
    onError: () => { if (limitsSaved.current) toast.success('Steps and domains saved.') },
  })
  const submit = () => (status.losesAccess ? setConfirmOpen(true) : save.mutate())

  return (
    <PersonDialog
      title={org.name}
      trailing={<VendorStatusChip status={org.status.status} data-testid="vendor-org-status-chip" />}
      saving={save.isPending}
      actions={
        <Button
          onClick={submit}
          disabled={!limitsChanged && !status.changed}
          disabledReason={NOTHING_CHANGED_REASON}
          loading={save.isPending}
          data-testid="vendor-org-save"
        >
          Save
        </Button>
      }
    >
      <div data-testid="vendor-org-page">
        <p className="mb-5 text-sm text-gray-500 dark:text-gray-400">Vendor since {formatDate(org.created_at)}</p>
        <div className="space-y-5">
          <VendorAdminsSection org={org} />
          <VendorAIAccessSection org={org} />
          <VendorOnlineOnlySection org={org} />
          <VendorSignInRuleSection vendorTenantId={org.id} />
          <VendorLinguistCommentsSection org={org} />
          <VendorLimitsSection org={org} value={limits} onChange={setLimits} disabled={save.isPending} />
          <VendorStatusSection draft={status} scope="vendor" canChange testId="vendor-org-status" />
        </div>
      </div>
      <ConfirmDialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title={statusCopy.confirmTitle(org.name, status)}
        description={statusCopy.confirm(org.name, 'vendor')}
        actionLabel={status.status === 'archived' ? 'Archive' : 'Disable'}
        onConfirm={() => save.mutate()}
        testId="vendor-org-save-confirm"
      />
    </PersonDialog>
  )
}
