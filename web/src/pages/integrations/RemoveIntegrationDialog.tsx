import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { deleteExtension, getStoreTermsStatus, installStoreApp, storeTermsPending } from '@/api'
import { removeConsequence } from '@/lib/cms-connectors'
import type { IntegrationRow } from '@/lib/integrations'
import { queryKeys } from '@/lib/query-keys'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import ConfirmDialog from '@/components/ConfirmDialog'
import { StoreTermsDialog } from '@/components/store-terms/StoreTermsDialog'

// Adding or removing an integration changes the list, the store's view of
// it, and what its repos or keys can do.
export const INTEGRATION_CHANGE_INVALIDATES = [
  queryKeys.integrations.connectors, queryKeys.integrations.connections, queryKeys.aiVendors.all, queryKeys.appStore.catalog,
] as const

/**
 * Adds a Store integration, or updates an added one to the
 * store's version (owner/admin). The list's Add and the integration's own
 * page share it; `update` says which of the two a failure is named after.
 * While the organization has not accepted the Store Terms, `mutate` first
 * opens `termsDialog`, which the caller renders, and installs with the yes.
 */
export function useAddIntegration({ update = false }: { update?: boolean } = {}) {
  const { data: storeTerms } = useQuery({ queryKey: queryKeys.storeTerms, queryFn: getStoreTermsStatus })
  const [asking, setAsking] = useState<IntegrationRow | null>(null)
  const install = useMutationWithToast({
    mutationFn: ({ row, accept }: { row: IntegrationRow; accept: boolean }) => accept ? installStoreApp(row.id, true) : installStoreApp(row.id),
    successMessage: (_: unknown, { row }: { row: IntegrationRow }) => `${row.name} ${row.added ? 'updated' : 'added'}`,
    errorMessage: update ? 'Update failed' : 'Add failed',
    invalidateKeys: [...INTEGRATION_CHANGE_INVALIDATES, queryKeys.storeTerms],
    onSuccess: () => setAsking(null),
  })
  const pendingTerms = storeTermsPending(storeTerms) ? storeTerms.markdown : undefined
  return {
    isPending: install.isPending,
    variables: install.variables?.row,
    mutate: (row: IntegrationRow) => pendingTerms ? setAsking(row) : install.mutate({ row, accept: false }),
    termsDialog: (
      <StoreTermsDialog open={!!asking && !!pendingTerms} markdown={pendingTerms ?? ''} actionLabel="Accept and add"
        pending={install.isPending} onCancel={() => setAsking(null)}
        onAccept={() => { if (asking) install.mutate({ row: asking, accept: true }) }} />
    ),
  }
}

/**
 * Confirms removing an added integration, saying what it does: a provider's
 * keys are deleted, a connector's repos or sources stop. The list and the
 * integration's own page share it; `row` null keeps it closed. The text is
 * of the last integration asked about, so it stays while the dialog closes.
 */
export function RemoveIntegrationDialog({ row, instances, onClose, onRemoved }: {
  row: IntegrationRow | null
  /** How many repos or sources the integration has. */
  instances: number
  onClose: () => void
  onRemoved?: () => void
}) {
  const [shown, setShown] = useState(row)
  const [shownInstances, setShownInstances] = useState(instances)
  if (row && (row !== shown || instances !== shownInstances)) {
    setShown(row)
    setShownInstances(instances)
  }
  const remove = useMutationWithToast({
    mutationFn: (r: IntegrationRow) => deleteExtension(r.extId ?? r.id),
    successMessage: (_: void, r: IntegrationRow) => `${r.name} removed`,
    errorMessage: 'Remove failed',
    invalidateKeys: INTEGRATION_CHANGE_INVALIDATES,
    onSuccess: () => { onClose(); onRemoved?.() },
  })
  return (
    <ConfirmDialog
      open={row !== null}
      onOpenChange={open => { if (!open) onClose() }}
      title={`Remove ${shown?.name ?? ''}?`}
      description={shown ? removeConsequence(shown.id, shownInstances, !shown.connector) : ''}
      actionLabel="Remove"
      onConfirm={() => { if (row) remove.mutate(row) }}
      testId="integration-remove-confirm"
    />
  )
}
