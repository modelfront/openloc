// AnalysisFullTable — every count of an analysis in one table, for its Expand
// view: one row per file and target language, and under each band (and the
// Total) its segments, words and characters, each with its auto-approved part.
// The download carries the same numbers. Each language's rows end with its
// totals row, and with two languages or more a last row totals them all.
// Only the rows on screen are drawn, so a project with thousands of files
// stays fast.

import { useMemo } from 'react'
import type { ColumnDef } from '@tanstack/react-table'

import {
  ANALYSIS_METRICS,
  metricsFor,
  analysisBands,
  countOf,
  type AnalysisBand,
  type AnalysisMetric,
  rowsByLanguage,
  type AnalysisCount,
  type JobAnalysis,
} from '../api/analyses'
import { EditableTitle } from '@/components/list/EditableTitle'
import { LanguageCode } from '@/components/ui/language-code'
import { VirtualDataTable } from '@/components/ui/virtual-data-table'
import type { DataTableColumnMeta } from '@/components/ui/data-table'
import { weightLabel, type AnalysisBandsSetup } from '@/lib/analysis-bands'
import { cn } from '@/lib/utils'
import { AnalysisCountText } from './AnalysisCountText'

/** Every count of a totals row, keyed `<band or total>_<unit>`. */
type TotalCounts = Record<string, AnalysisCount>

/**
 * One table row: the weights the analysis ran with (first, while Weighted
 * words shows; each band's weight sits in its Weighted words column), a file in one target language, that language's totals, or
 * the totals of every language (`grand`, with no language of its own). A
 * totals row carries its counts, added up once when the rows are built: a
 * cell only reads them, so scrolling past the all-languages row never adds
 * up every file again.
 */
export type FullTableRow =
  | { kind: 'weight'; lang: ''; weights: AnalysisBandsSetup }
  | { kind: 'file'; lang: string; row: JobAnalysis }
  | { kind: 'total'; lang: string; counts: TotalCounts }
  | { kind: 'grand'; lang: ''; counts: TotalCounts }

const ALL_UNITS = ANALYSIS_METRICS.map(m => m.id)
const UNWEIGHTED_UNITS = metricsFor(false).map(m => m.id)

function totalCounts(rows: readonly JobAnalysis[], bands: readonly AnalysisBand[]): TotalCounts {
  const out: TotalCounts = {}
  for (const band of [...bands.map(b => b.id), 'total']) {
    for (const unit of ALL_UNITS) out[`${band}_${unit}`] = countOf(rows, band, unit)
  }
  return out
}

/**
 * The rows in table order: each language's files, then its totals; with two
 * languages or more, the totals of all of them last (with one, it would
 * repeat that language's row). `totals: false` leaves the files alone.
 */
export function fullTableRows(breakdowns: readonly JobAnalysis[], totals = true): FullTableRow[] {
  const bands = analysisBands(breakdowns)
  const byLanguage = rowsByLanguage(breakdowns)
  const rows: FullTableRow[] = byLanguage.flatMap(([lang, rows]) => [
    ...rows.map(row => ({ kind: 'file' as const, lang, row })),
    ...(totals ? [{ kind: 'total' as const, lang, counts: totalCounts(rows, bands) }] : []),
  ])
  if (totals && byLanguage.length > 1) rows.push({ kind: 'grand', lang: '', counts: totalCounts(breakdowns, bands) })
  return rows
}

// The language column sticks at `left-[240px]`, this width: a px offset,
// as the column's width is px (a rem one drifts at another root font size).
const FILE_WIDTH = 240
// The language column fits the longest code in the analysis: a code in
// `text-xs` monospace is about 7.5px a character, plus the cell's `px-2`.
const CODE_CHAR_WIDTH = 7.5
const LANGUAGE_PADDING = 16
const LANGUAGE_MIN_WIDTH = 40
// Fits "88,888 auto-approved" on one line: rows have a fixed height, so a
// wrapped line would be cut off.
const COUNT_WIDTH = 120
// Fits the "Weighted words" header on one line.
const WEIGHTED_WIDTH = 144
// A count and its auto-approved line, with the cell's padding.
const ROW_HEIGHT = 52

type Meta = DataTableColumnMeta<FullTableRow>
const meta = (className: string): Meta => ({ className })

// Sticky cells take the row's own background, so the counts scrolling under
// them stay hidden.
const STICKY = 'sticky z-[1] bg-inherit'
const GROUP_EDGE = 'border-l border-gray-200 dark:border-gray-700'
// The line after the sticky columns is a 1px strip drawn inside the last
// sticky cell. A border will not do: the table collapses its borders, and a
// collapsed border belongs to the table grid, so it stays behind when the
// sticky cell scrolls sideways.
const STICKY_EDGE = "after:absolute after:inset-y-0 after:right-0 after:w-px after:bg-gray-200 after:content-[''] dark:after:bg-gray-700"

