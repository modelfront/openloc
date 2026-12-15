import { useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { Building2, Mail } from 'lucide-react'
import { listOrgs, getMe, selectOrg, adoptCookieSession, EMAIL_CHANGE_ERRORS, type MemberDisabledReason, type Org } from '../api'
import { queryKeys } from '../lib/query-keys'
import { useMutationWithToast } from '../hooks/use-mutation-with-toast'
import { CreateOrgCard } from '../components/CreateOrgCard'
import { Button } from '../components/ui/button'
import { MemberStateChip, VendorOrgChip } from '../components/ui/chip-presets'
import { Alert } from '../components/ui/alert'
import { ChangeEmailDialog } from '../components/auth/ChangeEmailDialog'
import { ASK_ADMIN_TITLE, AskAdminCard } from '../components/auth/AskAdminCard'
import { AuthScreen, SignOutButton } from '../components/auth/AuthCard'
import { usePageTitle } from '../hooks/usePageTitle'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { nextFrom } from '../lib/safe-redirect'

/** Why the person can't enter an org, by why the membership is disabled. */
const DISABLED_TEXT: Record<MemberDisabledReason, string> = {
  inactive: 'Not used for 90 days. Ask its admin to enable your access.',
  offboarded: 'An admin turned your access off.',
  archived: 'The organization archived your access.',
  // The Disabled chip says the state; the line says what to do.
  email_changed: 'Ask an owner or admin to enable your access.',
}

// The org picker. Rendered after
// authentication when the identity has 0 or >1 orgs. Selecting an org exchanges
// the identity token for a tenant-scoped token and drops into the app. When the
// identity has NO org, it can create one (self-serve signup), or, when its
// email domain already has an org, is told whom to ask. It is the main place
// to change the sign-in email, which changes for every org listed.
export default function OrgPicker() {
  const [params, setParams] = useSearchParams()
  // A confirmed change comes back here with the fresh session in the cookie
  // only: the stored token is refused now. Read once, before the first
  // request.
  const [notice] = useState(() => {
    const changed = params.get('email_changed') === '1'
    if (changed) adoptCookieSession()
    return { changed, error: params.get('email_change_error') }
  })
  // The page a link opened before the sign-in: entering an org opens it.
  const [next] = useState(() => nextFrom(params))
  useEffect(() => {
    if (notice.changed || notice.error) setParams({}, { replace: true })
  }, [notice, setParams])
  const [changingEmail, setChangingEmail] = useState(false)
  const { data: orgs, isLoading, isError, error, refetch } = useQuery({
    queryKey: queryKeys.auth.orgs,
    queryFn: listOrgs,
  })
  const { data: me, isLoading: meLoading, error: meError, refetch: refetchMe } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const noOrgs = orgs?.length === 0
  // A link that names a page (?next=) goes straight on when there is nothing
  // to choose: an org is entered already, or the person has just one.
  const inOrg = !!next && !!me && !me.needs_org_selection
  const onlyOrg = next && me?.needs_org_selection && orgs?.length === 1 && !orgs[0].disabled_at ? orgs[0] : null
  // With no org, /me says whether this email can create one.
  const blocked = noOrgs ? me?.signup_blocked : undefined
  const enter = useMutationWithToast({
    mutationFn: (tenantId: number) => selectOrg(tenantId),
    successMessage: 'Organization selected',
    errorMessage: 'Could not enter organization',
    // Full reload so every cached query (me, projects, …) refetches under the
    // newly-selected org's token rather than the previous org's.
    onSuccess: () => { window.location.href = next ?? '/' },
  })

  // A failed automatic entry shows the list, to pick the org by hand.
  const loading = isLoading || (noOrgs && meLoading) || inOrg || (!!onlyOrg && !enter.isError)
  usePageTitle(loading ? null : blocked ? ASK_ADMIN_TITLE[blocked] : 'Choose an organization')

  const { mutate: enterOrg } = enter
  useEffect(() => {
    if (inOrg) window.location.replace(next!)
    else if (onlyOrg) enterOrg(onlyOrg.tenant_id)
  }, [inOrg, onlyOrg, next, enterOrg])

  const signInEmail = me && !me.demo && !me.impersonating && (
    <div className="flex flex-wrap items-center justify-center gap-2">
      <span className="text-sm text-gray-700 dark:text-gray-300 break-all" data-testid="org-picker-email">{me.email}</span>
      <Button type="button" variant="outline" size="xs" startIcon={<Mail />} onClick={() => setChangingEmail(true)} data-testid="org-picker-change-email">
        Change sign-in email
      </Button>
    </div>
  )

  return (
    <AuthScreen>
      <div className="w-full max-w-sm">
        {!loading && !blocked && (
          <div className="text-center mb-6">
            <h1 className="text-2xl font-normal text-gray-900 dark:text-gray-100">Choose an organization</h1>
            <p className="text-sm text-gray-500 dark:text-gray-400 mt-1">Select which workspace to open.</p>
            {signInEmail && <div className="mt-3">{signInEmail}</div>}
          </div>
        )}

        {notice.error && (
          <Alert tone="error" className="mb-4" data-testid="email-change-error">
            {EMAIL_CHANGE_ERRORS[notice.error] ?? EMAIL_CHANGE_ERRORS.failed}
          </Alert>
        )}

        {blocked && me ? (
          <AskAdminCard block={blocked} email={me.email}>{signInEmail}</AskAdminCard>
        ) : (
          <div className="bg-card rounded-lg border border-gray-200 dark:border-gray-800 p-4">
            {loading ? (
              <LoadingPlaceholder size="sm" />
            ) : isError ? (
              <LoadFailed what="organizations" error={error} onRetry={() => { void refetch() }} />
            ) : noOrgs && !me ? (
              <LoadFailed what="account" error={meError} onRetry={() => { void refetchMe() }} />
            ) : !orgs || orgs.length === 0 ? (
              <CreateOrgCard email={me?.email} />
            ) : (
              <ul className="space-y-2">
                {orgs.map((org: Org) => (
                  <li key={org.tenant_id}>
                    {/* eslint-disable-next-line no-restricted-syntax -- whole-card org selection target, not an action button */}
                    <button
                      type="button"
                      // The org disabled this membership: someone there
                      // enables it; until then there is nothing to enter.
                      disabled={enter.isPending || !!org.disabled_at}
                      onClick={() => enter.mutate(org.tenant_id)}
                      className="w-full flex items-center gap-3 px-3 py-3 rounded-md border border-gray-200 dark:border-gray-700 bg-white dark:bg-gray-800 text-left hover:bg-gray-50 dark:hover:bg-gray-700 transition-colors disabled:opacity-50 cursor-pointer"
                    >
                      <span className="flex items-center justify-center w-9 h-9 rounded-md bg-gray-100 dark:bg-gray-700 text-gray-500 dark:text-gray-300 shrink-0">
                        <Building2 className="w-5 h-5" />
                      </span>
                      <span className="min-w-0 flex-1">
                        <span className="flex min-w-0 items-center gap-2">
                          <span className="truncate text-sm font-medium text-gray-900 dark:text-gray-100">
                            {org.tenant_name}
                          </span>
                          {org.tenant_kind === 'vendor' && <VendorOrgChip />}
                        </span>
                        {org.tenant_kind === 'vendor' && org.client_org_name && (
                          <span className="block text-xs text-gray-500 dark:text-gray-400 truncate" data-testid={`org-vendor-for-${org.tenant_id}`}>
                            Vendor for {org.client_org_name}
                          </span>
                        )}
                        <span className="block text-xs text-gray-500 dark:text-gray-400 capitalize">
                          {org.role.replace('_', ' ')}
                        </span>
                        {org.disabled_at && (
                          <span className="block text-xs text-gray-500 dark:text-gray-400" data-testid={`org-disabled-${org.tenant_id}`}>
                            {DISABLED_TEXT[org.disabled_reason ?? 'inactive']}
                          </span>
                        )}
                      </span>
                      {org.disabled_at && <MemberStateChip reason={org.disabled_reason} />}
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}

        {changingEmail && <ChangeEmailDialog from="orgs" onClose={() => setChangingEmail(false)} />}

        <SignOutButton className="mt-4" />
      </div>
    </AuthScreen>
  )
}
