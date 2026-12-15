import { useMemo } from 'react'
import { useSearchParams } from 'react-router-dom'
import { Search } from 'lucide-react'
import {
  INTEGRATION_FILTER_PARAMS, INTEGRATION_SHOW_FILTERS, INTEGRATION_TYPE_FILTERS, parseIntegrationFilters,
} from '@/lib/integrations'
import { useDebouncedUrlParam } from '@/hooks/useDebouncedUrlParam'
import { useUrlParamSetters } from '@/hooks/useUrlParamSetters'
import { Input } from '@/components/ui/input'
import { ClearFiltersButton } from '@/components/list/ClearFiltersButton'
import { FilterChip, FilterOption } from '@/components/list/FilterChip'

/**
 * The Integrations filter row: a name search, then Show (added or not) and
 * Type (what it does). The address holds the state.
 */
export function IntegrationFilterBar() {
  const [params] = useSearchParams()
  const { setParam, clearParams } = useUrlParamSetters()
  const filters = useMemo(() => parseIntegrationFilters(params), [params])
  const [search, setSearch] = useDebouncedUrlParam('q')
  const choice = <T extends string>(param: string, current: T | undefined, options: { value: T; label: string }[]) =>
    (close: () => void) => (
      <>
        <FilterOption selected={!current} onClick={() => { setParam(param, null); close() }}>All</FilterOption>
        {options.map(o => (
          <FilterOption key={o.value} selected={current === o.value} onClick={() => { setParam(param, o.value); close() }}
            data-testid={`filter-${param}-${o.value}`}>
            {o.label}
          </FilterOption>
        ))}
      </>
    )
  return (
    <div className="mb-4 flex flex-wrap items-center gap-2" data-testid="integration-filter-bar">
      <Input
        placeholder="Search integrations..."
        value={search}
        onChange={e => setSearch(e.target.value)}
        icon={<Search />}
        className="max-w-xs text-sm"
        data-testid="integration-search"
      />
      <FilterChip size="md" label="Show" testId="filter-show" searchable={false}
        value={INTEGRATION_SHOW_FILTERS.find(s => s.value === filters.show)?.label ?? null}
        render={choice('show', filters.show, INTEGRATION_SHOW_FILTERS)} />
      <FilterChip size="md" label="Type" testId="filter-type" searchable={false}
        value={INTEGRATION_TYPE_FILTERS.find(t => t.value === filters.type)?.label ?? null}
        render={choice('type', filters.type, INTEGRATION_TYPE_FILTERS)} />
      <ClearFiltersButton count={Object.keys(filters).length} testId="integration-filters-clear"
        onClear={() => { setSearch(''); clearParams(INTEGRATION_FILTER_PARAMS) }} />
    </div>
  )
}
