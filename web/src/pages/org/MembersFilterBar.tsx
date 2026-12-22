import { Input } from '@/components/ui/input'
import { ClearFiltersButton, FilterChip, FilterOption, LanguageFilterChip } from '@/components/list'
import { useDebouncedUrlParam } from '../../hooks/useDebouncedUrlParam'
import { useUrlParamSetters } from '../../hooks/useUrlParamSetters'
import { ROLE_ORDER, roleLabel } from '../../lib/roles'
import { useQuery, keepPreviousData } from '@tanstack/react-query'
import { getMemberFacets, type MemberFilters } from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { PEOPLE_STATUS_KEY, PeopleStatusFilterChip, type PeopleStatus } from './people/PeopleStatusFilter'

/** The URL params a member list's filters live in. */
export const MEMBER_FILTER_KEYS = ['q', 'role', 'source', 'target'] as const

/** A member list's page number; any filter change goes back to page 1. */
export const MEMBER_PAGE_KEY = 'page'

/** A member list's filters from the page URL; an unknown role is ignored. */
export function parseMemberFilters(params: URLSearchParams): MemberFilters {
  const filters: MemberFilters = {}
  for (const key of MEMBER_FILTER_KEYS) {
    const value = params.get(key)?.trim()
    if (value) filters[key] = value
  }
  if (filters.role && !(ROLE_ORDER as readonly string[]).includes(filters.role)) delete filters.role
  return filters
}

/**
 * Search, status, role and language filters above a member list. While it
 * shows invites or join requests, only the search and the status apply.
 */
export function MembersFilterBar({ filters, roles, status, membersLabel, joinRequests }: {
  /** The filters from the URL, with the list's group. */
  filters: MemberFilters
  roles: string[]
  status: PeopleStatus
  /** The Show filter's name for the people: "Members", "Customers". */
  membersLabel: string
  /** How many requests to join are open, on a list that has them. */
  joinRequests?: number
}) {
  // Each filter offers only values with at least one member, given the others.
  const people = status === 'members'
  const { data: facets } = useQuery({
    queryKey: queryKeys.members.facets(filters),
    queryFn: () => getMemberFacets(filters),
    placeholderData: keepPreviousData,
    enabled: people,
  })
  const roleOptions = facets?.roles
    ? roles.filter(r => facets.roles!.includes(r) || r === filters.role)
    : roles
  const { setParamValues, clearParams } = useUrlParamSetters()
  const setFilter = (key: string, value: string | null) => setParamValues({ [key]: value, [MEMBER_PAGE_KEY]: null })
  // Name or email, debounced into the `q` URL param that drives the list query.
  const [search, setSearch] = useDebouncedUrlParam('q', 300, [MEMBER_PAGE_KEY])
  // While it shows invites, only the search and the status count.
  const activeCount = people ? MEMBER_FILTER_KEYS.filter(key => filters[key]).length : (filters.q ? 2 : 1)

  return (
    <div className="flex flex-1 flex-wrap items-center gap-2" data-testid="member-filter-bar">
      <Input
        placeholder={people ? 'Search name or email...' : 'Search email...'}
        value={search}
        onChange={e => setSearch(e.target.value)}
        className="text-sm max-w-xs"
        data-testid="member-search"
      />
      <PeopleStatusFilterChip status={status} membersLabel={membersLabel} requests={joinRequests} />
      {/* Invites have no role and no languages. */}
      {people && roles.length > 1 && (
        <FilterChip
          size="md"
          label="Role"
          value={filters.role ? roleLabel(filters.role) : null}
          testId="filter-role"
          render={(close) => (
            <>
              <FilterOption selected={!filters.role} onClick={() => { setFilter('role', null); close() }}>All</FilterOption>
              {roleOptions.map(r => (
                <FilterOption key={r} selected={filters.role === r} onClick={() => { setFilter('role', r); close() }}>
                  {roleLabel(r)}
                </FilterOption>
              ))}
            </>
          )}
        />
      )}
      {people && (
        <>
          <LanguageFilterChip label="Source" value={filters.source ?? null} codes={facets?.sources} onChange={code => setFilter('source', code)} testId="filter-source" />
          <LanguageFilterChip label="Target" value={filters.target ?? null} codes={facets?.targets} onChange={code => setFilter('target', code)} testId="filter-target" />
        </>
      )}
      <ClearFiltersButton count={activeCount} onClear={() => clearParams([...MEMBER_FILTER_KEYS, PEOPLE_STATUS_KEY, MEMBER_PAGE_KEY])} testId="member-filter-clear" />
    </div>
  )
}
