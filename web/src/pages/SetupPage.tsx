import { useState } from 'react'
import { Navigate, useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { getAuthConfig, type Paper, type SetupProvider, type SetupProviders } from '../api'
import { AuthCard, AuthScreen } from '@/components/auth/AuthCard'
import { SetupPasswordStep } from '@/components/auth/SetupPasswordStep'
import { PapersConsent } from '@/components/store-terms/PapersConsent'
import { PROVIDER_NAME, SetupProviderStep, setupErrorText } from '@/components/auth/SetupProviderStep'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { FormField } from '@/components/ui/form-field'
import { Input } from '@/components/ui/input'
import { RadioOption } from '@/components/ui/radio-option'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { SIGN_IN_PATH } from '@/lib/auth-paths'
import { usePageTitle } from '../hooks/usePageTitle'
import { queryKeys } from '@/lib/query-keys'

type Method = 'password' | SetupProvider
type Step = 'org' | 'method' | 'owner'

const STEP_NUMBER: Record<Step, number> = { org: 1, method: 2, owner: 3 }

const PROVIDER_HINT: Record<SetupProvider, string> = {
  google: 'You need a client ID and secret from an OAuth client in Google Cloud.',
  microsoft: 'You need a client ID and secret from an app registered in Microsoft Entra.',
}

const SAVE_PROBLEM: Record<Exclude<SetupProviders['save_problem'], ''>, string> = {
  no_env_file: 'Not available on this server.',
  not_writable: 'OpenLoc cannot save its settings file. See the self-hosting guide.',
}

/**
 * First-run setup of a server that is not set up yet, in three steps: the
 * organization's name and the tick on the Store Terms, how the owner signs
 * in (password, Google or Microsoft), then the owner. With a provider, the person it verifies becomes
 * the owner. Once any organization exists the page sends everyone to sign-in.
 */
export default function SetupPage() {
  usePageTitle('Set up OpenLoc')
  const config = useQuery({ queryKey: queryKeys.auth.config, queryFn: getAuthConfig })
  if (config.isPending) return <AuthScreen><LoadingPlaceholder /></AuthScreen>
  if (config.data && !config.data.setup_needed) return <Navigate to={SIGN_IN_PATH} replace />
  return <SetupWizard providers={config.data?.setup_providers} storeTerms={config.data?.store_terms} loadFailed={config.isError} onSetupDone={() => { void config.refetch() }} />
}

function SetupWizard({ providers, storeTerms, loadFailed, onSetupDone }: { providers?: SetupProviders; storeTerms?: Paper; loadFailed: boolean; onSetupDone: () => void }) {
  const [searchParams] = useSearchParams()
  // Back from the provider (with an error, or after leaving it): resume on the
  // last step with what the visitor chose.
  const pending = providers?.pending
  const [step, setStep] = useState<Step>(pending ? 'owner' : 'org')
  const [orgName, setOrgName] = useState(pending?.org_name ?? '')
  const [orgError, setOrgError] = useState('')
  // A provider setup the browser started was ticked before it left.
  const [acceptTerms, setAcceptTerms] = useState(!!pending)
  const [method, setMethod] = useState<Method>(pending?.provider ?? 'password')
  const [returnError, setReturnError] = useState(() => {
    const code = searchParams.get('error')
    return pending && code ? setupErrorText(code, pending.provider) : ''
  })

  const providerOption = (p: SetupProvider) => {
    const blocked = !providers || (!providers[p].secret_saved && providers.save_problem !== '')
    const hint = !providers ? undefined
      : providers[p].secret_saved ? 'Keys saved on this server.'
      : providers.save_problem ? SAVE_PROBLEM[providers.save_problem]
      : PROVIDER_HINT[p]
    return (
      <RadioOption name="setup-method" value={p} current={method} onChange={setMethod}
        label={PROVIDER_NAME[p]} hint={hint} disabled={blocked} data-testid={`setup-method-${p}`} />
    )
  }

  return (
    <AuthScreen>
      <AuthCard title="Set up OpenLoc" subtitle={`Step ${STEP_NUMBER[step]} of 3`}>
        {loadFailed && <Alert tone="error" className="mb-3">Could not reach the server. Reload the page.</Alert>}

        {step === 'org' && (
          <form
            className="space-y-3"
            noValidate
            onSubmit={(e) => {
              e.preventDefault()
              if (!orgName.trim()) return setOrgError('Enter the organization name.')
              setOrgError('')
              setStep('method')
            }}
          >
            <FormField label="Organization name" error={orgError} required>
              <Input autoFocus autoComplete="organization" aria-label="Organization name" placeholder="Acme Translations"
                value={orgName} onChange={(e) => setOrgName(e.target.value)} />
            </FormField>
            {storeTerms && <PapersConsent papers={[storeTerms]} checked={acceptTerms} onChange={setAcceptTerms} />}
            <Button type="submit" className="w-full" disabled={!acceptTerms} disabledReason="Tick the box first.">Next</Button>
          </form>
        )}

        {step === 'method' && (
          <div className="space-y-3">
            <p id="setup-method-label" className="text-sm font-medium">Choose a sign-in method to set up</p>
            <div className="space-y-2" role="radiogroup" aria-labelledby="setup-method-label">
              {providerOption('google')}
              {providerOption('microsoft')}
              <RadioOption name="setup-method" value="password" current={method} onChange={setMethod}
                label="Email and password" data-testid="setup-method-password" />
            </div>
            <div className="flex gap-2">
              <Button type="button" variant="outline" onClick={() => setStep('org')}>Back</Button>
              <Button type="button" className="flex-1" onClick={() => { setReturnError(''); setStep('owner') }}>Next</Button>
            </div>
          </div>
        )}

        {step === 'owner' && method === 'password' && (
          <SetupPasswordStep orgName={orgName.trim()} acceptStoreTerms={acceptTerms} onBack={() => setStep('method')} onSetupDone={onSetupDone} />
        )}
        {step === 'owner' && method !== 'password' && providers && (
          <SetupProviderStep key={`${method}:${returnError}`} orgName={orgName.trim()} acceptStoreTerms={acceptTerms} provider={method} providers={providers}
            initialError={returnError} onBack={() => setStep('method')} onSetupDone={onSetupDone} />
        )}
      </AuthCard>
    </AuthScreen>
  )
}
