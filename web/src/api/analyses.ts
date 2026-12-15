// Saved analyses API client. Mirrors the
// shape of the generated Go types but exposes a friendlier camelCase
// surface where the UI calls into it. The job_analysis row is preserved
// as-is — the detail view groups columns by band at render time.
import { request } from './request'
import { downloadFrom } from './download'
import type { Analysis as AnalysisRecord, JobAnalysis as JobAnalysisRow, ListAnalysesByProjectRow } from '../types/generated'
import type { Setup as AnalysisBandsSetup } from '../types/analysisbands'

/** A saved analysis. analysis_bands is the bands and weights it ran with;
 *  null for one run before weights applied, which has no weighted words. */
export type Analysis = Omit<AnalysisRecord, 'analysis_bands'> & { analysis_bands: AnalysisBandsSetup | null }

/** One fuzzy band: the match percents it covers, highest included. */
export interface FuzzyRange {
  min: number
  max: number
}

/** One fuzzy band of a breakdown row and its counts. */
export interface FuzzyBand extends FuzzyRange {
  segments: number
  words: number
  characters: number
  segments_auto_approved: number
  words_auto_approved: number
  characters_auto_approved: number
  /** The band's weight and weighted words; 0 when the analysis has no weights. */
  weight_pct: number
  weighted_words: number
  weighted_words_auto_approved: number
}

/** A breakdown row. The server fills `fuzzy_bands` for every row, highest
 *  band first; the fixed `tm_85_99_*` and `tm_65_84_*` columns are not read. */
export type JobAnalysis = Omit<JobAnalysisRow, 'fuzzy_bands'> & { fuzzy_bands: FuzzyBand[] }

/** A row of a project's saved analyses; a vendor org's names the vendor. */
export type AnalysisListItem = ListAnalysesByProjectRow

export interface CreateAnalysisInput {
  name?: string
  job_ids: number[]
}

export interface AnalysisDetail {
  analysis: Analysis
  breakdowns: JobAnalysis[]
}

// POST /projects/{id}/analyses — creates a row in 'pending' and dispatches
// the worker. Returns the created row immediately; the UI polls / waits on
// SSE for the transition to 'completed'.
export const createAnalysis = (projectId: number, input: CreateAnalysisInput) =>
  request<{ data: Analysis }>(`/projects/${projectId}/analyses`, {
    method: 'POST',
    body: JSON.stringify(input),
  }).then(r => r.data)

// GET /projects/{id}/analyses — list view, most recent first.
export const listAnalyses = (projectId: number) =>
  request<{ data: AnalysisListItem[] }>(`/projects/${projectId}/analyses`).then(r => r.data)

// GET /analyses/{id} — detail view with breakdowns. The breakdowns array
// has one row per (job, target_language) for the analysis.
export const getAnalysis = (analysisId: number) =>
  request<{ data: AnalysisDetail }>(`/analyses/${analysisId}`).then(r => r.data)

// DELETE /analyses/{id} — hard delete (per the planning doc's Resolved
// Decisions). CASCADE sweeps the breakdown rows.
export const deleteAnalysis = (analysisId: number) =>
  request<void>(`/analyses/${analysisId}`, { method: 'DELETE' })

export type AnalysisExportFormat = 'csv' | 'xlsx'

// GET /analyses/{id}/export — a completed analysis as a file. The server
// names it "<analysis name> <yyyy-mm-dd>.<format>".
export const exportAnalysis = (analysisId: number, format: AnalysisExportFormat) =>
  downloadFrom(`/analyses/${analysisId}/export?format=${format}`, `analysis.${format}`)

// JobLeverage — live per-job × target-language breakdown for the
// CAT-editor status bar. The bands a new saved analysis of the project
// would use, computed from stored translations rather than persisted. No auto_approved subset
// split into a separate object — flat fields so the bar can render with
// minimal indirection.
export interface LeverageBand {
  segments: number
  words: number
  characters: number
  segments_auto_approved: number
  words_auto_approved: number
  characters_auto_approved: number
  // Needs-review subset (status='needs_review'). Mutually exclusive with
  // the auto_approved subset since `status` is a single enum value.
  segments_needs_review: number
  words_needs_review: number
  characters_needs_review: number
}

export interface JobLeverage {
  job_id: number
  target_language: string
  tm_101:      LeverageBand
  tm_100:      LeverageBand
  /** The project's fuzzy bands, highest first. */
  fuzzy:       (LeverageBand & FuzzyRange)[]
  new:         LeverageBand
  repetitions: LeverageBand
}

