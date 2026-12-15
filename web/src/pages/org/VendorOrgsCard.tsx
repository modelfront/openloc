import { useMemo, type ReactNode } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useQuery, keepPreviousData } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Handshake } from 'lucide-react'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { Input } from '@/components/ui/input'
import { ClearFiltersButton, FilterChip, FilterOption, LanguageFilterChip, PagedTable } from '@/components/list'
import { getVendorOrgFacets, listVendorOrgs, type VendorOrg, type VendorOrgFilters, type VendorStatusValue } from '../../api'
import { MemberStateChip, VENDOR_STATUS_PRESETS, VendorStatusChip } from '@/components/ui/chip-presets'
import { VendorSwitchIcons } from './VendorSwitchIcons'
import { ORG_VENDORS_KEY, orgVendorPath } from './org-paths'
import { PeopleInvites } from './people/PeopleInvites'
import { usePeopleNav } from './people/people-nav'
import { PeopleStatusFilterChip, parsePeopleStatus } from './people/PeopleStatusFilter'
import { PeopleKeysContext, VENDOR_KEYS } from './people/people-keys'
import { queryKeys } from '../../lib/query-keys'
import { count, matchCount } from '../../lib/plural'
import { rowsFromPairs, PairRowChip } from '../../components/userpair/LanguagePairsEditor'
import { useAttentionTarget } from '../../hooks/useAttention'
import { useDebouncedUrlParam } from '../../hooks/useDebouncedUrlParam'
import { usePagedQuery } from '../../hooks/usePagedQuery'
import { useUrlParamSetters } from '../../hooks/useUrlParamSetters'
import { formatDate } from '@/lib/datetime-format'

// The Vendors list's URL params. Its own `vstate` is the vendors' status;
// VENDOR_KEYS.status (`vstatus`) is the People status filter (vendors or invites).
const VENDOR_PARAMS = { q: VENDOR_KEYS.q, source: 'vsource', target: 'vtarget', status: 'vstate' } as const
const VENDOR_PAGE_KEY = VENDOR_KEYS.page

/** The Status filter's choices, in order; no choice leaves the archived out. */
const STATUS_FILTERS: (VendorStatusValue | 'all')[] = ['testing', 'active', 'on_hold', 'disabled', 'archived', 'all']
const statusFilterLabel = (v: VendorStatusValue | 'all') => (v === 'all' ? 'All, archived too' : VENDOR_STATUS_PRESETS[v].label)

function parseVendorFilters(params: URLSearchParams): VendorOrgFilters {
  const filters: VendorOrgFilters = {}
  for (const key of ['q', 'source', 'target'] as const) {
    const value = params.get(VENDOR_PARAMS[key])?.trim()
    if (value) filters[key] = value
  }
  const status = params.get(VENDOR_PARAMS.status) as VendorStatusValue | 'all' | null
  if (status && STATUS_FILTERS.includes(status)) filters.status = status
  return filters
}

/** A vendor's pairs as chips, one per source language ("en → de, fr"). */
function VendorPairs({ org }: { org: VendorOrg }) {
  if (org.language_pairs.length === 0) {
    return <span className="text-xs text-gray-400" data-testid={`vendor-pairs-none-${org.id}`}>—</span>
  }
  const sources = [...new Set(org.language_pairs.map(p => p.source_lang))]
  const rows = rowsFromPairs(org.language_pairs.map(p => ({ ...p, row_group: sources.indexOf(p.source_lang) })))
  return (
    <div className="flex flex-wrap gap-1" data-testid={`vendor-pairs-${org.id}`}>
      {rows.map((row, i) => <PairRowChip key={i} row={row} />)}
    </div>
  )
}

/**
 * The vendor's name and its admins, one a line, so a second one never pushes
 * the first out of view, active ones first. A disabled admin carries its own
 * chip. The vendor's page enables them.
 */
