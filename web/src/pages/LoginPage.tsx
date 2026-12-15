import { useState, useEffect } from 'react'
import { Navigate, useNavigate, useSearchParams } from 'react-router-dom'
import { Globe } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Wordmark } from '@/components/layout/Wordmark'
import { devLogin, getAuthConfig, hasLiveSession, passwordLogin, type AuthConfig, type AuthResult } from '../api'
import { landPasswordSignIn, landSignIn } from '../lib/sign-in-landing'
import { GoogleSignInButton, MicrosoftSignInButton } from '@/components/auth/SsoButtons'
import { nextFrom } from '../lib/safe-redirect'
import { usePageTitle } from '../hooks/usePageTitle'
import { TextLink } from '@/components/ui/text-link'
import { Alert } from '@/components/ui/alert'
import { OrDivider } from '@/components/auth/OrDivider'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { errorText } from '@/lib/error-text'

// Sign-in: Google/Microsoft SSO or email+password. After
// authenticating, the backend decides where to land: straight into the app
// (single org) or the org picker (0 or multiple orgs).
export default function LoginPage() {
  usePageTitle('Sign in')
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const next = nextFrom(searchParams) ?? undefined
  const [config, setConfig] = useState<AuthConfig | null>(null)
  const [serverError, setServerError] = useState('')
  const [loading, setLoading] = useState(false)
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  // Dev-only "log in as…" — exercise multi-org / signup flows without the console.
  const [devEmail, setDevEmail] = useState('')

  useEffect(() => {
    if (searchParams.get('error')) {
      setServerError('Sign in failed. Please try again.')
    }

    getAuthConfig()
      .then(setConfig)
      .catch(() => setConfig({ google_enabled: false, microsoft_enabled: false, dev_login_enabled: false }))
  }, [searchParams])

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
  // nor when the form is opened to sign in with another account.
  const [autoLoginAttempted, setAutoLoginAttempted] = useState(false)
  useEffect(() => {
    const justSignedOut = searchParams.get('signedout') === '1'
    if (config?.setup_needed || !signedOut) return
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

  // No organization yet: the first visitor sets up the server.
  if (config?.setup_needed) return <Navigate to="/setup" replace />

  const showGoogle = config?.google_enabled
  const showMicrosoft = config?.microsoft_enabled
  const showDevLogin = config?.dev_login_enabled
  const showPassword = config?.password_enabled
  // A server we host and share: a new person signs up with the same buttons.
  const shared = !!config?.papers?.length

  return (
    <div className="min-h-screen bg-background flex flex-col items-center justify-center gap-4">
      <div className="bg-card rounded-lg shadow-sm border border-gray-200 dark:border-gray-800 p-8 w-full max-w-sm">
        <h1 className="mb-1"><Wordmark size="large" /></h1>
        <p className="text-sm text-gray-500 dark:text-gray-400 mb-6">Sign in to your account</p>

        {serverError && (
          <Alert tone="error" className="mb-4">{serverError}</Alert>
        )}

        {config === null || !signedOut ? (
          <LoadingPlaceholder size="sm" />
        ) : (
          <div className="space-y-4">
            {showGoogle && <GoogleSignInButton next={next} {...(shared && { label: 'Continue with Google' })} />}

            {showMicrosoft && <MicrosoftSignInButton next={next} {...(shared && { label: 'Continue with Microsoft' })} />}

            {shared && (showGoogle || showMicrosoft) && (
              <p className="text-xs text-gray-500 dark:text-gray-400 text-center">
                New to OpenLoc? Continue with your work email. A trial starts when you create your organization.
              </p>
            )}

            {showPassword && (
              <form onSubmit={handlePasswordLogin} className="space-y-3">
                {(showGoogle || showMicrosoft) && <OrDivider />}
                <Input
                  type="email"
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
                <Button type="submit" className="w-full" disabled={loading || !email.trim() || !password}>
                  {loading ? 'Signing in...' : 'Sign in'}
                </Button>
                <p className="text-center">
                  <TextLink tone="muted" to="/forgot-password" className="text-xs">
                    Forgot password?
                  </TextLink>
                </p>
              </form>
            )}

            {showDevLogin && (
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
          </div>
        )}
      </div>
      {config?.hosting_region && (
        <div className="flex flex-col items-center gap-1 text-sm">
          <p className="flex items-center gap-1.5 text-foreground">
            <Globe className="size-4" aria-hidden />
            <span>You are on the <strong className="font-semibold">{config.hosting_region.toUpperCase()} instance</strong></span>
          </p>
          {config.hosting_instances?.map(({ region, url }) => (
            <TextLink key={`${region} ${url}`} href={url}>Go to the {region.toUpperCase()} instance</TextLink>
          ))}
        </div>
      )}
    </div>
  )
}
