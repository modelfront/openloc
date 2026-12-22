import { useMemo, type ReactNode } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { Users } from 'lucide-react'
import { SettingsCard } from '@/components/layout/SettingsCard'
import type { ColumnDef } from '@tanstack/react-table'
import { NameCell, PagedTable } from '@/components/list'
import { Chip, type ChipColor } from '@/components/ui/chip'
import { TruncatedText } from '@/components/ui/truncated-text'
import { listMembersPage, type LimitValue, type MemberFilters, type MemberPageItem } from '../../api'
import { MemberStateChip, VendorStatusChip } from '@/components/ui/chip-presets'
import { queryKeys } from '../../lib/query-keys'
import { count, matchCount } from '../../lib/plural'
import { isAdminOnly, roleLabel } from '../../lib/roles'
import { rowsFromPairs, PairRowChip } from '../../components/userpair/LanguagePairsEditor'
import { orgTeamMemberPath } from './org-paths'
import { PeopleInvites } from './people/PeopleInvites'
import { usePeopleNav } from './people/people-nav'
import { PEOPLE_STATUS_KEY, parsePeopleStatus } from './people/PeopleStatusFilter'
import { TextLink } from '@/components/ui/text-link'
import { useUrlParamSetters } from '../../hooks/useUrlParamSetters'
import { JoinRequests, useJoinRequestCount } from './people/JoinRequests'
import { MembersFilterBar, parseMemberFilters, MEMBER_PAGE_KEY } from './MembersFilterBar'
import { usePagedQuery } from '../../hooks/usePagedQuery'
import { formatDate } from '@/lib/datetime-format'

// Owner is yellow because it's the role you should notice before changing
// anything; admin blue; the rest neutral. Labels live in lib/roles,
// so only the colour assignment is local.
export const ROLE_COLORS: Record<string, ChipColor> = {
  owner: 'yellow',
  admin: 'blue',
}

/** One line of a member's limits: the steps or domains, or Any when there is no list. */
function LimitLine({ label, values, any, testId }: { label: string; values: LimitValue[]; any: string; testId: string }) {
  return (
    <span className="flex min-w-0 gap-1 text-xs" data-testid={testId}>
      <span className="shrink-0 text-gray-400">{label}:</span>
      {values.length === 0
        ? <span className="text-gray-400">{any}</span>
        : <TruncatedText className="min-w-0 text-gray-700 dark:text-gray-300">{values.map(v => v.name).join(', ')}</TruncatedText>}
    </span>
  )
}

// The member table. A row opens the member's page; the name is also a button,
// so Tab + Enter opens it (the click reaches the row).
const memberColumns = (vendor: boolean): ColumnDef<MemberPageItem>[] => [
  {
    id: 'member',
    header: 'Member',
    cell: ({ row: { original: m } }) => (
      // eslint-disable-next-line no-restricted-syntax -- a row target: keyboard focus for opening the row, styled as plain text
      <button type="button" aria-label={`Open ${m.name}`} className="block min-w-0 max-w-full text-left">
        <NameCell name={m.name} sub={m.email} />
      </button>
    ),
  },
  {
    id: 'languages',
    header: 'Languages',
    size: 180,
    cell: ({ row: { original: m } }) => !isAdminOnly(m.roles, vendor) && m.language_pairs.length > 0 ? (
      <div className="flex flex-wrap gap-1" data-testid={`pairs-display-${m.id}`}>
        {/* One chip per row (grouped by source), matching the editor. */}
        {rowsFromPairs(m.language_pairs).map((row, i) => <PairRowChip key={i} row={row} />)}
      </div>
    ) : (
      <span className="text-xs text-gray-400" data-testid={`pairs-none-${m.id}`}>—</span>
    ),
  },
  {
    id: 'limits',
    header: 'Steps and domains',
    size: 200,
    // An owner or admin of a client org takes no tasks: nothing limits them.
    cell: ({ row: { original: m } }) => isAdminOnly(m.roles, vendor) ? (
      <span className="text-xs text-gray-400" data-testid={`member-limits-none-${m.id}`}>—</span>
    ) : (
      <div className="min-w-0 space-y-0.5">
        <LimitLine label="Steps" values={m.limits.steps} any="Any step" testId={`member-steps-${m.id}`} />
        <LimitLine label="Domains" values={m.limits.domains} any="Any domain" testId={`member-domains-${m.id}`} />
      </div>
    ),
  },
  {
    id: 'role',
    header: 'Roles',
    size: 170,
    cell: ({ row: { original: m } }) => (
      <div className="flex flex-wrap items-center gap-1.5">
        {/* The main role first, then the extra ones. */}
        {m.roles.map((r, i) => (
          <Chip key={r} color={ROLE_COLORS[r] ?? 'grey'} data-testid={i === 0 ? `member-role-${m.id}` : `member-extra-role-${m.id}`}>{roleLabel(r)}</Chip>
        ))}
        {/* The member's page changes their access and status. */}
        {m.disabled_at && <MemberStateChip reason={m.disabled_reason} />}
        {/* A vendor org's member who is not simply Active. */}
        {!m.disabled_at && (m.status.status === 'testing' || m.status.status === 'on_hold') && <VendorStatusChip status={m.status.status} />}
      </div>
    ),
  },
  {
    id: 'joined',
    header: 'Joined',
    size: 100,
    cell: ({ row: { original: m } }) => (
      <span className="text-xs text-gray-400">{formatDate(m.created_at)}</span>
    ),
  },
]

