import { FilterChip, FilterOption } from '@/components/list'
import { useUrlParamSetters } from '@/hooks/useUrlParamSetters'
import { usePeopleKeys } from './people-keys'

/** What a People list shows: its people, or the invitations sent to join it. */
export type PeopleStatus = 'members' | 'pending' | 'accepted'

/** The URL param the Show filter lives in; absent means the people. */
export const PEOPLE_STATUS_KEY = 'status'

const INVITE_LABELS: Record<Exclude<PeopleStatus, 'members'>, string> = {
  pending: 'Pending invites',
  accepted: 'Accepted invites',
}

/** The Show filter from the page URL; an unknown value means the people. */
export function parsePeopleStatus(params: URLSearchParams, key: string = PEOPLE_STATUS_KEY): PeopleStatus {
  const value = params.get(key)
  return value === 'pending' || value === 'accepted' ? value : 'members'
}

/**
 * The Show filter of a People list: its people (`membersLabel`: "Members",
 * "Vendors", "Customers"), or the pending or accepted invites to it.
 */
export function PeopleStatusFilterChip({ status, membersLabel }: { status: PeopleStatus; membersLabel: string }) {
  const { setParamValues } = useUrlParamSetters()
  const keys = usePeopleKeys()
  const pick = (next: PeopleStatus) =>
    setParamValues({ [keys.status]: next === 'members' ? null : next, [keys.page]: null })
  return (
    <FilterChip
      size="md"
      label="Show"
      value={status === 'members' ? null : INVITE_LABELS[status]}
      defaultLabel={membersLabel}
      searchable={false}
      testId="filter-status"
      render={close => (
        <>
          <FilterOption selected={status === 'members'} onClick={() => { pick('members'); close() }}>{membersLabel}</FilterOption>
          {(['pending', 'accepted'] as const).map(s => (
            <FilterOption key={s} selected={status === s} onClick={() => { pick(s); close() }}>{INVITE_LABELS[s]}</FilterOption>
          ))}
        </>
      )}
    />
  )
}
