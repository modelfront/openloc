import { useEffect, useState, type ReactNode } from 'react'
import { Navigate, useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { Languages } from 'lucide-react'
import { getAuthConfig, getMe, hasLiveSession, joinPortal, requestPortalAccess, type UserProfile } from '@/api'
import { AskAdmins } from '@/components/auth/AskAdmins'
import { AuthCard } from '@/components/auth/AuthCard'
import { AuthLoadCard } from '@/components/auth/AuthLoadCard'
import { HostedAuthScreen } from '@/components/auth/HostedAuthScreen'
import { SignedInAs } from '@/components/auth/SignedInAs'
import { usePageTitle } from '@/hooks/usePageTitle'
import { SELECT_ORG_PATH } from '@/lib/auth-paths'
import { emailDomain } from '@/lib/email-domain'
import { loadInOrg } from '@/lib/load-in-org'
import { apiErrorCode } from '@/lib/portal'
import { queryKeys } from '@/lib/query-keys'
import { nextFrom, withNext } from '@/lib/safe-redirect'
import { rememberPortalSignIn } from '@/lib/sign-in-page'
import LoginPage from './LoginPage'

/**
 * The translation portal's own sign-in page, for the customers of an
 * organization; `?create=1` is its sign-up form. Every sign-in started here
 * comes back here, and only then does the person join the portal, so signing
 * in on the app's page never makes anyone a customer. Whoever is signed in
 * already goes straight on.
 */
export default function PortalSignInPage() {
  const [params] = useSearchParams()
  const switching = params.get('switch') === '1'
  const [signedIn, setSignedIn] = useState<boolean | null>(switching ? false : null)
  useEffect(() => {
    rememberPortalSignIn(true)
    if (switching) return
    let gone = false
    void hasLiveSession().then(live => { if (!gone) setSignedIn(live) })
    return () => { gone = true }
  }, [switching])
  if (signedIn === false) return <LoginPage portal createAccount={params.get('create') === '1'} />
  return <JoinPortal ready={signedIn === true} next={nextFrom(params)} />
}

/** Lets the signed-in person into the portal, or says why there is no way in. */
function JoinPortal({ ready, next }: { ready: boolean; next: string | null }) {
  const config = useQuery({ queryKey: queryKeys.auth.config, queryFn: getAuthConfig })
  const me = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe, enabled: ready })
  // A visit to the demo, or an operator in an organization, joins nothing.
  const visiting = !!me.data && (!!me.data.demo || !!me.data.impersonating)
  // A query, though it writes: joining again only enters, and the page needs
  // the answer as its state. Once per visit of the page.
  const join = useQuery({
    queryKey: queryKeys.auth.portalJoin,
    queryFn: joinPortal,
    enabled: !!me.data && !visiting,
    retry: false,
    staleTime: Infinity,
    gcTime: 0,
  })
  const entered = !!join.data && 'token' in join.data
  useEffect(() => {
    if (entered) loadInOrg(next ?? '/', { replace: true })
  }, [entered, next])

  const refusal = refusalOf(apiErrorCode(join.error), me.data)
  usePageTitle(refusal?.title ?? null)
  if (visiting) return <Navigate to="/" replace />
  if (join.data && !entered) return <Navigate to={withNext(SELECT_ORG_PATH, next)} replace />

  const failed = me.isError ? { what: 'account', query: me } : join.isError ? { what: 'Portal', query: join } : null
  return (
    <HostedAuthScreen config={config.data} hosting={false} account={me.data && <SignedInAs me={me.data} />}>
      {refusal ? (
        <AuthCard icon={<Languages />} title={refusal.title} subtitle={<span data-testid="portal-refused">{refusal.text}</span>}>
          {refusal.action}
        </AuthCard>
      ) : (
        <AuthLoadCard failed={failed} />
      )}
    </HostedAuthScreen>
  )
}

/** What the page says for each refusal of the server; null for any other error. */
function refusalOf(code: string | undefined, me: UserProfile | undefined): { title: string; text: ReactNode; action?: ReactNode } | null {
  if (!code || !me) return null
  const domain = <strong className="font-medium text-gray-700 dark:text-gray-300 wrap-anywhere">{emailDomain(me.email)}</strong>
  switch (code) {
    case 'portal_off':
      return {
        title: 'The Portal is off for your organization',
        text: <>New people from {domain} can’t sign up on their own. Ask the admins for access.</>,
        action: <AskAdmins label="Request access" ask={requestPortalAccess} requestedAt={me.portal_requested_at} testId="request-portal-access" />,
      }
    case 'org_inactive':
      return { title: 'Your organization is not active', text: <>The organization for {domain} isn’t currently available. Ask its admins.</> }
    case 'free_email_domain':
      return { title: 'Use your work email', text: 'The Portal opens to people with their company’s email address. Switch to that account, or ask your organization for an invitation.' }
    case 'no_org':
      return { title: 'We couldn’t find your company’s Portal', text: <>No organization here uses {domain}. Check that you signed in with the right email, or ask your company for its Portal address.</> }
    default:
      return null
  }
}
