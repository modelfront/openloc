import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import {
  createAIConnection, updateAIConnection,
  type AIConnection, type AIConnectionInput, type AIKeyPurpose, type AIProviderId, type AIVendorStatus,
} from '../../api'
import { aiKeyChangeKeys, queryKeys } from '../../lib/query-keys'
import { useMutationWithToast } from '../../hooks/use-mutation-with-toast'
import { allowsCustomEndpoint, endpointChoices, requiresEndpoint, usesDeployments, vendorSetting } from './vendor-catalog'
import { ConnectionDeployments } from './ConnectionDeployments'
import { ConnectionKeys } from './ConnectionKeys'
import { ConnectionForm } from './ConnectionForm'
import { CustomProviderDetails } from './CustomProvider'

/**
 * One provider's keys and endpoint, on its Integrations page: the keys of
 * one purpose (the engines' or the assistant's), then an Azure resource's
 * deployments, and last the endpoint, under its own heading. Endpoints are shared by
 * both purposes, so the engine and Assistant panels of a provider edit the
 * same endpoint. `canWrite` (owner/admin) edits; without it the panel is
 * read-only.
 */
export function ProviderKeysPanel({ provider, purpose, vendor, installed, canWrite }: {
  provider: AIProviderId
  purpose: AIKeyPurpose
  /** The provider's status, when it has a vendor row yet. */
  vendor?: AIVendorStatus
  /** Added extension providers, for an extension's Replace. */
  installed: ReadonlySet<string>
  canWrite: boolean
}) {
  const connections = vendor?.connections ?? []
  const tokens = (vendor?.tokens ?? []).filter(t => t.purpose === purpose)
  const extension = vendor?.extension
  return (
    <div className="space-y-3 rounded-lg border border-border bg-muted p-3"
      data-testid="ai-connection-panel">
      {extension && (
        <CustomProviderDetails vendor={{ ...vendor, extension }} installed={installed} canWrite={canWrite} />
      )}
      {/* One block per endpoint: a provider usually has one; an organization
          may hold several Azure resources. With none yet, the first key
          creates it. */}
      {(connections.length ? connections : [undefined]).map(c => (
        <EndpointKeys
          key={c?.id ?? 'new'}
          provider={provider}
          purpose={purpose}
          vendor={vendor}
          connection={c}
          entries={c ? tokens.filter(t => t.connection_id === c.id).map(token => ({ provider, token })) : []}
          canWrite={canWrite}
        />
      ))}
    </div>
  )
}

function EndpointKeys({ provider, purpose, vendor, connection, entries, canWrite }: {
  provider: AIProviderId
  purpose: AIKeyPurpose
  vendor?: AIVendorStatus
  connection?: AIConnection
  entries: Parameters<typeof ConnectionKeys>[0]['entries']
  canWrite: boolean
}) {
  const queryClient = useQueryClient()
  // The id minted for this block before the provider list caught up, so a
  // second key does not create a second empty connection.
  const [createdId, setCreatedId] = useState<number | null>(null)
  const createMut = useMutationWithToast({
    mutationFn: (input: AIConnectionInput) => createAIConnection(provider, input),
    successMessage: 'Endpoint saved', errorMessage: 'Save failed',
    invalidateKeys: [queryKeys.aiVendors.all],
    onSuccess: created => setCreatedId(created.id),
  })
  const updateMut = useMutationWithToast({
    mutationFn: ({ id, input }: { id: number; input: AIConnectionInput }) => updateAIConnection(provider, id, input),
    successMessage: 'Endpoint saved', errorMessage: 'Save failed',
    invalidateKeys: [...aiKeyChangeKeys],
  })
  // The connection is plumbing a key hangs off: the first key creates it.
  const ensureConnectionId = async (): Promise<number> => {
    if (connection) return connection.id
    if (createdId !== null) return createdId
    const created = await createAIConnection(provider, {})
    setCreatedId(created.id)
    await queryClient.invalidateQueries({ queryKey: queryKeys.aiVendors.all })
    return created.id
  }
  return (
    <div className="space-y-3">
      <ConnectionKeys
        provider={provider}
        purpose={purpose}
        keyLabel={vendorSetting(vendor, 'token')?.label}
        licenseKeyLabel={vendorSetting(vendor, 'license_key')?.label}
        entries={entries}
        ensureConnectionId={ensureConnectionId}
        readOnly={!canWrite}
        // Azure and Langdock have no default endpoint: a key has nothing to
        // authenticate against until the endpoint is saved.
        addDisabledReason={requiresEndpoint(provider) && !connection && createdId === null
          ? (endpointChoices(provider) ? 'Save the region below first.' : 'Save the endpoint below first.')
          : undefined}
      />
      {usesDeployments(provider) && (
        <ConnectionDeployments provider={provider} connection={connection} readOnly={!canWrite} />
      )}
      {/* Last, under its own heading: most providers never need it. */}
      {canWrite && allowsCustomEndpoint(vendor) && (
        <div className="space-y-2 border-t border-border pt-3" data-testid="ai-connection-endpoint">
          <span className="text-xs font-medium uppercase tracking-wide text-muted-foreground">{endpointChoices(provider) ? 'Region' : 'Endpoint'}</span>
          <ConnectionForm
            provider={provider}
            vendor={vendor}
            initial={connection}
            onSubmit={input => (connection ? updateMut.mutate({ id: connection.id, input }) : createMut.mutate(input))}
            isPending={createMut.isPending || updateMut.isPending}
          />
        </div>
      )}
    </div>
  )
}
