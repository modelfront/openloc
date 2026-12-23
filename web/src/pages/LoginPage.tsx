import { useState, useEffect } from 'react'
import { Navigate, useNavigate, useSearchParams } from 'react-router-dom'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { AuthCard } from '@/components/auth/AuthCard'
import { HostedAuthScreen } from '@/components/auth/HostedAuthScreen'
import { devLogin, getAuthConfig, hasLiveSession, passwordLogin, type AuthConfig, type AuthResult } from '../api'
import { landPasswordSignIn, landSignIn } from '../lib/sign-in-landing'
import { GoogleSignInButton, MicrosoftSignInButton } from '@/components/auth/SsoButtons'
import { CREATE_ACCOUNT_PATH, PORTAL_SIGN_IN_PATH, SIGN_IN_PATH } from '../lib/auth-paths'
import { nextFrom, withNext } from '../lib/safe-redirect'
import { isPortalHost } from '../lib/portal-host'
import { rememberPortalSignIn } from '../lib/sign-in-page'
import { usePageTitle } from '../hooks/usePageTitle'
import { TextLink } from '@/components/ui/text-link'
import { Alert } from '@/components/ui/alert'
import { OrDivider } from '@/components/auth/OrDivider'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { errorText } from '@/lib/error-text'
import { PasswordSignUp } from '@/components/auth/PasswordSignUp'

