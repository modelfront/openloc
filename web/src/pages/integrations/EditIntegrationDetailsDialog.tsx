import { updateExtensionDetails } from '@/api'
import { integrationIconURL } from '@/components/ai/ProviderIcon'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'
import { serverFieldError } from '@/lib/server-field-error'
import type { IntegrationRow } from '@/lib/integrations'
import { IntegrationDetailsForm } from './IntegrationDetailsForm'

// The name shows in the integration lists, the AI providers and the MT
// engine types.
const DETAILS_INVALIDATE = [
  queryKeys.integrations.connectors, queryKeys.aiVendors.all, queryKeys.appStore.catalog, queryKeys.mtEngines.all,
] as const

/**
 * Edit details (owner/admin), on an integration uploaded by hand: its name,
 * description and logo, with no new zip. One from the Store has the
 * Store's, so the page offers this only where `row.editable`.
 */
export function EditIntegrationDetailsDialog({ row, onClose }: { row: IntegrationRow | null; onClose: () => void }) {
  const save = useMutationWithToast({
    mutationFn: (v: { name: string; description: string; icon: File | null }) =>
      updateExtensionDetails(row!.extId!, v),
    successMessage: ext => `${ext.name} saved`,
    errorToast: false,
    invalidateKeys: DETAILS_INVALIDATE,
    onSuccess: onClose,
  })
  return (
    <Dialog open={!!row} onOpenChange={o => { if (!o) { save.reset(); onClose() } }} keepOpen={save.isPending}>
      {row && (
        <DialogContent data-testid="integration-details-dialog">
          <DialogHeader>
            <DialogTitle>Edit details</DialogTitle>
          </DialogHeader>
          <IntegrationDetailsForm
            initial={{ name: row.name, description: row.description ?? '' }}
            iconSrc={integrationIconURL(row.id, true, row.updatedAt)}
            nameRequired
            requireChange
            submitLabel="Save"
            pending={save.isPending}
            error={serverFieldError(save.error)}
            onSubmit={v => save.mutate(v)}
            onCancel={() => { save.reset(); onClose() }}
            testId="integration-details"
          />
        </DialogContent>
      )}
    </Dialog>
  )
}
