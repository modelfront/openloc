import { useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { RefreshCw } from 'lucide-react'
import { ApiError, deleteConnection, getConnection, syncConnection } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { usePageTitle } from '@/hooks/usePageTitle'
import { PageContainer } from '@/components/layout/PageContainer'
import { Breadcrumbs } from '@/components/layout/Breadcrumbs'
import { SubNav } from '@/components/layout/SubNav'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { EditableTitle } from '@/components/list/EditableTitle'
import { DeleteButton } from '@/components/ui/delete-button'
import { DropdownMenuItem } from '@/components/ui/dropdown-menu'
import { SplitButton } from '@/components/ui/split-button'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'
import ConfirmDialog from '@/components/ConfirmDialog'
import { ConnectionSettingsTab } from './ConnectionSettingsTab'
import { ConnectionItemsTab } from './ConnectionItemsTab'
import { ConnectionHistoryTab } from './ConnectionHistoryTab'
import { instanceNoun } from '@/lib/cms-connectors'
import { integrationPath } from './IntegrationList'
import { instancePath } from './InstancesSection'
import { useCanWriteIntegrations, useConnectors } from './useIntegrations'

export type ConnectionTab = 'settings' | 'items' | 'history'

/**
 * One repo or source of a content connector: Sync now, with Sync all files
 * again behind its chevron (any manager), and
 * Remove (owner/admin) beside the breadcrumb, then the Settings, Items and History tabs, one route each.
 */
export default function ConnectionPage({ tab }: { tab: ConnectionTab }) {
  const { connectionId } = useParams<{ connectionId: string }>()
  const id = Number(connectionId)
  const navigate = useNavigate()
  const canWrite = !!useCanWriteIntegrations()
  const [confirmRemove, setConfirmRemove] = useState(false)
  const [confirmSyncAll, setConfirmSyncAll] = useState(false)

  const { data: connection, isLoading, error, refetch } = useQuery({
    queryKey: queryKeys.integrations.connection(id),
    queryFn: () => getConnection(id),
  })
  const connectors = useConnectors()
  usePageTitle(connection?.name)

  // The variable is `all`: Sync all files again rather than Sync now.
  const sync = useMutationWithToast({
    mutationFn: (all: boolean) => syncConnection(id, { all }),
    successMessage: 'Sync queued',
    invalidateKeys: [queryKeys.integrations.runs(id), queryKeys.integrations.connection(id)],
  })
  const remove = useMutationWithToast({
    mutationFn: () => deleteConnection(id),
    successMessage: `${connection?.name ?? 'It'} removed`,
    errorMessage: 'Remove failed',
    invalidateKeys: [queryKeys.integrations.connections],
    onSuccess: () => navigate(connection ? integrationPath(connection.ext_id) : '/integrations'),
  })

  if (isLoading) return <PageContainer><LoadingPlaceholder /></PageContainer>
  if (!connection) {
    return (
      <PageContainer>
        {error && !(error instanceof ApiError && error.status === 404)
          ? <LoadFailed what="integration" error={error} onRetry={() => refetch()} />
          : <EmptyState message="Not found." />}
      </PageContainer>
    )
  }

  const connector = connectors.data?.find(c => c.id === connection.ext_id)
  const base = instancePath(id)
  const [noun] = instanceNoun(connection.ext_id)

  return (
    <TooltipProvider delay={200}>
      <PageContainer>
        <Breadcrumbs
          items={[
            { label: 'Integrations', to: '/integrations' },
            { label: connector?.name ?? connection.ext_id, to: integrationPath(connection.ext_id) },
            { label: <EditableTitle name={connection.name} canEdit={false} data-testid="connection-title" /> },
          ]}
          actions={(
            <>
              <SplitButton
                label="Sync now"
                startIcon={<RefreshCw />}
                size="default"
                loading={sync.isPending && !sync.variables}
                menuBusy={sync.isPending && sync.variables}
                onClick={() => sync.mutate(false)}
                disabled={!connection.available}
                disabledReason={connection.available ? undefined : 'Its integration is not added.'}
                menuLabel="More sync actions"
                testId="connection-sync"
                menuTestId="connection-sync-menu"
              >
                <DropdownMenuItem
                  description="Takes in every file, also the ones synced before."
                  onClick={() => setConfirmSyncAll(true)}
                  data-testid="connection-sync-all"
                >
                  Sync all files again
                </DropdownMenuItem>
              </SplitButton>
              {canWrite && (
                <Tooltip>
                  <TooltipTrigger render={(
                    <DeleteButton aria-label={`Remove ${connection.name}`} onClick={() => setConfirmRemove(true)} data-testid="connection-remove" />
                  )} />
                  <TooltipContent>Remove {noun}</TooltipContent>
                </Tooltip>
              )}
            </>
          )}
        />
        <SubNav
          className="mb-4"
          items={[
            { to: base, label: 'Settings', end: true },
            { to: `${base}/items`, label: 'Items' },
            { to: `${base}/history`, label: 'History' },
          ]}
        />
        {tab === 'settings' && <ConnectionSettingsTab connection={connection} connector={connector} canWrite={canWrite} />}
        {tab === 'items' && <ConnectionItemsTab connectionId={id} />}
        {tab === 'history' && <ConnectionHistoryTab connectionId={id} connectorId={connection.ext_id} />}
        <ConfirmDialog
          open={confirmRemove}
          onOpenChange={setConfirmRemove}
          title={`Remove ${connection.name}?`}
          description="Syncs and deliveries stop. Its history is kept."
          actionLabel="Remove"
          onConfirm={() => remove.mutate()}
          testId="connection-remove-confirm"
        />
        <ConfirmDialog
          open={confirmSyncAll}
          onOpenChange={setConfirmSyncAll}
          title="Sync all files again?"
          description={`The sync takes in every file of this ${noun}, also the files taken in before. Each sync creates a new project with up to 500 files, so a larger ${noun} comes in over several syncs.`}
          actionLabel="Sync all files"
          variant="default"
          onConfirm={() => sync.mutate(true)}
          testId="connection-sync-all-confirm"
        />
      </PageContainer>
    </TooltipProvider>
  )
}
