import { useEffect, useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { acceptStoreTerms, getMe, getStoreTermsStatus, storeTermsPending } from '../api'
import { AuthCard, AuthScreen, SignOutButton } from '@/components/auth/AuthCard'
import { StoreTermsConsent, STORE_TERMS_NAME } from '@/components/store-terms/StoreTermsConsent'
import { PapersConsent } from '@/components/store-terms/PapersConsent'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { TextLink } from '@/components/ui/text-link'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { usePageTitle } from '../hooks/usePageTitle'
import { errorText } from '@/lib/error-text'
import { queryKeys } from '@/lib/query-keys'
import { isAdminRole } from '@/lib/roles'
import { useStartTrialDue } from './StartTrial'

/**
 * Shown while the organization existed before the Store Terms step and has
 * not accepted them, or on a shared server has not ticked its papers:
 * nobody of it gets in until an owner or admin does. The owner or admin
 * accepts here; anyone else waits, and the page moves on by itself once
 * someone accepted. An owner or admin ticks here before a waiting trial
 * starts, also when the organization is not held.
 */
export default function StoreTermsRequired() {
  const me = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const mayAccept = isAdminRole(me.data?.role) && !me.data?.impersonating
  const status = useQuery({
    queryKey: queryKeys.storeTerms,
    queryFn: getStoreTermsStatus,
    refetchInterval: mayAccept ? false : 15000,
  })
  const [checked, setChecked] = useState(false)
  const accept = useMutation({
    mutationFn: () => acceptStoreTerms(status.data),
    onSuccess: () => window.location.assign('/'),
    // A changed list: show the new one, to be ticked again.
    onError: () => { setChecked(false); void status.refetch() },
  })
  const papers = status.data?.papers ?? []
  const shared = papers.length > 0
  usePageTitle(shared ? 'Terms' : 'Store Terms')

  const trialDue = useStartTrialDue(status.data)
  const done = !!status.data && !status.data.sign_in_required && !(trialDue && storeTermsPending(status.data))
  useEffect(() => {
    if (done) window.location.assign('/')
  }, [done])
  const failed = me.isError ? me : status.isError ? status : null
  if (!failed && (!me.data || !status.data || done)) return <AuthScreen><LoadingPlaceholder /></AuthScreen>

  const orgName = me.data?.tenant_name ?? 'Your organization'
  return (
    <AuthScreen>
      <div className="w-full max-w-sm space-y-4">
        {failed ? (
          <LoadFailed what="Store Terms" error={failed.error} onRetry={() => failed.refetch()} />
        ) : mayAccept ? (
          <AuthCard
            title={shared ? 'Accept the terms' : 'Accept the Store Terms'}
            subtitle={shared ? `${orgName} accepts these terms once, before anyone can use OpenLoc.` : `${orgName} accepts the ${STORE_TERMS_NAME} once, before anyone can use OpenLoc.`}
          >
            {accept.isError && <Alert tone="error" className="mb-4">{errorText(accept.error, 'The terms could not be accepted. Try again.')}</Alert>}
            {shared
              ? <PapersConsent papers={papers} checked={checked} onChange={setChecked} />
              : <StoreTermsConsent markdown={status.data?.markdown ?? ''} checked={checked} onChange={setChecked} />}
            <Button
              type="button" className="mt-4 w-full" loading={accept.isPending}
              disabled={!checked} disabledReason="Tick the box first."
              onClick={() => accept.mutate()} data-testid="store-terms-accept-submit"
            >
              Accept and continue
            </Button>
          </AuthCard>
        ) : (
          <AuthCard title="Waiting for an owner or admin" subtitle={`An owner or admin of ${orgName} must accept the ${shared ? 'terms' : STORE_TERMS_NAME} before anyone can use OpenLoc. This page updates once they do.`}>
            <p className="text-sm text-center">
              <TextLink to="/select-org">Open another organization</TextLink>
            </p>
          </AuthCard>
        )}
        <SignOutButton />
      </div>
    </AuthScreen>
  )
}
