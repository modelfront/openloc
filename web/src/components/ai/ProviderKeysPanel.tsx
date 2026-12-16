import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  createAIConnection, updateAIConnection, listAIKeyUsage,
  type AIConnection, type AIConnectionInput, type AIKeyPurpose, type AIProviderId, type AIVendorStatus,
} from '../../api'
import { aiKeyChangeKeys, queryKeys } from '../../lib/query-keys'
import { useMutationWithToast } from '../../hooks/use-mutation-with-toast'
import { allowsCustomEndpoint, endpointChoices, requiresEndpoint, usesDeployments, vendorSetting } from './vendor-catalog'
import { ConnectionDeployments } from './ConnectionDeployments'
import { ConnectionKeys } from './ConnectionKeys'
import { ConnectionForm } from './ConnectionForm'
import { CustomProviderDetails } from './CustomProvider'
import { KeyUsageSection } from './KeyUsageSection'
import { drawAttention } from '@/lib/attention'

/**
 * One provider's keys and endpoint, on its Integrations page: the keys of
 * one purpose (the engines' or the assistant's), then an Azure resource's
 * deployments, and last the endpoint, under its own heading. Endpoints are shared by
 * both purposes, so the engine and Assistant panels of a provider edit the
 * same endpoint. `canWrite` (owner/admin) edits; without it the panel is
 * read-only. After that box, owners and admins see one key's Usage: the first
 * key's, or the one picked in its heading or by a row's chart button.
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
  const [usageKeyId, setUsageKeyId] = useState<number | null>(null)
  // Lists only language model keys, so a key it leaves out has no usage.
  const { data: keyUsage } = useQuery({
    queryKey: queryKeys.aiVendors.keyUsage, queryFn: listAIKeyUsage, enabled: canWrite,
  })
  const withUsage = tokens.filter(t => keyUsage?.some(u => u.token_id === t.id))
  const usageToken = withUsage.find(t => t.id === usageKeyId) ?? withUsage[0]
  const showUsage = (id: number) => {
    setUsageKeyId(id)
    // By selector: a newly picked key's section mounts after this click.
    drawAttention({ target: `[data-key-usage="${id}"]` })
  }
  return (
    <div className="space-y-4">
      <div className="space-y-3 rounded-lg border border-border bg-muted p-3"
        data-testid="ai-connection-panel">
        {extension && (
          <CustomProviderDetails vendor={{ ...vendor, extension }} installed={installed} canWrite={canWrite} />
        )}
        {/* One block per endpoint: a provider usually has one; an organization
            may hold several Azure resources. With none yet, the first key
            creates it. */}
        {(connections.length ? connections : [undefined]).map((c, i) => (
          <EndpointKeys
            // The first block keeps its key when its connection is created:
            // the form that created it is open, and shows how the save went.
            key={i === 0 ? `${provider}:${purpose}` : c?.id}
            provider={provider}
            purpose={purpose}
            vendor={vendor}
            connection={c}
            entries={c ? tokens.filter(t => t.connection_id === c.id).map(token => ({ provider, token })) : []}
            canWrite={canWrite}
            onShowUsage={showUsage}
          />
        ))}
      </div>
      {usageToken && (
        <KeyUsageSection key={usageToken.id} provider={provider} token={usageToken} keys={withUsage} onKeyChange={setUsageKeyId} />
      )}
    </div>
  )
}

function EndpointKeys({ provider, purpose, vendor, connection, entries, canWrite, onShowUsage }: {
  provider: AIProviderId
  purpose: AIKeyPurpose
  vendor?: AIVendorStatus
  connection?: AIConnection
  entries: Parameters<typeof ConnectionKeys>[0]['entries']
  canWrite: boolean
  onShowUsage: (tokenId: number) => void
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
        // An Azure key reaches only its connection's deployments.
        models={usesDeployments(provider) ? connection?.models : vendor?.models}
        ensureConnectionId={ensureConnectionId}
        readOnly={!canWrite}
        onShowUsage={onShowUsage}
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
