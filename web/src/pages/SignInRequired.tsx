import { useEffect, useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { getAuthConfig, getMe, verifyTwoStep, type SignInRequirement } from '../api'
import { AuthCard, AuthScreen, SignOutButton } from '@/components/auth/AuthCard'
import { GoogleSignInButton, MicrosoftSignInButton } from '@/components/auth/SsoButtons'
import { TwoStepCodeForm } from '@/components/auth/TwoStepCodeForm'
import { TwoStepSetupDialog } from '@/components/auth/TwoStepSetupDialog'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { TextLink } from '@/components/ui/text-link'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { usePageTitle } from '../hooks/usePageTitle'
import { errorText } from '@/lib/error-text'
import { queryKeys } from '@/lib/query-keys'

const PROVIDER_NAME: Record<Exclude<SignInRequirement, '2fa'>, string> = { google: 'Google', microsoft: 'Microsoft' }

/**
 * Shown while the selected org's sign-in rules refuse the session
 * (/me's sign_in_required). The person meets the rule here: enters a code,
 * sets up two-step sign-in, or signs in again with the required provider.
 */
export default function SignInRequired() {
  usePageTitle('Sign-in required')
  const me = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const config = useQuery({ queryKey: queryKeys.auth.config, queryFn: getAuthConfig })
  const [settingUp, setSettingUp] = useState(false)
  const verify = useMutation({ mutationFn: verifyTwoStep, onSuccess: () => window.location.assign('/') })

  const required = me.data?.sign_in_required
  // The rule is met (or was removed): into the app, once the setup dialog
  // (and its backup codes) is closed.
  const met = !!me.data && !required
  useEffect(() => {
    if (met && !settingUp) window.location.assign('/')
  }, [met, settingUp])
  if (!me.data || (met && !settingUp)) return <AuthScreen><LoadingPlaceholder /></AuthScreen>

  const orgName = me.data.tenant_name ?? 'Your organization'
  const provider = required === 'google' || required === 'microsoft' ? required : null

  return (
    <AuthScreen>
      <div className="w-full max-w-sm space-y-4">
        <AuthCard
          title="Sign-in required"
          subtitle={provider
            ? `${orgName} requires you to sign in with ${PROVIDER_NAME[provider]}.`
            : `${orgName} requires two-step sign-in.`}
        >
          {provider === 'google' && <GoogleSignInButton />}
          {provider === 'microsoft' && <MicrosoftSignInButton />}
          {provider && config.data && !config.data[provider === 'google' ? 'google_enabled' : 'microsoft_enabled'] && (
            <Alert tone="error" className="mt-4">This server does not offer {PROVIDER_NAME[provider]} sign-in. Ask an admin of {orgName}.</Alert>
          )}

          {!provider && me.data.two_step_enabled && (
            <>
              {verify.isError && <Alert tone="error" className="mb-4">{errorText(verify.error, 'That code is not right. Try again.')}</Alert>}
              <TwoStepCodeForm submitLabel="Continue" pending={verify.isPending} onSubmit={code => verify.mutate(code)} />
            </>
          )}
          {!provider && !me.data.two_step_enabled && (
            <Button type="button" className="w-full" onClick={() => setSettingUp(true)} data-testid="sign-in-required-setup">
              Set up two-step sign-in
            </Button>
          )}
          <p className="text-sm mt-4 text-center">
            <TextLink to="/select-org">Open another organization</TextLink>
          </p>
        </AuthCard>
        <SignOutButton />
      </div>
      {settingUp && <TwoStepSetupDialog onClose={() => setSettingUp(false)} />}
    </AuthScreen>
  )
}