/** The Team list: members who are not customers. */
const TEAM = { group: 'team' } as const

/** "59 members" in a People card's header, and how many the filters leave. */
export function MembersSummary({ group = TEAM, noun = 'member', testId = 'members-total', filteredTotal }: {
  group?: MemberFilters
  noun?: string
  testId?: string
  filteredTotal?: number
}) {
  // Everyone in the group, filtered or not: one row, read for its total.
  const { data } = useQuery({
    queryKey: queryKeys.members.count(group),
    queryFn: () => listMembersPage(group, 0, 1),
  })
  const all = data?.total
  if (all == null) return null
  return (
    <>
      <span data-testid={testId}>{count(all, noun)}</span>
      {filteredTotal != null && filteredTotal !== all && ` · ${matchCount(filteredTotal)} the filters`}
    </>
  )
}

/**
 * The People tab's Team list: searched, filtered and split into numbered
 * pages on the server, the most powerful role first. The page number sits in
 * the URL (`?page=`). A row opens the member's page. The Show filter shows
 * the team's pending or accepted invites instead, or with `joinRequests` the
 * requests to join it. Owner/admin.
 */
export function MembersCard({ roles, vendor = false, joinRequests = false, actions }: {
  /** The roles the Role filter offers; none or one hides it. */
  roles: string[]
  /** The list is a vendor org's: its admins take tasks, so they keep their languages, steps and domains. */
  vendor?: boolean
  /** The Show filter offers the requests to join the org. */
  joinRequests?: boolean
  /** The header's buttons: the invite popups. */
  actions?: ReactNode
}) {
  const [params] = useSearchParams()
  const { go } = usePeopleNav()
  const urlFilters = useMemo(() => parseMemberFilters(params), [params])
  const filters = useMemo(() => ({ ...urlFilters, ...TEAM }), [urlFilters])
  const columns = useMemo(() => memberColumns(vendor), [vendor])
  const status = parsePeopleStatus(params, undefined, joinRequests)
  const requestCount = useJoinRequestCount(joinRequests)
  const { setParamValues } = useUrlParamSetters()
  const people = status === 'members'
  const paged = usePagedQuery({
    pageKey: MEMBER_PAGE_KEY,
    queryKey: page => queryKeys.members.page(filters, page),
    queryFn: (offset, limit) => listMembersPage(filters, offset, limit),
    enabled: people,
  })
  const filtered = Object.keys(urlFilters).length > 0

  return (
    <SettingsCard
      title="Team"
      icon={<Users />}
      id="members"
      flush
      action={actions}
      summary={people ? (
        <>
          <MembersSummary filteredTotal={filtered ? paged.total : undefined} />
          {/* Requests to join wait behind the Show filter: say so here. */}
          {!!requestCount && (
            <>
              {' · '}
              <TextLink onClick={() => setParamValues({ [PEOPLE_STATUS_KEY]: 'requests', [MEMBER_PAGE_KEY]: null })} data-testid="join-requests-hint">
                {count(requestCount, 'join request')}
              </TextLink>
            </>
          )}
        </>
      ) : undefined}
      toolbar={<MembersFilterBar filters={filters} roles={roles} status={status} membersLabel="Members" joinRequests={joinRequests ? requestCount ?? 0 : undefined} />}
      data-guide="org.members"
    >
      {people ? (
        <PagedTable
          paged={paged}
          what="members"
          emptyMessage={filtered ? 'No members match these filters.' : 'No members yet.'}
          columns={columns}
          onRowClick={m => go(orgTeamMemberPath(m.id))}
          rowTestId={m => `member-row-${m.id}`}
          rowClassName="cursor-pointer"
          testId="members-pages"
        />
      ) : status === 'requests' ? (
        <JoinRequests />
      ) : (
        <PeopleInvites group="team" status={status} />
      )}
    </SettingsCard>
  )
}
