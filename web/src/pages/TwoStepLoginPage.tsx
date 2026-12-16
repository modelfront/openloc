import { useState } from 'react'
import { Navigate, useLocation, useNavigate } from 'react-router-dom'
import { AuthCard, AuthScreen } from '@/components/auth/AuthCard'
import { TwoStepCodeForm } from '@/components/auth/TwoStepCodeForm'
import { Alert } from '@/components/ui/alert'
import { TextLink } from '@/components/ui/text-link'
import { twoStepLogin, type AuthRequestError } from '../api'
import { SIGN_IN_PATH } from '@/lib/auth-paths'
import { usePageTitle } from '../hooks/usePageTitle'
import { errorText } from '@/lib/error-text'
import { landSignIn, type TwoStepLoginState } from '../lib/sign-in-landing'

/**
 * The second step of a password sign-in for a person with two-step sign-in
 * on: a code from the authenticator app, or a backup code. The challenge
 * comes in the router state; without one (a reload, a typed address) the
 * person signs in again.
 */
export default function TwoStepLoginPage() {
  usePageTitle('Two-step sign-in')
  const navigate = useNavigate()
  const state = useLocation().state as TwoStepLoginState | null
  const [error, setError] = useState('')
  const [pending, setPending] = useState(false)
  if (!state?.challenge) return <Navigate to={SIGN_IN_PATH} replace />

  const submit = async (code: string) => {
    setError('')
    setPending(true)
    try {
      landSignIn(await twoStepLogin(state.challenge, code), navigate, state.next)
    } catch (err) {
      const e = err as AuthRequestError
      if (e.code === 'challenge_expired') {
        navigate(SIGN_IN_PATH, { replace: true })
        return
      }
      setError(errorText(err, 'That code is not right. Try again.'))
    } finally {
      setPending(false)
    }
  }

  return (
    <AuthScreen>
      <AuthCard title="Two-step sign-in" subtitle="Enter the code from your authenticator app.">
        {error && <Alert tone="error" className="mb-4">{error}</Alert>}
        <TwoStepCodeForm submitLabel="Sign in" pending={pending} onSubmit={code => { void submit(code) }} />
        <p className="text-center mt-4">
          <TextLink tone="muted" to={SIGN_IN_PATH} className="text-xs">Back to sign in</TextLink>
        </p>
      </AuthCard>
    </AuthScreen>
  )
}
