// The filters of an analysis's Expand view: a file-name search and the
// Language, Unit and Files pickers. An empty pick narrows nothing. Pure, so
// the table and its tests share one reading of them.

import { metricsFor, type AnalysisMetric, type JobAnalysis } from '@/api/analyses'

/**
 * Every file, only those still in the project, or only those deleted after
 * the analysis ran (the rows marked "(deleted)").
 */
export type AnalysisFileScope = 'all' | 'in_project' | 'deleted'

export const ANALYSIS_FILE_SCOPES: { id: AnalysisFileScope; label: string }[] = [
  { id: 'all', label: 'All' },
  { id: 'in_project', label: 'In the project' },
  { id: 'deleted', label: 'Deleted' },
]

export interface AnalysisFilters {
  /** Part of a file name, any case. */
  q: string
  /** Target languages to show; empty shows every one. */
  languages: string[]
  /** Units to show under each band; empty shows every one. */
  units: AnalysisMetric[]
  files: AnalysisFileScope
}

export const NO_ANALYSIS_FILTERS: AnalysisFilters = { q: '', languages: [], units: [], files: 'all' }

/** The rows the filters let through. */
export function filterBreakdowns(rows: readonly JobAnalysis[], f: AnalysisFilters): JobAnalysis[] {
  const q = f.q.trim().toLocaleLowerCase()
  return rows.filter(r =>
    (!q || r.job_name_snapshot.toLocaleLowerCase().includes(q)) &&
    (!f.languages.length || f.languages.includes(r.target_language)) &&
    (f.files === 'all' || (f.files === 'deleted') === (r.job_id == null)))
}

/** The units to show for these picks, in their fixed order; no pick shows
 *  every one. weighted is whether the analysis has weighted words. */
export function shownUnits(picks: readonly AnalysisMetric[], weighted: boolean): AnalysisMetric[] {
  return metricsFor(weighted).map(m => m.id).filter(id => !picks.length || picks.includes(id))
}

/** How many filters narrow something, for "Clear filters (N)". */
export function activeFilterCount(f: AnalysisFilters): number {
  return [f.q.trim() !== '', f.languages.length > 0, f.units.length > 0, f.files !== 'all'].filter(Boolean).length
}

/** Adds a pick, or takes it away when it is already there. */
export function togglePick<T>(picks: readonly T[], value: T): T[] {
  return picks.includes(value) ? picks.filter(p => p !== value) : [...picks, value]
}
