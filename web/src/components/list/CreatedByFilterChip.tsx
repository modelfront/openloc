// CreatedByFilterChip — "Created by" filter chip shared by the three asset
// lists (projects, TMs, term bases).
//
// Options are always the creators that actually own something in the list —
// never the org member list. A member who created nothing is a filter option
// that can only produce "no results", and /api/members is full of them
// (colleagues in other roles, leftover test accounts, …). Same principle as
// the Tasks toolbar deriving its Target/Assignee options from the tasks present.
//
// Where the caller gets that set differs by list, because pagination does:
//   TMs, term bases — derived from the rows on screen (lib/creators.ts); those
//                     lists are fetched whole.
//   projects        — GET /api/projects/creators, the creators of the tenant's
//                     projects. The list is cursor-paginated, so its rows can't
//                     see creators on later pages. Every portal customer is a
//                     creator, so that set has no bound: the server caps and
//                     searches it (`onSearchChange`), and keeps the current
//                     user and the picked creator in every page.
//
// Both sources include creators whose accounts are deactivated, which the
// member list would have dropped while their name stayed visible on the row.

import type { ReactNode } from 'react'
import { User } from 'lucide-react'
import type { CreatorRef } from '../../lib/creators'
import { FilterChip, FilterOption, FilterOptionGroup } from './FilterChip'

/** A group of creators offered between "Me" and the people (the project
 *  list's Team and Customers). */
export interface CreatorGroupOption<K extends string> {
  key: K
  label: string
  icon: ReactNode
}

interface Props<K extends string> {
  /** Currently filtered creator id, or null for "All". */
  value: number | null
  onChange: (id: number | null) => void
  /** Current user id — powers the "Me" shortcut. Null while `me` loads. */
  myUserId: number | null
  /** Current user's email: a search for it finds "Me", since the server
   *  search matches emails too and its match for the current user is "Me". */
  myEmail?: string
  /**
   * Creators to offer. Empty is meaningful ("nothing here has a creator", or
   * the source is still loading): only "All" is offered.
   */
  options: CreatorRef[]
  /** Groups to offer, with the one picked (null for none). A group and a
   *  creator are never picked together: onGroupChange clears the creator. */
  groups?: CreatorGroupOption<K>[]
  group?: K | null
  onGroupChange?: (group: K | null) => void
  /** Searches the creators on the server — see FilterChip's `onSearchChange`. */
  onSearchChange?: (text: string) => void
  /** Chip height — see FilterChip's `size`. */
  size?: 'sm' | 'md'
  testId?: string
}

export function CreatedByFilterChip<K extends string = never>({
  value, onChange, myUserId, myEmail, options, groups = [], group = null, onGroupChange, onSearchChange, size = 'sm', testId = 'filter-created-by',
}: Props<K>) {
  // "Me" is pinned above the rest, and only when the current user owns
  // something here — otherwise it's the same dead option this chip avoids.
  const meIsAChoice = myUserId != null && options.some(c => c.id === myUserId)
  // "Me" already covers the current user — don't list them twice. A search
  // for their own name or email finds "Me".
  const myName = options.find(c => c.id === myUserId)?.name
  const meKeywords = ['Me', myName, myEmail].filter(Boolean).join(' ')
  const others = options.filter(c => c.id !== myUserId)

  const pickedGroup = groups.find(g => g.key === group)
  const label = pickedGroup
    ? pickedGroup.label
    : value == null
      ? null
      : value === myUserId
        ? 'Me'
        // `#id` covers a hand-typed URL, and the window before the option source
        // loads — better than the chip reading "All" while a filter is active.
        : options.find(c => c.id === value)?.name ?? `#${value}`

  return (
    <FilterChip
      size={size}
      label="Created by"
      value={label}
      testId={testId}
      onSearchChange={onSearchChange}
      render={(close) => (
        <>
          <FilterOption selected={value == null && !pickedGroup} onClick={() => { onChange(null); close() }}>
            All
          </FilterOption>
          {meIsAChoice && (
            <FilterOption keywords={meKeywords} selected={value === myUserId} onClick={() => { onChange(myUserId!); close() }}>
              Me
            </FilterOption>
          )}
          {groups.map(g => (
            <FilterOption key={g.key} icon={g.icon} selected={g.key === group} onClick={() => { onGroupChange?.(g.key); close() }} data-testid={`${testId}-${g.key}`}>
              {g.label}
            </FilterOption>
          ))}
          {others.length > 0 && (
            <FilterOptionGroup>
              {others.map(c => (
                <FilterOption key={c.id} icon={<User />} serverMatch={!!onSearchChange} selected={value === c.id} onClick={() => { onChange(c.id); close() }}>
                  {c.name}
                </FilterOption>
              ))}
            </FilterOptionGroup>
          )}
        </>
      )}
    />
  )
}
