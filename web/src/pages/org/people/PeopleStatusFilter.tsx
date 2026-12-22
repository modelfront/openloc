import { FilterChip, FilterOption } from '@/components/list'
import { Chip } from '@/components/ui/chip'
import { useUrlParamSetters } from '@/hooks/useUrlParamSetters'
import { usePeopleKeys } from './people-keys'

/** What a People list shows: its people, the invitations sent to join it, or the requests to join it. */
export type PeopleStatus = 'members' | 'pending' | 'accepted' | 'requests'

/** The URL param the Show filter lives in; absent means the people. */
export const PEOPLE_STATUS_KEY = 'status'

const STATUS_LABELS: Record<Exclude<PeopleStatus, 'members'>, string> = {
  pending: 'Pending invites',
  accepted: 'Accepted invites',
  requests: 'Join requests',
}

/**
 * The Show filter from the page URL; an unknown value means the people. Join
 * requests only on a list that has them (`withRequests`).
 */
export function parsePeopleStatus(params: URLSearchParams, key?: string): Exclude<PeopleStatus, 'requests'>
export function parsePeopleStatus(params: URLSearchParams, key: string | undefined, withRequests: boolean): PeopleStatus
export function parsePeopleStatus(params: URLSearchParams, key: string = PEOPLE_STATUS_KEY, withRequests = false): PeopleStatus {
  const value = params.get(key)
  if (value === 'requests') return withRequests ? value : 'members'
  return value === 'pending' || value === 'accepted' ? value : 'members'
}

/**
 * The Show filter of a People list: its people (`membersLabel`: "Members",
 * "Vendors", "Customers"), or the pending or accepted invites to it. With
 * `requests` (how many are open), also the requests to join it.
 */
export function PeopleStatusFilterChip({ status, membersLabel, requests }: { status: PeopleStatus; membersLabel: string; requests?: number }) {
  const { setParamValues } = useUrlParamSetters()
  const keys = usePeopleKeys()
  const pick = (next: PeopleStatus) =>
    setParamValues({ [keys.status]: next === 'members' ? null : next, [keys.page]: null })
  const options = requests === undefined ? (['pending', 'accepted'] as const) : (['pending', 'accepted', 'requests'] as const)
  return (
    <FilterChip
      size="md"
      label="Show"
      value={status === 'members' ? null : STATUS_LABELS[status]}
      defaultLabel={membersLabel}
      searchable={false}
      testId="filter-status"
      render={close => (
        <>
          <FilterOption selected={status === 'members'} onClick={() => { pick('members'); close() }}>{membersLabel}</FilterOption>
          {options.map(s => (
            <FilterOption key={s} selected={status === s} onClick={() => { pick(s); close() }}>
              {STATUS_LABELS[s]}
              {s === 'requests' && !!requests && <Chip size="small" color="yellow" className="ml-2" data-testid="join-requests-count">{requests}</Chip>}
            </FilterOption>
          ))}
        </>
      )}
    />
  )
}
