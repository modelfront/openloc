import { useState } from 'react'

import { inspectXLSX, type XLSXInspection } from '@/api'
import type { LayoutAnswer } from '@/hooks/useUploadQueue'
import { useFilterProfiles } from '@/hooks/useFilterProfiles'
import { useOnChange } from '@/hooks/useOnChange'
import { useUploadInspections } from '@/hooks/useUploadInspections'
import { queryKeys } from '@/lib/query-keys'
import { NO_SHEET, choicesToLayout, isXLSXFile, layoutProblem, sheetChoices, type SheetChoice } from '@/lib/xlsx-columns'

export interface XLSXUploadEntry {
  file: File
  /** Stable per file of the batch, for keys and test ids. */
  key: string
  /** Still being read, or waiting for the workbook before it. */
  pending: boolean
  /** The read failed for a reason other than the workbook: worth another try. */
  failed: boolean
  error: unknown
  retry: () => void
  inspection: XLSXInspection | undefined
  /** Null when the workbook asks nothing: bilingual, no text, or refused. */
  choices: SheetChoice[] | null
  setChoices: (choices: SheetChoice[]) => void
}

/**
 * The Excel part of an upload dialog: reads each .xlsx of the batch and holds
 * what to translate in it, starting from the suggestion. `answers` is what
 * the upload queue takes as `layouts`. A workbook the server refuses asks
 * nothing: its upload reports the problem. Any other failed read holds the
 * upload until a retry succeeds. `filterProfileOf` names the filter profile
 * the uploader picked for a workbook, if any: the suggestion comes from that
 * profile's Excel rules.
 */
export function useXLSXUploadChoices(
  projectId: number,
  files: File[],
  enabled: boolean,
  filterProfileOf: (file: File) => number | undefined = () => undefined,
) {
  const { endings } = useFilterProfiles()
  const { inspections, batch } = useUploadInspections(
    projectId, files.filter(f => isXLSXFile(f, endings)), enabled, filterProfileOf, queryKeys.xlsxInspect.byFile, inspectXLSX,
  )
  const [edits, setEdits] = useState<Record<string, SheetChoice[]>>({})
  // Each opening starts from the suggestions. Keyed on the files' names, not
  // the array: a closed dialog passes a fresh empty one on every render.
  useOnChange([batch, enabled], () => setEdits({}))

  const entries: XLSXUploadEntry[] = inspections.map(({ data: inspection, readKey, ...read }) => {
    const suggested = inspection && !inspection.bilingual ? inspection.suggested_layout : undefined
    return {
      ...read,
      inspection,
      // Edits belong to one reading: a new profile starts from its suggestion.
      choices: suggested ? edits[readKey] ?? sheetChoices(inspection!, suggested) : null,
      setChoices: choices => setEdits(prev => ({ ...prev, [readKey]: choices })),
    }
  })

  const pending = entries.some(e => e.pending)
  const failed = entries.find(e => e.failed)
  const unchosen = entries
    .map(e => ({ name: e.file.name, problem: e.choices ? layoutProblem(e.choices) : null }))
    .find(e => e.problem !== null)
  /** A choice the uploader still has to make; a failed read shows in its own entry. */
  const problem = !unchosen ? null : unchosen.problem === NO_SHEET
    ? `Choose at least one sheet to translate in ${unchosen.name}.`
    : `${unchosen.name}: ${unchosen.problem}`
  /** Why the upload is held, or null when it may go. */
  const hold = pending
    ? 'Reading the Excel files…'
    : failed ? `Could not read ${failed.file.name}. Retry it, or cancel.` : problem
  const answers = () => new Map<File, LayoutAnswer>(entries.map(e => [e.file, e.choices ? choicesToLayout(e.choices) : null]))

  return { entries, problem, hold, answers }
}
