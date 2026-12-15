// AssetFilterBar — the filter row of the lists fetched whole (TMs, TM profiles,
// term bases, file configurations): a name search box with its optional Regex option, the optional
// "Created by" chip, the optional filters behind the filter icon, then "Clear
// filters", and an optional element at the right end.

import type { ReactNode } from 'react'
import { Search } from 'lucide-react'
import { Input } from '@/components/ui/input'
import { RegexSearchHelp } from '@/components/RegexSearchHelp'
import type { CreatorRef } from '../../lib/creators'
import type { NameRegexError } from '../../lib/name-filter'
import { CreatedByFilterChip } from './CreatedByFilterChip'
import { ClearFiltersButton } from './ClearFiltersButton'
import { MoreFilters, type MoreFilter } from './MoreFilters'
import { Hint } from '@/components/ui/tooltip'

interface CreatedByProps {
  value: number | null
  onChange: (id: number | null) => void
  myUserId: number | null
  options: CreatorRef[]
  testId: string
}

interface RegexProps {
  value: boolean
  onChange: (on: boolean) => void
  testId: string
  /** Why the regex search shows nothing (useNameMatch), or null. */
  error: NameRegexError | null
}

interface MoreProps {
  filters: MoreFilter[]
  /** The menu's test id; a chip's is `<testIdPrefix>-<key>`. */
  testIdPrefix: string
}

interface Props {
  /** Rows in the list before filtering. */
  total: number
  search: string
  onSearchChange: (q: string) => void
  placeholder: string
  /** Lands on the search `<input>`. */
  searchTestId: string
  /** Adds the Regex option to the search. */
  regex?: RegexProps
  /** Adds the "Created by" chip. */
  createdBy?: CreatedByProps
  /** Adds the filters behind the filter icon. */
  more?: MoreProps
  /** Adds "Clear filters": the bar empties the search box, then calls this to clear the other filters and the URL. */
  onClear?: () => void
  clearTestId?: string
  /** An element at the right end of the row, such as the list's "Expand all". */
  end?: ReactNode
  testId?: string
}

export function AssetFilterBar({ total, search, onSearchChange, placeholder, searchTestId, regex, createdBy, more, onClear, clearTestId, end, testId }: Props) {
  const activeCount = (search.trim() ? 1 : 0)
    + (createdBy?.value != null ? 1 : 0)
    + (more?.filters.filter(f => f.value != null).length ?? 0)
  // An empty list with no filter shows only its empty state.
  if (total === 0 && activeCount === 0) return null
  const regexError = regex?.error ?? null
  return (
    <div className="flex flex-wrap items-center gap-2 mb-4" data-testid={testId}>
      <Input
        placeholder={placeholder}
        value={search}
        onChange={e => onSearchChange(e.target.value)}
        icon={<Search />}
        // A fixed width, not w-full: inside a parent that is only as wide as
        // its content, a full-width box pushes the chip onto a second line.
        className="text-sm w-80 max-w-full"
        data-testid={searchTestId}
        aria-invalid={regexError != null || undefined}
        // The .* toggle sits inside the box, as in the editor's Find field;
        // its hover shows the cheat sheet.
        action={regex && (
          <RegexSearchHelp variant="names" toggle={{ pressed: regex.value, onToggle: regex.onChange, testId: regex.testId }} />
        )}
      />
      {regex && regexError && (
        <Hint label={regexError.detail}>
          <span className="text-xs text-red-500" data-testid={`${regex.testId}-error`}>
            {regexError.summary}
          </span>
        </Hint>
      )}
      {/* The chip shows when there's something to distinguish (2+ creators),
          or when a filter is already active, so a URL-set filter can always be
          cleared from the UI. */}
      {createdBy && (createdBy.options.length > 1 || createdBy.value != null) && (
        <CreatedByFilterChip
          size="md"
          value={createdBy.value}
          myUserId={createdBy.myUserId}
          options={createdBy.options}
          onChange={createdBy.onChange}
          testId={createdBy.testId}
        />
      )}
      {more && (
        <MoreFilters filters={more.filters} menuTestId={`${more.testIdPrefix}-menu`} chipTestId={key => `${more.testIdPrefix}-${key}`} />
      )}
      {onClear && (
        <ClearFiltersButton
          count={activeCount}
          // A search typed in the last moments may not be in the URL yet, so
          // clearing the URL alone would let it come back.
          onClear={() => { onSearchChange(''); onClear() }}
          testId={clearTestId ?? 'filter-clear-all'}
        />
      )}
      {end && <div className="ml-auto">{end}</div>}
    </div>
  )
}