// The first band draws no line on its left: the language column's strip is
// already there, and two lines side by side read as one thick one.
function countColumns(band: string, label: string, first: boolean, units: readonly AnalysisMetric[]): ColumnDef<FullTableRow> {
  const edge = first ? '' : GROUP_EDGE
  return {
    id: band,
    header: label,
    meta: meta(`text-center ${edge}`),
    columns: ANALYSIS_METRICS.filter(m => units.includes(m.id)).map((m, i) => ({
      id: `${band}_${m.id}`,
      header: m.label,
      size: m.id === 'weighted_words' ? WEIGHTED_WIDTH : COUNT_WIDTH,
      meta: meta(`whitespace-nowrap px-2 text-right tabular-nums ${i === 0 ? edge : ''} ${band === 'total' ? 'font-semibold' : ''}`),
      cell: ({ row: { original: r } }) => r.kind === 'weight'
        ? m.id === 'weighted_words' && band !== 'total' && <span data-testid={`analysis-full-weight-${band}`}>{weightLabel(r.weights, band)}</span>
        : <AnalysisCountText count={r.kind === 'file' ? countOf([r.row], band, m.id) : r.counts[`${band}_${m.id}`]} />,
    })),
  }
}

/** Width of the language column for these rows' codes. */
export function languageWidth(rows: readonly FullTableRow[]): number {
  const longest = rows.reduce((n, r) => Math.max(n, r.lang.length), 0)
  return Math.max(LANGUAGE_MIN_WIDTH, Math.ceil(longest * CODE_CHAR_WIDTH) + LANGUAGE_PADDING)
}

const columnsFor = (languageWidth: number, bands: readonly AnalysisBand[], units: readonly AnalysisMetric[]): ColumnDef<FullTableRow>[] => [
  {
    id: 'file',
    header: 'File',
    size: FILE_WIDTH,
    meta: meta(`${STICKY} left-0`),
    cell: ({ row: { original: r } }) => r.kind === 'weight' ? 'Weight' : r.kind === 'grand' ? 'Total, all languages' : r.kind === 'total' ? 'Total' : (
      <span className="flex min-w-0 items-center gap-1">
        <EditableTitle name={r.row.job_name_snapshot} canEdit={false} />
        {r.row.job_id == null && <span className="shrink-0 text-gray-400">(deleted)</span>}
      </span>
    ),
  },
  {
    id: 'language',
    // No visible name, the codes speak for themselves; screen readers still get one.
    header: () => <span className="sr-only">Language</span>,
    size: languageWidth,
    meta: meta(`${STICKY} ${STICKY_EDGE} left-[240px] px-2`),
    cell: ({ row: { original: r } }) => <LanguageCode code={r.lang} />,
  },
  ...bands.map((b, i) => countColumns(b.id, b.label, i === 0, units)),
  countColumns('total', 'Total', false, units),
]

const rowClass = (r: FullTableRow) => r.kind === 'file' ? 'bg-card' : r.kind === 'weight' ? 'bg-muted text-gray-500 dark:text-gray-400' : 'bg-muted font-semibold'

export function AnalysisFullTable({ breakdowns, units = UNWEIGHTED_UNITS, weights, showTotals = true, emptyMessage = 'No breakdown rows.', className }: {
  breakdowns: readonly JobAnalysis[]
  /** The Total rows, per language and of all languages; on by default. */
  showTotals?: boolean
  /** The units each band shows, in their fixed order; all three by default.
   *  Keep it stable between renders: a new array rebuilds the columns. */
  units?: readonly AnalysisMetric[]
  /** The weights the analysis ran with: a Weight row first while Weighted words shows. */
  weights?: AnalysisBandsSetup | null
  emptyMessage?: string
  className?: string
}) {
  const weightRow = weights != null && units.includes('weighted_words')
  const data = useMemo<FullTableRow[]>(() => {
    const rows = fullTableRows(breakdowns, showTotals)
    return weightRow && weights && rows.length > 0 ? [{ kind: 'weight', lang: '', weights }, ...rows] : rows
  }, [breakdowns, showTotals, weightRow, weights])
  const width = languageWidth(data)
  const bands = useMemo(() => analysisBands(breakdowns), [breakdowns])
  // Rebuilt only when the width, the bands or the units change (new columns
  // remount every cell), so callers pass a memoized `units`.
  const columns = useMemo(() => columnsFor(width, bands, units), [width, bands, units])
  return (
    <div className={cn('flex flex-col overflow-hidden rounded-md border border-gray-200 dark:border-gray-800', className)} data-testid="analysis-full-table">
      <VirtualDataTable
        columns={columns}
        data={data}
        estimateSize={ROW_HEIGHT}
        rowClassName={rowClass}
        scrollSideways
        emptyMessage={emptyMessage}
      />
    </div>
  )
}
