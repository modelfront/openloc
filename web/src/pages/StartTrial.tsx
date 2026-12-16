import { useEffect, type ReactNode } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { Navigate, useNavigate } from 'react-router-dom'
import { CreditCardX, HandFist, ShieldCheck } from 'lucide-react'
import { acceptDue, ApiError, getAuthConfig, getMe, getStoreTermsStatus, startSignupTrial, startWaitingTrial, START_TRIAL_PATH, STORE_TERMS_PATH, type StoreTermsStatus } from '../api'
import { AuthCard, AuthScreen } from '@/components/auth/AuthCard'
import { HostedAuthScreen } from '@/components/auth/HostedAuthScreen'
import { SignedInAs } from '@/components/auth/SignedInAs'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { usePageTitle } from '../hooks/usePageTitle'
import { errorText } from '@/lib/error-text'
import { queryKeys } from '@/lib/query-keys'
import { isAdminRole } from '@/lib/roles'
import { DELETE_AFTER_TRIAL_DAYS, TRIAL_DAYS } from '@/lib/store-plan'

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

/** One thing the trial gives: an icon, a short title, and a line under it. */
function Perk({ icon, title, children }: { icon: ReactNode; title: string; children?: ReactNode }) {
  return (
    <li className="flex gap-3">
      <span className="flex h-5 shrink-0 items-center text-gray-600 dark:text-gray-300 [&_svg]:size-5 [&_svg]:stroke-[1.5]" aria-hidden>{icon}</span>
      <span>
        <span className="block text-gray-700 dark:text-gray-300">{title}</span>
        {children && <span className="mt-1 block text-[11px] leading-snug font-normal text-muted-foreground">{children}</span>}
      </span>
    </li>
  )
}

/** An owner or admin, not an operator signed in as the organization: the only people the trial status is for. */
function useMayStartTrial(): boolean {
  const me = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  return isAdminRole(me.data?.role) && !me.data?.impersonating
}

/** An owner or admin is sent to "Try OpenLoc free and easy" while one waits. */
export function useStartTrialDue(status: StoreTermsStatus | undefined): boolean {
  return useMayStartTrial() && !!status?.trial_waiting && !startLater()
}

/**
 * A trial waits, and an owner or admin starts it here with one click: the
 * trial of a new organization, which is locked until then, or one staff gave
 * an older organization in the Store. An older organization that has not
 * accepted yet is sent to the Store Terms page to tick first. Members never
 * see this page.
 */
export default function StartTrial() {
  usePageTitle('Try OpenLoc free and easy')
  const navigate = useNavigate()
  const me = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const config = useQuery({ queryKey: queryKeys.auth.config, queryFn: getAuthConfig })
  const mayStart = useMayStartTrial()
  // The server refuses a pending organization every other call, the Store
  // Terms status included. One with no trial waiting is sent to '/', which
  // shows why it waits.
  const pending = !!me.data?.org_pending
  const signup = mayStart && !!me.data?.trial_waiting
  const status = useQuery({ queryKey: queryKeys.storeTerms, queryFn: getStoreTermsStatus, enabled: mayStart && !signup && !pending })
  const start = useMutation({
    mutationFn: async () => { await (signup ? startSignupTrial() : startWaitingTrial()) },
    // The app opens, or, for a refused trial, the page that says why.
    onSuccess: () => window.location.assign('/'),
    // Nothing waits any more: it was started in another tab.
    onError: (err) => { if (signup && err instanceof ApiError && err.status === 409) window.location.assign('/') },
  })

  const done = !!me.data && !signup && (!mayStart || pending || (!!status.data && !status.data.trial_waiting))
  useEffect(() => {
    if (done) window.location.assign('/')
  }, [done])
  // The texts below depend on who hosts the server: never pick them before
  // the server's settings are in.
  const failed = me.isError ? me : status.isError ? status : config.isError ? config : null
  if (!done && acceptDue(status.data)) return <Navigate to={STORE_TERMS_PATH} replace />
  if (!failed && (!me.data || !config.data || (!signup && !status.data) || done)) return <AuthScreen><LoadingPlaceholder /></AuthScreen>

  // A region means we host this server: managed hosting. Without one it is
  // the customer's own server.
  const region = config.data?.hosting_region?.toUpperCase()
  return (
    <HostedAuthScreen config={config.data} account={<SignedInAs me={me.data} />}>
      <div className="w-full max-w-104 space-y-4">
        {failed ? (
          <LoadFailed what="your trial" error={failed.error} onRetry={() => failed.refetch()} />
        ) : (
          <AuthCard
            width="wide" title="Try OpenLoc free and easy"
            subtitle={`Start your ${TRIAL_DAYS}-day free trial ${region ? 'with managed hosting' : 'for commercial use as a translation vendor'}`}
          >
            {start.isError && <Alert tone="error" className="mb-4">{errorText(start.error, 'The trial could not be started. Try again.')}</Alert>}
            <ul className="space-y-6 text-sm" data-testid="trial-perks">
              <Perk icon={<HandFist />} title="Fully featured">Add your team, vendors, AI, integrations and more</Perk>
              <Perk icon={<ShieldCheck />} title="Data privacy">
                {region
                  ? `SOC 2 certified private cloud in the ${region}, your AI only, deleted after ${DELETE_AFTER_TRIAL_DAYS} days`
                  : 'Your infra, your AI only'}
              </Perk>
              <Perk icon={<CreditCardX />} title="No credit card" />
            </ul>
            <Button
              type="button" variant="contrast" className="mt-8 w-full" loading={start.isPending}
              onClick={() => start.mutate()} data-testid="start-trial-submit"
            >
              {start.isError ? 'Try again' : 'Start trial'}
            </Button>
            {start.isError && !signup && (
              <Button type="button" variant="outline" className="mt-2 w-full" onClick={() => { setStartLater(); navigate('/', { replace: true }) }}>
                Continue to OpenLoc
              </Button>
            )}
          </AuthCard>
        )}
      </div>
    </HostedAuthScreen>
  )
}

/** Sends an owner or admin to "Try OpenLoc free and easy" while a trial waits; members are never sent there. */
export function StartTrialRedirect() {
  const mayStart = useMayStartTrial()
  const status = useQuery({ queryKey: queryKeys.storeTerms, queryFn: getStoreTermsStatus, enabled: mayStart })
  if (!useStartTrialDue(status.data)) return null
  return <Navigate to={START_TRIAL_PATH} replace />
}
