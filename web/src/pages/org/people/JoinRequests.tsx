import { useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { UserPlus } from 'lucide-react'
import { NameCell, PagedTable } from '@/components/list'
import { RowAction, RowDeleteAction } from '@/components/list/RowAction'
import { PlatformChip } from '@/components/ui/chip-presets'
import { TooltipProvider } from '@/components/ui/tooltip'
import { dismissJoinRequest, listJoinRequests, type JoinRequest } from '@/api'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { usePagedQuery } from '@/hooks/usePagedQuery'
import { queryKeys } from '@/lib/query-keys'
import { formatDate } from '@/lib/datetime-format'
import { usePeopleKeys } from './people-keys'
import { CustomerInviteDialog } from './CustomerInviteDialog'
import { TeamInviteDialog } from './TeamInviteDialog'

/** How many join requests are open, for the Show filter's count. Owner/admin. */
export function useJoinRequestCount(enabled: boolean): number | undefined {
  const { data } = useQuery({
    queryKey: queryKeys.invites.joinRequestsCount,
    queryFn: () => listJoinRequests('', 0, 1),
    enabled,
  })
  return data?.total ?? (data ? 0 : undefined)
}

function Actions({ req }: { req: JoinRequest }) {
  const dismissMut = useMutationWithToast({
    mutationFn: () => dismissJoinRequest(req.id),
    successMessage: `Request from ${req.email} dismissed`,
    errorMessage: 'Failed to dismiss the request',
    invalidateKeys: [queryKeys.invites.joinRequests],
  })
  const invite = (open: () => void) => (
    <RowAction label={`Invite ${req.email}`} onClick={open} testId={`join-request-invite-${req.id}`}>
      <UserPlus />
    </RowAction>
  )
  return (
    <div className="flex items-center justify-end gap-2">
      {req.kind === 'portal'
        ? <CustomerInviteDialog email={req.email} trigger={invite} />
        : <TeamInviteDialog vendor={false} email={req.email} trigger={invite} />}
      <RowDeleteAction
        label={`Dismiss the request from ${req.email}`}
        tooltip="Dismiss"
        onClick={() => dismissMut.mutate()}
        disabled={dismissMut.isPending}
        testId={`join-request-dismiss-${req.id}`}
      />
    </div>
  )
}

/** The person's name, else their address, and under it the address (when a name is shown) and the day they asked. The Portal chip marks who asked for the portal, not the team. */
function PersonCell({ req }: { req: JoinRequest }) {
  const named = !!req.name && req.name !== req.email
  const asked = `Asked ${formatDate(req.requested_at)}`
  return <NameCell name={named ? req.name : req.email} sub={named ? `${req.email} · ${asked}` : asked} chip={req.kind === 'portal' && <PlatformChip platform="portal" />} />
}

// Two columns, so the actions stay in view on a phone, where a table keeps
// its column widths and scrolls sideways.
const COLUMNS: ColumnDef<JoinRequest>[] = [
  {
    id: 'person',
    header: 'Person',
    cell: ({ row: { original: req } }) => <PersonCell req={req} />,
  },
  {
    id: 'actions',
    header: '',
    size: 96,
    cell: ({ row: { original: req } }) => <Actions req={req} />,
  },
]

/**
 * The people of the org's email domain who asked to join, newest first, in
 * numbered pages, in place of the Team list's people. Invite opens the Add
 * member popup with their address, or Invite customer for a Portal request; once invited, a request leaves the list.
 * Dismiss takes it off without telling them. The list's search (`q`) narrows
 * it on the server. Owner/admin.
 */
export function JoinRequests() {
  const keys = usePeopleKeys()
  const [params] = useSearchParams()
  const q = params.get(keys.q)?.trim() ?? ''
  const paged = usePagedQuery({
    pageKey: keys.page,
    queryKey: page => queryKeys.invites.joinRequestsPage(q, page),
    queryFn: (offset, limit) => listJoinRequests(q, offset, limit),
  })
  return (
    <TooltipProvider delay={200}>
      <div data-testid="join-requests">
        <PagedTable
          paged={paged}
          what="join requests"
          emptyMessage={q ? 'No join requests match this search.' : 'No join requests.'}
          columns={COLUMNS}
          rowTestId={req => `join-request-row-${req.id}`}
          testId="join-requests-pages"
        />
      </div>
    </TooltipProvider>
  )
}
