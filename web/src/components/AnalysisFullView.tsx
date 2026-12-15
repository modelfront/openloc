// AnalysisFullView — the body of an analysis's Expand window: a filter row
// (file-name search, Language, Unit, Files) and the Totals button over the
// full table. Both live in this view, so closing the window resets them.
// Totals count only the rows the filters let through.

import { useMemo, useState } from 'react'
import { Eye, EyeOff, Search } from 'lucide-react'
import { Button } from '@/components/ui/button'

import { metricsFor, type JobAnalysis } from '../api/analyses'
import {
  ANALYSIS_FILE_SCOPES,
  NO_ANALYSIS_FILTERS,
  activeFilterCount,
  filterBreakdowns,
  shownUnits,
  togglePick,
  type AnalysisFilters,
} from '@/lib/analysis-filters'
import { ClearFiltersButton, FilterChip, FilterOption, useLanguageOptions } from '@/components/list'
import { Input } from '@/components/ui/input'
import { LanguageCode } from '@/components/ui/language-code'
import type { AnalysisBandsSetup } from '@/lib/analysis-bands'
import { cn } from '@/lib/utils'
import { AnalysisFullTable } from './AnalysisFullTable'
import { AnalysisAIStepWords } from './AnalysisAIStepWords'

export function AnalysisFullView({ breakdowns, weights, className }: {
  breakdowns: readonly JobAnalysis[]
  /** The weights the analysis ran with; with them, Weighted words is one of the units. */
  weights?: AnalysisBandsSetup | null
  className?: string
}) {
  const weighted = weights != null
  const [filters, setFilters] = useState<AnalysisFilters>(NO_ANALYSIS_FILTERS)
  // A way to look at the rows, not a filter: Clear filters leaves it alone.
  const [showTotals, setShowTotals] = useState(true)
  const set = (patch: Partial<AnalysisFilters>) => setFilters(f => ({ ...f, ...patch }))

  const rows = useMemo(() => filterBreakdowns(breakdowns, filters), [breakdowns, filters])
  // Memoized on the unit picks alone: typing a search must not rebuild the
  // table's columns, which remounts every cell.
  const units = useMemo(() => shownUnits(filters.units, weighted), [filters.units, weighted])
  const metrics = metricsFor(weighted)
  const codes = useMemo(() => [...new Set(breakdowns.map(r => r.target_language))].sort(), [breakdowns])
  const languages = useLanguageOptions(codes, null)
  const active = activeFilterCount(filters)

  return (
    <div className={cn('flex flex-col gap-3', className)}>
      <div className="flex flex-wrap items-center gap-2" data-testid="analysis-full-filters">
        <Input
          icon={<Search className="size-3.5" />}
          placeholder="Search files..."
          aria-label="Search files"
          value={filters.q}
          onChange={e => set({ q: e.target.value })}
          onClear={() => set({ q: '' })}
          className="max-w-xs text-sm"
          data-testid="analysis-full-search"
        />
        <FilterChip
          size="md"
          label="Language"
          value={filters.languages.length ? codes.filter(c => filters.languages.includes(c)).map(c => c.toUpperCase()).join(', ') : null}
          testId="analysis-filter-language"
          render={close => (
            <>
              <FilterOption selected={!filters.languages.length} onClick={() => { set({ languages: [] }); close() }}>All</FilterOption>
              {(languages ?? []).map(l => (
                <FilterOption
                  key={l.code}
                  multi
                  selected={filters.languages.includes(l.code)}
                  keywords={`${l.code} ${l.name}`}
                  data-testid={`analysis-filter-language-${l.code}`}
                  onClick={() => set({ languages: togglePick(filters.languages, l.code) })}
                >
                  {/* One child: a multi option puts its children at both ends, for the check. */}
                  <span><LanguageCode code={l.code} /> — {l.name}</span>
                </FilterOption>
              ))}
            </>
          )}
        />
        <FilterChip
          size="md"
          label="Unit"
          value={filters.units.length ? units.map(u => metrics.find(m => m.id === u)!.label).join(', ') : null}
          testId="analysis-filter-unit"
          searchable={false}
          render={close => (
            <>
              <FilterOption selected={!filters.units.length} onClick={() => { set({ units: [] }); close() }}>All</FilterOption>
              {metrics.map(m => (
                <FilterOption key={m.id} multi selected={filters.units.includes(m.id)} data-testid={`analysis-filter-unit-${m.id}`} onClick={() => set({ units: togglePick(filters.units, m.id) })}>
                  {m.label}
                </FilterOption>
              ))}
            </>
          )}
        />
        <FilterChip
          size="md"
          label="Files"
          value={filters.files === 'all' ? null : ANALYSIS_FILE_SCOPES.find(s => s.id === filters.files)!.label}
          testId="analysis-filter-files"
          searchable={false}
          render={close => (
            <>
              {ANALYSIS_FILE_SCOPES.map(s => (
                <FilterOption key={s.id} selected={filters.files === s.id} data-testid={`analysis-filter-files-${s.id}`} onClick={() => { set({ files: s.id }); close() }}>
                  {s.label}
                </FilterOption>
              ))}
            </>
          )}
        />
        <ClearFiltersButton count={active} onClear={() => setFilters(NO_ANALYSIS_FILTERS)} testId="analysis-filter-clear" />
        <Button
          variant="ghost"
          size="sm"
          className="ml-auto"
          aria-pressed={showTotals}
          startIcon={showTotals ? <Eye className="size-3.5" /> : <EyeOff className="size-3.5" />}
          onClick={() => setShowTotals(v => !v)}
          tooltip={showTotals ? 'Hide the Total rows' : 'Show the Total rows'}
          data-testid="analysis-show-totals"
        >
          Totals
        </Button>
      </div>
      <AnalysisFullTable
        breakdowns={rows}
        units={units}
        weights={weights}
        showTotals={showTotals}
        emptyMessage={active ? 'No files match the filters.' : 'No breakdown rows.'}
        className="min-h-0 flex-1"
      />
      <AnalysisAIStepWords breakdowns={rows} />
    </div>
  )
}
