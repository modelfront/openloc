import { useEffect, useRef, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { finishSignIn } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { usePageTitle } from '@/hooks/usePageTitle'
import { Breadcrumbs } from '@/components/layout/Breadcrumbs'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { PageContainer } from '@/components/layout/PageContainer'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { instancePath } from './InstancesSection'
import { clearSignInDraft, readSignInDraft, RESUME_SIGN_IN } from './sign-in-draft'

/** Why the content system sent the browser back without a code. */
function returnedError(error: string | null): string {
  if (error === 'access_denied') return 'Access was not allowed.'
  return 'The sign-in did not finish.'
}

/**
 * `/integrations/sign-in`: where the content system sends the browser back.
 * It finishes the sign-in once and opens the connection; otherwise it says
 * why and leads back to the form, still filled in.
 */
export default function ConnectorSignInPage() {
  const [params] = useSearchParams()
  const navigate = useNavigate()
  const state = params.get('state')
  const code = params.get('code')
  const [from] = useState(() => readSignInDraft()?.from ?? '/integrations')
  usePageTitle('Sign in')

  const finish = useMutationWithToast({
    mutationFn: finishSignIn,
    successMessage: c => `${c.name} connected`,
    errorToast: false,
    invalidateKeys: [queryKeys.integrations.connections],
    onSuccess: c => {
      clearSignInDraft()
      navigate(instancePath(c.id), { replace: true })
    },
  })
  // The code works once, and an effect may run twice: the mutation then loses
  // its observer, so the refusal is kept here.
  const sent = useRef(false)
  const [refusal, setRefusal] = useState<string>()
  const { mutateAsync } = finish
  useEffect(() => {
    if (sent.current || !state || !code) return
    sent.current = true
    mutateAsync({ state, code }).catch((err: Error) => setRefusal(err.message))
  }, [mutateAsync, state, code])

  const error = !state || !code ? returnedError(params.get('error')) : refusal
  return (
    <PageContainer>
      <Breadcrumbs items={[{ label: 'Integrations', to: '/integrations' }, { label: 'Sign in' }]} />
      {error ? (
        <div className="space-y-4">
          <Alert tone="error" title="Not connected." data-testid="connector-sign-in-error">{error}</Alert>
          <Button onClick={() => navigate(from, { replace: true, state: RESUME_SIGN_IN })} data-testid="connector-sign-in-back">Try again</Button>
        </div>
      ) : <LoadingPlaceholder />}
    </PageContainer>
  )
}
