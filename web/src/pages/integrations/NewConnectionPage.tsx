import { useState } from 'react'
import { useLocation, useNavigate, useSearchParams } from 'react-router-dom'
import { createConnection, startSignIn, type ConnectionInput } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { PageContainer } from '@/components/layout/PageContainer'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { ConnectionForm } from './ConnectionForm'
import type { ConnectionFormValues } from './connection-form'
import { instanceNoun } from '@/lib/cms-connectors'
import { Breadcrumbs } from '@/components/layout/Breadcrumbs'
import { usePageTitle } from '@/hooks/usePageTitle'
import { integrationPath } from './IntegrationList'
import { instancePath } from './InstancesSection'
import { clearSignInDraft, readSignInDraft, resumesSignIn, saveSignInDraft } from './sign-in-draft'
import { useCanWriteIntegrations, useConnectors } from './useIntegrations'

/** `/integrations/connections/new?ext=<connector id>`: owner/admin only. */
export default function NewConnectionPage() {
  const [params] = useSearchParams()
  const extId = params.get('ext') ?? ''
  const navigate = useNavigate()
  const { state } = useLocation()
  const canWrite = useCanWriteIntegrations()
  const connectors = useConnectors()
  const create = useMutationWithToast({
    mutationFn: (input: ConnectionInput) => createConnection(input),
    successMessage: c => `${c.name} created`,
    // The form shows the refusal under the field it names.
    errorToast: false,
    invalidateKeys: [queryKeys.integrations.connections],
    onSuccess: c => {
      clearSignInDraft()
      navigate(instancePath(c.id))
    },
  })
  const signIn = useMutationWithToast({
    mutationFn: ({ login, input }: { login: string; input: ConnectionInput; values: ConnectionFormValues }) =>
      startSignIn({ ext_id: extId, login, draft: input }),
    // The browser leaves for the content system; the form shows a refusal.
    successMessage: '',
    errorToast: false,
    onSuccess: ({ url }, { login, values }) => {
      saveSignInDraft({ from: `/integrations/connections/new?ext=${encodeURIComponent(extId)}`, extId, form: { login, values } })
      window.location.assign(url)
    },
  })

  const [draft] = useState(() => {
    const d = resumesSignIn(state) ? readSignInDraft() : null
    return d?.extId === extId ? d.form : undefined
  })

  const connector = connectors.data?.find(c => c.id === extId && c.capabilities.includes('cms_connector'))
  const [noun] = instanceNoun(extId)
  const title = `New ${noun}`
  usePageTitle(title)
  const body = connectors.isLoading || canWrite === undefined ? <LoadingPlaceholder />
    : connectors.error ? <LoadFailed what="connectors" error={connectors.error} onRetry={() => connectors.refetch()} />
    : !connector ? <EmptyState message="This integration is not added." />
    : !canWrite ? <EmptyState message={`Only an owner or admin can add a ${noun}.`} />
    : (
      <ConnectionForm
        connector={connector}
        readOnly={false}
        submit={create.mutateAsync}
        draft={draft}
        signIn={(login, input, values) => signIn.mutateAsync({ login, input, values })}
      />
    )

  return (
    <PageContainer>
      <Breadcrumbs
        items={[
          { label: 'Integrations', to: '/integrations' },
          ...(connector ? [{ label: connector.name, to: integrationPath(connector.id) }] : []),
          { label: title },
        ]}
      />
      {body}
    </PageContainer>
  )
}