// Sign-in: Google/Microsoft SSO or email+password. After
// authenticating, the backend decides where to land: straight into the app
// (single org) or the org picker (0 or multiple orgs).
//
// With `createAccount` it is the sign-up page of a server we host and share:
// Google, Microsoft, and a work email with a password, confirmed by a code
// the server emails. Any other server has no sign-up page and goes on to the
// sign-in form.
//
// With `portal` it is the form of the portal's sign-in page (PortalSignInPage):
// every way to sign in comes back to that page, which lets the person into the
// portal.
export default function LoginPage({ createAccount = false, portal = false }: { createAccount?: boolean; portal?: boolean }) {
  const title = createAccount
    ? portal ? 'Create your Portal account' : 'Create your account'
    : portal ? 'Sign in to the Portal' : 'Sign in'
  usePageTitle(title)
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const target = nextFrom(searchParams)
  const next = portal ? withNext(PORTAL_SIGN_IN_PATH, target) : target ?? undefined
  const [config, setConfig] = useState<AuthConfig | null>(null)
  const [serverError, setServerError] = useState('')
  const [loading, setLoading] = useState(false)
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  // The fields show after a click on "Email and password".
  const [passwordOpen, setPasswordOpen] = useState(false)
  // Dev-only "log in as…" — exercise multi-org / signup flows without the console.
  const [devEmail, setDevEmail] = useState('')

  useEffect(() => {
    // Also cleared here: both forms are one component, which stays mounted
    // when the person goes from one to the other.
    setServerError(signInErrorText(searchParams.get('error')))

    getAuthConfig()
      .then(setConfig)
      .catch(() => setConfig({ google_enabled: false, microsoft_enabled: false, dev_login_enabled: false }))
  }, [searchParams])

  useEffect(() => { rememberPortalSignIn(portal) }, [portal])

  // Already signed in (in another tab, say): go on to `next` instead of asking
  // again. Checked on load, before the form shows, and whenever the tab gets
  // focus back; not when the form is opened to sign in with another account.
  const switchingAccount = searchParams.get('switch') === '1'
  const [signedOut, setSignedOut] = useState(switchingAccount)
  useEffect(() => {
    if (switchingAccount) return
    let done = false
    const goOnIfSignedIn = () => {
      hasLiveSession().then(live => {
        if (done) return
        if (live) {
          done = true
          window.location.replace(next ?? '/')
        } else {
          setSignedOut(true)
        }
      })
    }
    goOnIfSignedIn()
    window.addEventListener('focus', goOnIfSignedIn)
    return () => {
      done = true
      window.removeEventListener('focus', goOnIfSignedIn)
    }
  }, [next, switchingAccount])

  // Auto-login in dev mode — but NOT right after an explicit sign-out
  // (?signedout=1), so signing out actually lands (and stays) on the login page,
  // nor when the form is opened to sign in with another account, nor on the
  // portal's page, which is for people other than the seed owner.
  const [autoLoginAttempted, setAutoLoginAttempted] = useState(false)
  useEffect(() => {
    const justSignedOut = searchParams.get('signedout') === '1'
    if (config?.setup_needed || !signedOut || createAccount || portal) return
    if (config?.dev_login_enabled && !autoLoginAttempted && !serverError && !justSignedOut && !switchingAccount) {
      setAutoLoginAttempted(true)
      handleDevLogin()
    }
  }, [config, signedOut]) // eslint-disable-line react-hooks/exhaustive-deps

  // Shared landing: 0 or >1 orgs → pick one; exactly 1 → the backend already
  // minted a tenant token and we can drop straight into the app. With several
  // orgs, an app page in ?next= sends the person on to the org picker, which
  // keeps `next`; the consent page has its own org selector.
  const finishLogin = (result: AuthResult) => landSignIn(result, navigate, next)

  const handleDevLogin = async (who?: Parameters<typeof devLogin>[0]) => {
    setServerError('')
    setLoading(true)
    try {
      finishLogin(await devLogin(who))
    } catch (err) {
      setServerError(errorText(err, 'Dev login failed'))
    } finally {
      setLoading(false)
    }
  }

  const handlePasswordLogin = async (e: React.FormEvent) => {
    e.preventDefault()
    setServerError('')
    setLoading(true)
    try {
      landPasswordSignIn(await passwordLogin(email.trim(), password), navigate, next)
    } catch (err) {
      setServerError(errorText(err, 'Sign in failed'))
    } finally {
      setLoading(false)
    }
  }

  // No organization yet: the first visitor sets up the server, on the app's
  // host (the Portal's has no setup page and would lead back here).
  if (config?.setup_needed && !isPortalHost()) return <Navigate to="/setup" replace />

  const showGoogle = config?.google_enabled
  const showMicrosoft = config?.microsoft_enabled
  const showDevLogin = config?.dev_login_enabled
  const showPassword = config?.password_enabled
  // With no other way to sign in, the fields show at once.
  const passwordFormOpen = passwordOpen || !(showGoogle || showMicrosoft)
  // A server we host and share: a new person signs up with the same buttons.
  const shared = !!config?.papers?.length

  const showPasswordSignup = !!config?.password_signup_enabled
  const canCreateAccount = shared && !!(showGoogle || showMicrosoft || showPasswordSignup)

  // The address of a form, with this one's query. The portal's two forms
  // share one page.
  const formAt = (create: boolean, params = new URLSearchParams(searchParams)) => {
    if (portal) {
      if (create) params.set('create', '1')
      else params.delete('create')
      return { pathname: PORTAL_SIGN_IN_PATH, search: params.toString() }
    }
    return { pathname: create ? CREATE_ACCOUNT_PATH : SIGN_IN_PATH, search: params.toString() }
  }
  if (createAccount && config && !canCreateAccount) return <Navigate to={formAt(false)} replace />

  // The other form keeps the page to open and which account is wanted, not
  // the error of a failed sign-in.
  const otherForm = () => {
    const params = new URLSearchParams(searchParams)
    params.delete('error')
    return formAt(!createAccount, params)
  }
  const subtitle = portal
    ? 'Use your work email to get translations from your organization.'
    : createAccount
    ? 'Create your OpenLoc account with your work email.'
    : config?.hosting_region
      ? 'Sign in to your account on your organization’s managed deployment of OpenLoc.'
      : 'Sign in to your account'

  return (
    <HostedAuthScreen config={config} hosting={!portal}>
      <AuthCard title={title} subtitle={subtitle}>
        {serverError && (
          <Alert tone="error" className="mb-4">{serverError}</Alert>
        )}

        {config === null || !signedOut ? (
          <LoadingPlaceholder size="sm" />
        ) : (
          <div className="space-y-4">
            {showGoogle && <GoogleSignInButton next={next} label="Google" />}

            {showMicrosoft && <MicrosoftSignInButton next={next} label="Microsoft" />}

            {createAccount && showPasswordSignup && !passwordOpen && (
              <Button type="button" variant="outline" className="w-full" onClick={() => setPasswordOpen(true)}>
                Email and password
              </Button>
            )}

            {createAccount && showPasswordSignup && passwordOpen && (
              <>
                {(showGoogle || showMicrosoft) && <OrDivider />}
                <PasswordSignUp next={next} />
              </>
            )}

            {showPassword && !createAccount && !passwordFormOpen && (
              <Button type="button" variant="outline" className="w-full" onClick={() => setPasswordOpen(true)}>
                Email and password
              </Button>
            )}

            {showPassword && !createAccount && passwordFormOpen && (
              <form onSubmit={handlePasswordLogin} className="space-y-3">
                {(showGoogle || showMicrosoft) && <OrDivider />}
                <Input
                  type="email"
                  autoFocus={passwordOpen}
                  autoComplete="email"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  placeholder="you@company.com"
                  aria-label="Email"
                />
                <Input
                  type="password"
                  autoComplete="current-password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  placeholder="Password"
                  aria-label="Password"
                />
                <Button type="submit" variant="contrast" className="w-full" disabled={loading || !email.trim() || !password}>
                  {loading ? 'Signing in...' : 'Sign in'}
                </Button>
                <p className="text-center">
                  <TextLink tone="muted" to="/forgot-password" className="text-xs">
                    Forgot password?
                  </TextLink>
                </p>
              </form>
            )}

            {showDevLogin && !createAccount && (
              <>
                {/* Dev Login is the usual one: three quarters of the row. */}
                <div className="grid grid-cols-4 gap-2">
                  <Button
                    onClick={() => handleDevLogin()}
                    disabled={loading}
                    variant="outline"
                    className="col-span-3"
                  >
                    {loading ? 'Signing in...' : 'Dev Login'}
                  </Button>
                  {/* The seed vendor org's admin: lands in the vendor org. */}
                  <Button
                    onClick={() => handleDevLogin({ as: 'vendor' })}
                    disabled={loading}
                    variant="outline"
                    aria-label="Vendor login"
                  >
                    Vendor
                  </Button>
                </div>

                {/* Dev-only: log in as any identity (created on the fly). Lets
                    you exercise multi-org / self-serve signup flows without the
                    console. Hidden in prod (dev-login is disabled there). */}
                <form
                  onSubmit={(e) => { e.preventDefault(); if (devEmail.trim()) handleDevLogin({ email: devEmail.trim() }) }}
                  className="flex gap-2 pt-2 border-t border-gray-100 dark:border-gray-800"
                >
                  <Input
                    type="email"
                    value={devEmail}
                    onChange={(e) => setDevEmail(e.target.value)}
                    placeholder="you@newco.io"
                    className="flex-1"
                  />
                  <Button type="submit" variant="outline" disabled={loading || !devEmail.trim()}>
                    Log in as
                  </Button>
                </form>
              </>
            )}

            {!showGoogle && !showMicrosoft && !showDevLogin && !showPassword && (
              <p className="text-sm text-gray-500 text-center">
                Contact your administrator for access.
              </p>
            )}

            {canCreateAccount && (
              <p className="text-center text-sm text-gray-500 dark:text-gray-400">
                {createAccount ? 'Already have an account?' : 'New to OpenLoc?'}{' '}
                <TextLink to={otherForm()}>
                  {createAccount ? 'Sign in' : 'Create your account'}
                </TextLink>
              </p>
            )}
          </div>
        )}
      </AuthCard>
    </HostedAuthScreen>
  )
}

// signInErrorText is the message for the ?error= code a failed Google or
// Microsoft sign-in comes back with.
function signInErrorText(code: string | null): string {
  if (!code) return ''
  if (code === 'personal_email') {
    return 'Personal email addresses can’t create an account. Sign in with your work email, or ask your team for an invitation.'
  }
  return 'Sign in failed. Please try again.'
}
