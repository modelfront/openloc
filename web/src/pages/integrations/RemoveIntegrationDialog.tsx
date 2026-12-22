import { useState } from 'react'
import { deleteExtension, installStoreApp } from '@/api'
import { removeConsequence } from '@/lib/cms-connectors'
import type { IntegrationRow } from '@/lib/integrations'
import { queryKeys } from '@/lib/query-keys'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import ConfirmDialog from '@/components/ConfirmDialog'

// Adding or removing an integration changes the list, the store's view of
// it, and what its repos or keys can do.
export const INTEGRATION_CHANGE_INVALIDATES = [
  queryKeys.integrations.connectors, queryKeys.integrations.connections, queryKeys.aiVendors.all, queryKeys.appStore.catalog,
] as const

/**
 * Adds a Store integration, or updates an added one to the
 * store's version (owner/admin). The list's Add and the integration's own
 * page share it; `update` says which of the two a failure is named after.
 */
export function useAddIntegration({ update = false }: { update?: boolean } = {}) {
  const install = useMutationWithToast({
    mutationFn: (row: IntegrationRow) => installStoreApp(row.id),
    successMessage: (_: unknown, row: IntegrationRow) => `${row.name} ${row.added ? 'updated' : 'added'}`,
    errorMessage: update ? 'Update failed' : 'Add failed',
    invalidateKeys: INTEGRATION_CHANGE_INVALIDATES,
  })
  return {
    isPending: install.isPending,
    variables: install.variables,
    mutate: (row: IntegrationRow) => install.mutate(row),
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
