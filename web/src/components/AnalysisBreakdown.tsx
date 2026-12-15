// AnalysisBreakdown — the per-(target_language, file) tables shown in an
// opened row of ProjectAnalysesTab, one metric at a time. Pure: takes the
// breakdown rows and adds a totals row per language.

import { memo, useMemo } from 'react'
import { analysisBands, countOf, rowsByLanguage, type AnalysisBand, type AnalysisMetric, type JobAnalysis } from '../api/analyses'
import { weightLabel, type AnalysisBandsSetup } from '@/lib/analysis-bands'
import { LanguagePair } from '@/components/ui/language-code'
import { ColumnResizeHandle } from '@/components/ui/column-resize-handle'
import { EditableTitle } from '@/components/list/EditableTitle'
import { usePanelResize } from '../hooks/usePanelResize'
import { Hint } from '@/components/ui/tooltip'
import { AnalysisCountText } from './AnalysisCountText'

interface Props {
  rows: JobAnalysis[]
  metric: AnalysisMetric
  /** The analysis's source language, for each table's "EN → DE" heading. */
  sourceLanguage: string
  /** The weights the analysis ran with; with weighted words, a Weight row under the header names each band's. */
  weights?: AnalysisBandsSetup | null
}

// The file column starts narrow enough that every table fits its frame; the
// user can drag it wider (one width for every language table, remembered in
// this browser), and only then does the table scroll sideways. Each number
// column keeps a floor so a wide file column pushes the table out instead of
// crushing the counts.
export const FILE_COLUMN_DEFAULT = 200
export const NUMBER_COLUMN_MIN = 84

export default function AnalysisBreakdown({ rows, metric, sourceLanguage, weights }: Props) {
  const fileColumn = usePanelResize({
    storageKey: 'analysis-file-column-width',
    min: 120,
    max: 900,
    fallback: FILE_COLUMN_DEFAULT,
    label: 'Resize file column',
    edge: 'right',
  })

  // Grouped by target_language so each language gets its own table + totals
  // row. Memoized so a column resize leaves every table body untouched.
  const byLang = useMemo(() => rowsByLanguage(rows), [rows])
  const bands = useMemo(() => analysisBands(rows), [rows])
  // Every band, plus Total.
  const numberColumns = bands.length + 1

  if (rows.length === 0) {
    return (
      <p className="text-sm text-gray-500">
        No breakdown rows. The worker may still be running, or every job in the analysis had zero
        segments.
      </p>
    )
  }

  return (
    <div className="space-y-6">
      {byLang.map(([lang, langRows]) => (
        <div key={lang}>
          <h4 className="mb-2 text-gray-700 dark:text-gray-300">
            <LanguagePair source={sourceLanguage} targets={lang} />
          </h4>
          <div className="overflow-x-auto rounded-md border border-gray-200 bg-card dark:border-gray-800">
            <table
              className="w-full table-fixed text-xs"
              style={{ minWidth: fileColumn.width + numberColumns * NUMBER_COLUMN_MIN }}
            >
              <colgroup>
                <col style={{ width: fileColumn.width }} />
                {Array.from({ length: numberColumns }, (_, i) => <col key={i} />)}
              </colgroup>
              <thead className="bg-muted text-left font-medium uppercase text-gray-500 dark:text-gray-400">
                <tr>
                  <th className="px-3 py-2 sticky left-0 z-10 bg-muted font-medium border-r border-gray-200 dark:border-gray-800">
                    File
                    <Hint label="Drag to resize, double-click to reset">
                      <ColumnResizeHandle
                        variant="grip"
                        active={fileColumn.isResizing}
                        {...fileColumn.separatorProps}
                      />
                    </Hint>
                  </th>
                  {bands.map(b => (
                    <th key={b.id} className="px-2 py-2 text-right font-medium">{b.label}</th>
                  ))}
                  <th className="px-2 py-2 text-right font-medium border-l border-gray-200 dark:border-gray-800">Total</th>
                </tr>
                {metric === 'weighted_words' && weights && (
                  <tr className="border-t border-gray-200 normal-case dark:border-gray-800" data-testid="analysis-weight-row">
                    <th className="px-3 py-1.5 sticky left-0 z-10 bg-muted font-normal border-r border-gray-200 dark:border-gray-800">Weight</th>
                    {bands.map(b => (
                      <th key={b.id} className="whitespace-nowrap px-2 py-1.5 text-right font-normal" data-testid={`analysis-weight-${b.id}`}>
                        {weightLabel(weights, b.id)}
                      </th>
                    ))}
                    <th className="border-l border-gray-200 dark:border-gray-800" />
                  </tr>
                )}
              </thead>
              <LanguageBody rows={langRows} bands={bands} metric={metric} />
            </table>
          </div>
        </div>
      ))}
    </div>
  )
}

// One language's rows and totals. It never sees the file column's width, so
// dragging the column re-renders the column widths, not thousands of cells.
const LanguageBody = memo(function LanguageBody({ rows, bands, metric }: {
  rows: JobAnalysis[]
  bands: AnalysisBand[]
  metric: AnalysisMetric
}) {
  return (
    <tbody>
      {rows.map(r => (
        <tr key={r.id} className="border-t border-gray-100 dark:border-gray-800">
          <td className="px-3 py-2 sticky left-0 bg-card text-gray-900 dark:text-gray-100 border-r border-gray-200 dark:border-gray-800">
            <span className="flex min-w-0 items-center gap-1">
              <EditableTitle name={r.job_name_snapshot} canEdit={false} />
              {r.job_id === null && <span className="shrink-0 text-gray-400">(deleted)</span>}
            </span>
          </td>
          {bands.map(b => (
            <td key={b.id} className="px-2 py-2 text-right tabular-nums">
              <AnalysisCountText count={countOf([r], b.id, metric)} />
            </td>
          ))}
          {/* Row total — every band (the file's total wordcount). */}
          <td className="px-2 py-2 text-right tabular-nums font-semibold border-l border-gray-200 dark:border-gray-800">
            <AnalysisCountText count={countOf([r], 'total', metric)} />
          </td>
        </tr>
      ))}
      {/* Per-language totals row */}
      <tr className="border-t border-gray-200 dark:border-gray-800 font-semibold bg-muted">
        <td className="px-3 py-2 sticky left-0 bg-inherit border-r border-gray-200 dark:border-gray-800">Total</td>
        {bands.map(b => (
          <td key={b.id} className="px-2 py-2 text-right tabular-nums">
            <AnalysisCountText count={countOf(rows, b.id, metric)} />
          </td>
        ))}
        {/* Grand total — every band across all files. */}
        <td className="px-2 py-2 text-right tabular-nums border-l border-gray-200 dark:border-gray-800">
          <AnalysisCountText count={countOf(rows, 'total', metric)} />
        </td>
      </tr>
    </tbody>
  )
})