function VendorCell({ org: o }: { org: VendorOrg }) {
  // Active admins first: they are the ones to contact.
  const admins = [...o.admins].sort((a, b) => Number(a.disabled) - Number(b.disabled))
  return (
    <div className="min-w-0">
      <span className="flex min-w-0 items-center gap-2">
        {/* A row target: Tab + Enter opens the vendor's page (the click reaches the row). */}
        {/* eslint-disable-next-line no-restricted-syntax -- keyboard focus for opening the row, styled as plain text */}
        <button type="button" aria-label={`Open ${o.name}`} className="min-w-0 truncate text-left text-sm font-medium text-gray-900 dark:text-gray-100">{o.name}</button>
      </span>
      {admins.length > 0 ? admins.map(a => (
        <span key={a.user_id} className="flex min-w-0 items-center gap-2" data-testid={`vendor-admin-row-${o.id}`}>
          <span className="truncate text-xs text-gray-500 dark:text-gray-400" data-testid={`vendor-admin-${o.id}`}>{a.email}</span>
          {a.disabled && <MemberStateChip reason={a.offboarded ? 'offboarded' : a.archived ? 'archived' : a.email_changed ? 'email_changed' : 'inactive'} />}
        </span>
      )) : (
        <span className="block text-xs text-gray-500 dark:text-gray-400">No admin</span>
      )}
    </div>
  )
}


const VENDOR_COLUMNS: ColumnDef<VendorOrg>[] = [
  {
    id: 'vendor',
    header: 'Vendor',
    cell: ({ row: { original: o } }) => <VendorCell org={o} />,
  },
  {
    id: 'status',
    header: 'Status',
    size: 120,
    cell: ({ row: { original: o } }) => <VendorStatusChip status={o.status.status} data-testid={`vendor-status-${o.id}`} />,
  },
  { id: 'languages', header: 'Languages', size: 220, cell: ({ row: { original: o } }) => <VendorPairs org={o} /> },
  // The page's switches, so their state reads without opening it.
  { id: 'access', header: 'Access', size: 120, cell: ({ row: { original: o } }) => <VendorSwitchIcons org={o} /> },
  {
    id: 'joined',
    header: 'Joined',
    size: 110,
    cell: ({ row: { original: o } }) => (
      <span className="text-xs text-gray-400">{formatDate(o.created_at)}</span>
    ),
  },
]

/**
 * The People tab's Vendors list: the vendor orgs this org invited, searched
 * by name or admin email, filtered by the languages their people cover, in
 * numbered pages. A row opens the vendor's page. The Show filter shows the
 * vendor invites instead. Owner/admin, customer orgs only.
 */
