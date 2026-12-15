import { useEffect } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { Navigate, useNavigate } from 'react-router-dom'
import { acceptDue, getMe, getStoreTermsStatus, startWaitingTrial, START_TRIAL_PATH, STORE_TERMS_PATH, type StoreTermsStatus } from '../api'
import { AuthCard, AuthScreen, SignOutButton } from '@/components/auth/AuthCard'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { usePageTitle } from '../hooks/usePageTitle'
import { errorText } from '@/lib/error-text'
import { queryKeys } from '@/lib/query-keys'
import { isAdminRole } from '@/lib/roles'

const LATER_KEY = 'startTrialLater'

/** "Continue to OpenLoc" was clicked in this browser session: the page waits for the next visit. */
function startLater(): boolean {
  try {
    return sessionStorage.getItem(LATER_KEY) === '1'
  } catch {
    return false
  }
}

function setStartLater() {
  try {
    sessionStorage.setItem(LATER_KEY, '1')
  } catch {
    // storage blocked: the page comes back at the next load
  }
}

/** An owner or admin, not an operator signed in as the organization: the only people the trial status is for. */
function useMayStartTrial(): boolean {
  const me = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  return isAdminRole(me.data?.role) && !me.data?.impersonating
}

/** An owner or admin is sent to "Your trial" while one waits. */
export function useStartTrialDue(status: StoreTermsStatus | undefined): boolean {
  return useMayStartTrial() && !!status?.trial_waiting && !startLater()
}

/**
 * A trial staff gave in the Store waits: an owner or admin starts it here
 * with one click. An organization that has not accepted yet is sent to the
 * Store Terms page to tick first. Members never see this page.
 */
export default function StartTrial() {
  usePageTitle('Your trial')
  const navigate = useNavigate()
  const me = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const mayStart = useMayStartTrial()
  const status = useQuery({ queryKey: queryKeys.storeTerms, queryFn: getStoreTermsStatus, enabled: mayStart })
  const start = useMutation({
    mutationFn: startWaitingTrial,
    onSuccess: () => window.location.assign('/'),
  })

  const done = !!me.data && (!mayStart || (!!status.data && !status.data.trial_waiting))
  useEffect(() => {
    if (done) window.location.assign('/')
  }, [done])
  const failed = me.isError ? me : status.isError ? status : null
  if (!done && acceptDue(status.data)) return <Navigate to={STORE_TERMS_PATH} replace />
  if (!failed && (!me.data || !status.data || done)) return <AuthScreen><LoadingPlaceholder /></AuthScreen>

  const orgName = me.data?.tenant_name ?? 'Your organization'
  return (
    <AuthScreen>
      <div className="w-full max-w-sm space-y-4">
        {failed ? (
          <LoadFailed what="your trial" error={failed.error} onRetry={() => failed.refetch()} />
        ) : (
          <AuthCard title="Your trial" subtitle={`${orgName} has a trial of OpenLoc. It starts when you click below.`}>
            {start.isError && <Alert tone="error" className="mb-4">{errorText(start.error, 'The trial could not be started. Try again.')}</Alert>}
            <p className="text-sm mb-4">
              The trial lasts 14 days. After that, the organization is read-only: you can still export or delete your data. Write to support@openloc.com to buy a license.
            </p>
            <Button
              type="button" className="mt-4 w-full" loading={start.isPending}
              onClick={() => start.mutate()} data-testid="start-trial-submit"
            >
              {start.isError ? 'Try again' : 'Start trial'}
            </Button>
            {start.isError && (
              <Button type="button" variant="outline" className="mt-2 w-full" onClick={() => { setStartLater(); navigate('/', { replace: true }) }}>
                Continue to OpenLoc
              </Button>
            )}
          </AuthCard>
        )}
        <SignOutButton />
      </div>
    </AuthScreen>
  )
}

/** Sends an owner or admin to "Your trial" while a trial waits; members are never sent there. */
export function StartTrialRedirect() {
  const mayStart = useMayStartTrial()
  const status = useQuery({ queryKey: queryKeys.storeTerms, queryFn: getStoreTermsStatus, enabled: mayStart })
  if (!useStartTrialDue(status.data)) return null
  return <Navigate to={START_TRIAL_PATH} replace />
}
