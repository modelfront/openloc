// The Connections section of MCP settings: OAuth grants the CALLER has
// approved — Claude, ChatGPT, or any MCP client that went through
// /oauth/authorize. Disconnecting revokes the whole token family server-side,
// killing the AI tool's access immediately (not at token expiry).
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { listOAuthConnections, revokeOAuthConnection } from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { useMutationWithToast } from '../../hooks/use-mutation-with-toast'
import { useRefreshOnFocus } from '../../hooks/useRefreshOnFocus'
import type { Table } from '@tanstack/react-table'
import { DataTable, tableMeta, type ColumnDef } from '@/components/ui/data-table'
import { RowDeleteAction } from '@/components/list/RowAction'
import { listTableClass } from '@/components/list/list-row'
import type { OAuthConnection } from '../../api'
import { EmptyState } from '@/components/layout/EmptyState'
import { ProviderIcon } from './ProviderIcon'
import ConfirmDialog from '@/components/ConfirmDialog'
import { SlimCollapsibleSection } from '@/components/layout/SlimCollapsibleSection'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { isPortalHost } from '@/lib/portal-host'
import { AccessChip, ListDate } from './list-cells'

export function ConnectedAppsList() {
  const { data: connections, isLoading, isError, error, refetch } = useQuery({
    queryKey: queryKeys.oauthConnections.list,
    queryFn: listOAuthConnections,
  })
  // An AI tool connects in another window: ask again when the person is back.
  useRefreshOnFocus(() => void refetch())
  // The grant pending disconnect confirmation (themed dialog, not
  // native window.confirm).
  const [pending, setPending] = useState<{ familyID: string; name: string } | null>(null)
  const revokeMut = useMutationWithToast({
    mutationFn: (familyID: string) => revokeOAuthConnection(familyID),
    successMessage: 'AI tool disconnected',
    errorMessage: 'Failed to disconnect AI tool',
    invalidateKeys: [queryKeys.oauthConnections.list, queryKeys.getStarted],
  })

  const meta: ConnectionTableMeta = {
    onDisconnect: c => setPending({ familyID: c.family_id, name: c.client_name }),
  }

  return (
    <SlimCollapsibleSection defaultOpen title="Connections" data-testid="connected-apps">
      {/* The section's body bleeds 12px past the column, as its header's
          hover band does; `px-3` brings it back in line with the title. */}
      <div className="px-3">
        {isLoading ? (
          <LoadingPlaceholder size="sm" />
        ) : isError && !connections ? (
          <LoadFailed what="connected AI tools" error={error} onRetry={() => refetch()} />
        ) : !connections?.length ? (
          <div data-testid="connected-apps-empty">
            <EmptyState message={isPortalHost()
              ? 'No AI tools connected by sign-in. The access keys you gave to AI tools are on the API page.'
              : 'No AI tools connected yet. Once you approve an AI tool in OpenLoc, it appears here.'} />
          </div>
        ) : (
          <div className={listTableClass}>
            <DataTable columns={CONNECTION_COLUMNS} data={connections} meta={meta}
              rowTestId={() => 'connected-app-row'} />
          </div>
        )}
      </div>

      <ConfirmDialog
        open={pending !== null}
        onOpenChange={open => { if (!open) setPending(null) }}
        title={`Disconnect ${pending?.name ?? 'this AI tool'}?`}
        description="Its access to this organization stops immediately. You can reconnect from the AI tool at any time."
        actionLabel="Disconnect"
        variant="destructive"
        onConfirm={() => {
          if (pending) revokeMut.mutate(pending.familyID)
          setPending(null)
        }}
      />
    </SlimCollapsibleSection>
  )
}

interface ConnectionTableMeta extends Record<string, unknown> {
  onDisconnect: (c: OAuthConnection) => void
}

const metaOf = (table: Table<OAuthConnection>) => tableMeta<ConnectionTableMeta, OAuthConnection>(table)

const CONNECTION_COLUMNS: ColumnDef<OAuthConnection>[] = [
  {
    id: 'name',
    header: 'Name',
    cell: ({ row: { original: c } }) => (
      <div className="flex min-w-0 items-center gap-3">
        <ProviderIcon provider={aiToolIcon(c.client_name)} className="size-8 shrink-0 rounded-md text-xs" />
        <span className="truncate font-medium">{c.client_name}</span>
      </div>
    ),
  },
  { id: 'connected', header: 'Connected', size: 130, cell: ({ row: { original: c } }) => <ListDate value={c.created_at} /> },
  { id: 'access', header: 'Access', size: 150, cell: ({ row: { original: c } }) => <AccessChip write={c.scope === 'write'} /> },
  { id: 'last_used', header: 'Last used', size: 130, cell: ({ row: { original: c } }) => <ListDate value={c.last_used_at} /> },
  {
    id: 'actions',
    header: '',
    size: 56,
    cell: ({ row: { original: c }, table }) => (
      <div className="flex justify-end">
        <RowDeleteAction label={`Disconnect ${c.client_name}`} tooltip="Disconnect"
          testId={`disconnect-app-${c.family_id}`} onClick={() => metaOf(table).onDisconnect(c)} />
      </div>
    ),
  },
]

// The badge for a connected AI tool, from the name it registered with: the
// tools with a tile on MCP settings get the same badge there and here; any
// other gets the MCP mark. The AI tool picks its own name, so the name itself
// is never a `ProviderIcon` id: "Google" would show the MT provider's mark,
// and "ext:…" would fetch an extension's icon.
export function aiToolIcon(clientName: string): string {
  const name = clientName.toLowerCase()
  if (name.includes('claude')) return 'claude'
  if (name.includes('chatgpt') || name.includes('openai')) return 'openai'
  if (name.includes('copilot')) return 'copilot'
  return 'mcp'
}