export function VendorOrgsCard({ inviteAction }: {
  /** The header's Invite vendor button. */
  inviteAction?: ReactNode
}) {
  const [params] = useSearchParams()
  const { go } = usePeopleNav()
  const filters = useMemo(() => parseVendorFilters(params), [params])
  const status = parsePeopleStatus(params, VENDOR_KEYS.status)
  const people = status === 'members'
  const { setParamValues, clearParams } = useUrlParamSetters()
  const [search, setSearch] = useDebouncedUrlParam(VENDOR_PARAMS.q, 300, [VENDOR_PAGE_KEY])
  const setFilter = (key: 'source' | 'target' | 'status', value: string | null) =>
    setParamValues({ [VENDOR_PARAMS[key]]: value, [VENDOR_PAGE_KEY]: null })

  // The language filters offer only languages some vendor covers, given the others.
  const { data: facets } = useQuery({
    queryKey: queryKeys.vendorOrgs.facets(filters),
    queryFn: () => getVendorOrgFacets(filters),
    placeholderData: keepPreviousData,
    enabled: people,
  })
  const paged = usePagedQuery({
    pageKey: VENDOR_PAGE_KEY,
    queryKey: page => queryKeys.vendorOrgs.page(filters, page),
    queryFn: (offset, limit) => listVendorOrgs(filters, offset, limit),
    enabled: people,
  })
  const filtered = Object.keys(filters).length > 0
  // The summary counts every vendor, filtered or not, archived too: one row,
  // read for its total.
  const everyone = useQuery({
    queryKey: queryKeys.vendorOrgs.page({ status: 'all' }, 0),
    queryFn: () => listVendorOrgs({ status: 'all' }, 0, 1),
    enabled: people,
  })
  // A link from the bell's vendor notices points here. The section takes it
  // once its rows are in, so the scroll lands where the section stays.
  const attentionTarget = useAttentionTarget(ORG_VENDORS_KEY)
  const settled = !people || !paged.query.isPending
  // While it shows invites, only the search and the status count.
  const activeCount = people ? Object.keys(filters).length : (filters.q ? 2 : 1)

  const allTotal = everyone.data?.total
  const summary = allTotal == null ? undefined
    : allTotal === 0 ? 'None yet'
    : `${count(allTotal, 'vendor')}${paged.total != null && paged.total !== allTotal ? ` · ${matchCount(paged.total)} the filters` : ''}`

  return (
    <PeopleKeysContext.Provider value={VENDOR_KEYS}>
    <SettingsCard
      ref={settled ? attentionTarget : undefined}
      flush
      title="Vendors"
      icon={<Handshake />}
      summary={people ? summary : undefined}
      action={inviteAction}
      toolbar={
        <div className="flex flex-1 flex-wrap items-center gap-2" data-testid="vendor-filter-bar">
          <Input
            placeholder={people ? 'Search vendor or admin email...' : 'Search email or vendor...'}
            value={search}
            onChange={e => setSearch(e.target.value)}
            className="text-sm max-w-xs"
            data-testid="vendor-search"
          />
          <PeopleStatusFilterChip status={status} membersLabel="Vendors" />
          {/* Invites have no languages and no vendor status. */}
          {people && (
            <>
              <LanguageFilterChip label="Source" value={filters.source ?? null} codes={facets?.sources} onChange={code => setFilter('source', code)} testId="vendor-filter-source" />
              <LanguageFilterChip label="Target" value={filters.target ?? null} codes={facets?.targets} onChange={code => setFilter('target', code)} testId="vendor-filter-target" />
              <FilterChip
                label="Vendor status"
                value={filters.status ? statusFilterLabel(filters.status) : null}
                defaultLabel="Not archived"
                testId="vendor-filter-status"
                searchable={false}
                render={close => (
                  <>
                    <FilterOption selected={!filters.status} onClick={() => { setFilter('status', null); close() }}>Not archived</FilterOption>
                    {STATUS_FILTERS.map(v => (
                      <FilterOption key={v} selected={filters.status === v} onClick={() => { setFilter('status', v); close() }} data-testid={`vendor-filter-status-${v}`}>
                        {v === 'all' ? statusFilterLabel(v) : <VendorStatusChip status={v} />}
                      </FilterOption>
                    ))}
                  </>
                )}
              />
            </>
          )}
          <ClearFiltersButton
            count={activeCount}
            onClear={() => clearParams([...Object.values(VENDOR_PARAMS), VENDOR_KEYS.status, VENDOR_PAGE_KEY])}
            testId="vendor-filter-clear"
          />
        </div>
      }
      data-guide="org.vendor_orgs"
    >
      {people ? (
        <PagedTable
          paged={paged}
          what="vendors"
          emptyMessage={filtered ? 'No vendors match these filters.'
            : allTotal ? 'Every vendor is archived. Set Vendor status to Archived to see them.'
            : 'No vendors yet. Invite one with Invite vendor above.'}
          columns={VENDOR_COLUMNS}
          onRowClick={o => go(orgVendorPath(o.id))}
          rowTestId={o => `vendor-org-row-${o.id}`}
          rowClassName="cursor-pointer"
          testId="vendor-pages"
        />
      ) : (
        <PeopleInvites group="vendor" status={status} />
      )}
    </SettingsCard>
    </PeopleKeysContext.Provider>
  )
}
