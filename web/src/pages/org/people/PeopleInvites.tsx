import { useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Send } from 'lucide-react'
import { PagedTable } from '@/components/list'
import { RowAction, RowDeleteAction } from '@/components/list/RowAction'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { TooltipProvider } from '@/components/ui/tooltip'
import { deleteInvite, listAcceptedInvites, listInvites, resendInvite, type Invite, type PeopleGroup } from '@/api'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { usePagedQuery } from '@/hooks/usePagedQuery'
import { queryKeys } from '@/lib/query-keys'
import { formatDate } from '@/lib/datetime-format'
import { InviteRole } from '../InviteRole'
import { usePeopleKeys } from './people-keys'

/**
 * The invitations of one People list, in place of its people: those still
 * pending (Resend, Revoke) or those accepted (paged). The search box of the
 * list (`q`) narrows both. The body of the list's card. Owner/admin.
 */
export function PeopleInvites({ group, status }: { group: PeopleGroup; status: 'pending' | 'accepted' }) {
  const [params] = useSearchParams()
  const keys = usePeopleKeys()
  const q = params.get(keys.q)?.trim() ?? ''
  return status === 'pending'
    ? <PendingInvites group={group} q={q} />
    : <AcceptedInvites group={group} q={q} />
}

function PendingInvites({ group, q }: { group: PeopleGroup; q: string }) {
  const query = useQuery({
    queryKey: queryKeys.invites.pending(group),
    queryFn: () => listInvites({ status: 'pending', group }),
  })
  // One resend at a time: every Resend button waits while one is sending.
  const resendMut = useMutationWithToast({
    mutationFn: (inv: Invite) => resendInvite(inv.id),
    successMessage: (inv: Invite) => `Invite sent again to ${inv.email}`,
    errorMessage: 'Failed to resend invite',
    invalidateKeys: [queryKeys.invites.all],
  })
  const revokeMut = useMutationWithToast({
    mutationFn: (inv: Invite) => deleteInvite(inv.id),
    successMessage: 'Invite revoked',
    errorMessage: 'Failed to revoke invite',
    invalidateKeys: [queryKeys.invites.all],
  })

  if (query.isPending) return <LoadingPlaceholder />
  if (query.isError) {
    return <div className="p-3"><LoadFailed what="pending invites" error={query.error} onRetry={() => void query.refetch()} /></div>
  }
  // The server lists every pending invite of the list at once; the search narrows them here.
  const needle = q.toLowerCase()
  const invites = needle
    ? query.data.filter(inv => inv.email.toLowerCase().includes(needle) || inv.vendor_org_name?.toLowerCase().includes(needle))
    : query.data
  if (invites.length === 0) {
    return (
      <div className="p-3">
        <EmptyState message={q ? 'No pending invites match this search.' : 'No pending invites.'} />
      </div>
    )
  }

  return (
    <TooltipProvider delay={200}>
      <div className="divide-y divide-gray-100 dark:divide-gray-800" data-testid="pending-invites">
        {invites.map(inv => (
          <div key={inv.id} data-testid={`org-invite-row-${inv.id}`} className="flex max-md:flex-wrap items-center justify-between gap-x-4 gap-y-2 px-3 py-3">
            <div className="min-w-0">
              <span className="text-sm font-medium text-gray-900 dark:text-gray-100 break-all">{inv.email}</span>
              <span className="ml-2 inline-flex items-center gap-2"><InviteRole invite={inv} /></span>
            </div>
            <div className="flex items-center gap-2">
              <span className="text-xs text-gray-400">Expires {formatDate(inv.expires_at)}</span>
              <RowAction
                label="Resend invite"
                onClick={() => resendMut.mutate(inv)}
                disabled={resendMut.isPending}
                disabledReason="Wait until the other invite is sent."
                loading={resendMut.isPending && resendMut.variables?.id === inv.id}
                testId={`org-invite-resend-${inv.id}`}
              >
                <Send />
              </RowAction>
              <RowDeleteAction
                label={`Revoke invite to ${inv.email}`}
                tooltip="Revoke invite"
                onClick={() => revokeMut.mutate(inv)}
                testId={`org-invite-revoke-${inv.id}`}
              />
            </div>
          </div>
        ))}
      </div>
    </TooltipProvider>
  )
}

const ACCEPTED_COLUMNS: ColumnDef<Invite>[] = [
  {
    id: 'email',
    header: 'Email',
    cell: ({ row: { original: inv } }) => (
      <span className="block truncate text-sm text-gray-900 dark:text-gray-100">{inv.email}</span>
    ),
  },
  {
    id: 'role',
    header: 'Role',
    size: 260,
    cell: ({ row: { original: inv } }) => <span className="inline-flex items-center gap-2"><InviteRole invite={inv} /></span>,
  },
  {
    id: 'accepted',
    header: 'Accepted',
    size: 110,
    cell: ({ row: { original: inv } }) => (
      <span className="text-xs text-gray-400">{formatDate(inv.accepted_at!)}</span>
    ),
  },
]

/** The invitations people took, newest first, in numbered pages. */
function AcceptedInvites({ group, q }: { group: PeopleGroup; q: string }) {
  const paged = usePagedQuery({
    pageKey: usePeopleKeys().page,
    queryKey: page => queryKeys.invites.accepted(group, q, page),
    queryFn: (offset, limit) => listAcceptedInvites(q, offset, limit, group),
  })
  return (
    <div data-testid="accepted-invites">
      <PagedTable
        paged={paged}
        what="accepted invites"
        emptyMessage={q ? 'No accepted invites match this search.' : 'No invite was accepted yet.'}
        columns={ACCEPTED_COLUMNS}
        rowTestId={inv => `org-invite-accepted-${inv.id}`}
        testId="accepted-pages"
      />
    </div>
  )
}
