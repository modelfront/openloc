// TaskFilterBar — the filter row on the Tasks page: name search, Step,
// Deadline and the list's order (Sort, with a button that reverses it). Its state lives in the URL
// (useSearchParams), so a filtered, sorted view survives a refresh and can be
// shared; an empty filter or the default order removes its param. The order
// is also remembered in the browser for the next visit.

import { useMemo } from 'react'
import { ArrowDownWideNarrow, ArrowUpNarrowWide } from 'lucide-react'
import { useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { listTaskSteps, TASK_DEADLINE_FILTERS, TASK_SORT_KEYS } from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { parseTaskFilters, TASK_DEADLINE_LABELS, TASK_FILTER_PARAMS } from '../../lib/task-filters'
import {
  DEFAULT_TASK_SORT, formatTaskSort, naturalTaskSort, parseTaskSort, rememberTaskSort, reverseTaskSort, TASK_SORT_LABELS, taskSortLabel,
} from '../../lib/task-sort'
import { useDebouncedUrlParam } from '../../hooks/useDebouncedUrlParam'
import { useUrlParamSetters } from '../../hooks/useUrlParamSetters'
import { useSeedUrlParam } from '../../hooks/useSeedUrlParam'
import { Input } from '@/components/ui/input'
import { ClearFiltersButton, FilterChip, FilterOption } from '@/components/list'
import { FILTER_CHIP_IDLE_FRAME } from '@/components/list/FilterChip'
import { Hint } from '@/components/ui/tooltip'

export function TaskFilterBar() {
  const [params] = useSearchParams()
  const { setParam, clearParams } = useUrlParamSetters()
  const filters = useMemo(() => parseTaskFilters(params), [params])
  const sort = useMemo(() => parseTaskSort(params), [params])
  const sortParam = formatTaskSort(sort)
  const sortIsDefault = sortParam == null
  useSeedUrlParam('sort', sortParam)
  const [search, setSearch] = useDebouncedUrlParam('q')

  // Options span the caller's whole task scope, not just the loaded page.
  const { data: steps } = useQuery({ queryKey: queryKeys.tasks.steps, queryFn: listTaskSteps })

  const activeCount = Object.keys(filters).length

  return (
    <div className="flex flex-wrap items-center gap-2 mb-4" data-testid="task-filter-bar">
      <Input
        placeholder="Search tasks..."
        value={search}
        onChange={e => setSearch(e.target.value)}
        className="text-sm max-w-xs"
        data-testid="task-search"
      />

      <FilterChip
        size="md"
        label="Step"
        value={filters.step ?? null}
        testId="filter-step"
        render={(close) => (
          <>
            <FilterOption selected={!filters.step} onClick={() => { setParam('step', null); close() }}>All</FilterOption>
            {(steps ?? []).map(s => (
              <FilterOption key={s} selected={filters.step === s} onClick={() => { setParam('step', s); close() }}>
                {s}
              </FilterOption>
            ))}
          </>
        )}
      />

      <FilterChip
        size="md"
        label="Deadline"
        value={filters.deadline ? TASK_DEADLINE_LABELS[filters.deadline] : null}
        testId="filter-deadline"
        searchable={false}
        render={(close) => (
          <>
            <FilterOption selected={!filters.deadline} onClick={() => { setParam('deadline', null); close() }}>All</FilterOption>
            {TASK_DEADLINE_FILTERS.map(d => (
              <FilterOption key={d} selected={filters.deadline === d} onClick={() => { setParam('deadline', d); close() }}>
                {TASK_DEADLINE_LABELS[d]}
              </FilterOption>
            ))}
          </>
        )}
      />

      <FilterChip
        size="md"
        label="Sort"
        value={sortIsDefault ? null : taskSortLabel(sort)}
        defaultLabel={taskSortLabel(DEFAULT_TASK_SORT)}
        testId="task-sort"
        searchable={false}
        render={(close) => (
          <>
            {TASK_SORT_KEYS.map(k => (
              <FilterOption key={k} selected={sort.key === k} onClick={() => { setParam('sort', rememberTaskSort(naturalTaskSort(k))); close() }}>
                {TASK_SORT_LABELS[k]}
              </FilterOption>
            ))}
          </>
        )}
      />
      {/* Drawn as an idle FilterChip, like AddFilterMenu's button, so the bar
          reads as one row. One click flips the order of the current key. */}
      <Hint label={`Reverse order: ${taskSortLabel(reverseTaskSort(sort))}`}>
        {/* eslint-disable-next-line no-restricted-syntax -- sort direction toggle drawn as a filter chip, not an action button */}
        <button
          type="button"
          onClick={() => setParam('sort', rememberTaskSort(reverseTaskSort(sort)))}
          className={`inline-flex size-input shrink-0 items-center justify-center ${FILTER_CHIP_IDLE_FRAME}`}
          aria-label={`Reverse order: ${taskSortLabel(reverseTaskSort(sort))}`}
          data-testid="task-sort-reverse"
        >
          {sort.desc ? <ArrowDownWideNarrow className="size-3.5" aria-hidden /> : <ArrowUpNarrowWide className="size-3.5" aria-hidden />}
        </button>
      </Hint>

      {/* Clears the filters; the order stays. */}
      <ClearFiltersButton count={activeCount} onClear={() => clearParams(TASK_FILTER_PARAMS)} testId="filter-clear-all" />
    </div>
  )
}