export const getJobLeverage = (jobId: number) =>
  request<{ data: JobLeverage }>(`/jobs/${jobId}/leverage`).then(r => r.data)

/** A band column: a fixed band, or a fuzzy band named `fuzzy_<min>`. */
export interface AnalysisBand {
  id: string
  label: string
}

/** The bands below the fuzzy ones, and above them. */
export const LOW_BANDS: readonly AnalysisBand[] = [
  { id: 'repetitions', label: 'Repetitions' },
  { id: 'new', label: 'New' },
]
// tm_101 (101% in-context exact) is surfaced as "101%", never "ICE".
export const HIGH_BANDS: readonly AnalysisBand[] = [
  { id: 'tm_100', label: '100%' },
  { id: 'tm_101', label: '101%' },
]

const FUZZY_PREFIX = 'fuzzy_'

export const fuzzyBandLabel = (b: FuzzyRange) => `${b.min}–${b.max}%`

/** The bands in the order they render, given the fuzzy bands highest first:
 *  ascending, so Repetitions and New (the "work to do" side) sit on the left
 *  and high-leverage matches drift right. The CSV export has the same order. */
export function bandsWith(fuzzy: readonly FuzzyRange[]): AnalysisBand[] {
  return [
    ...LOW_BANDS,
    ...[...fuzzy].reverse().map(b => ({ id: `${FUZZY_PREFIX}${b.min}`, label: fuzzyBandLabel(b) })),
    ...HIGH_BANDS,
  ]
}

/** The bands of an analysis's tables. Every row of one analysis has the same
 *  fuzzy bands, the ones the analysis ran with. */
export function analysisBands(rows: readonly JobAnalysis[]): AnalysisBand[] {
  return bandsWith(rows[0]?.fuzzy_bands ?? [])
}

/** What an analysis counts, in the order the full table shows them. */
export const ANALYSIS_METRICS = [
  { id: 'segments', label: 'Segments' },
  { id: 'words', label: 'Words' },
  { id: 'characters', label: 'Characters' },
  { id: 'weighted_words', label: 'Weighted words' },
] as const

export type AnalysisMetric = (typeof ANALYSIS_METRICS)[number]['id']

/** Whether an analysis ran with weights, so it has weighted words. A vendor's
 *  view of an analysis carries no weights. */
export const hasWeights = (a: { analysis_bands?: AnalysisBandsSetup | null }) => a.analysis_bands != null

/** The metrics of an analysis: weighted words only when it ran with weights. */
export const metricsFor = (weighted: boolean) => ANALYSIS_METRICS.filter(m => weighted || m.id !== 'weighted_words')

/** A count and the part of it that was auto-approved. */
export interface AnalysisCount {
  total: number
  autoApproved: number
}

const FIXED_BAND_IDS = [...LOW_BANDS, ...HIGH_BANDS].map(b => b.id)

/** Adds one band's count in one row to `out`. */
function addBand(out: AnalysisCount, r: JobAnalysis, band: string, metric: AnalysisMetric) {
  if (band.startsWith(FUZZY_PREFIX)) {
    const min = Number(band.slice(FUZZY_PREFIX.length))
    const f = r.fuzzy_bands?.find(b => b.min === min)
    if (!f) return
    out.total += f[metric]
    out.autoApproved += f[`${metric}_auto_approved`]
    return
  }
  const row = r as unknown as Record<string, number | undefined>
  out.total += row[`${band}_${metric}`] ?? 0
  out.autoApproved += row[`${band}_${metric}_auto_approved`] ?? 0
}

/**
 * One band's count over the given rows, in one metric; `'total'` adds up
 * every band. One row gives a cell, a language's rows give its totals row.
 */
export function countOf(
  rows: readonly JobAnalysis[],
  band: string,
  metric: AnalysisMetric,
): AnalysisCount {
  const out: AnalysisCount = { total: 0, autoApproved: 0 }
  for (const r of rows) {
    if (band !== 'total') {
      addBand(out, r, band, metric)
      continue
    }
    for (const b of FIXED_BAND_IDS) addBand(out, r, b, metric)
    for (const f of r.fuzzy_bands ?? []) addBand(out, r, `${FUZZY_PREFIX}${f.min}`, metric)
  }
  return out
}

/** The rows grouped by target language, in the order the languages first appear. */
export function rowsByLanguage(rows: readonly JobAnalysis[]): [string, JobAnalysis[]][] {
  const out = new Map<string, JobAnalysis[]>()
  for (const r of rows) {
    const list = out.get(r.target_language)
    if (list) list.push(r)
    else out.set(r.target_language, [r])
  }
  return [...out]
}
