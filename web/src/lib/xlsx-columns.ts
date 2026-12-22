// Helpers for choosing what to translate in an Excel workbook without
// language codes in row 1. The backend repeats the checks
// (internal/parser/xlsx_layout.go).

import { ApiError, type XLSXColumnInfo, type XLSXInspection, type XLSXLayout, type XLSXSheetInfo, type XLSXTargetColumn } from '@/api'
import { filterFormatOfFilename, type FileEndings } from './filter-formats'
import { contextColumnProblem, limitColumnProblem, targetColumnLabel, targetColumnsProblem } from './filter-options'

/**
 * Whether an inspection failed because the server refused the workbook (a 4xx:
 * unreadable, not an .xlsx). Its upload then reports the problem itself. Any
 * other failure is the network's or the server's and is worth another try.
 */
export function inspectRefused(err: unknown): boolean {
  return err instanceof ApiError && err.status >= 400 && err.status < 500
}

/** Whether a picked file is an Excel workbook the upload may ask about: an
 *  .xlsx, or an ending an Excel configuration of the org names. */
export function isXLSXFile(file: File, endings?: FileEndings): boolean {
  return filterFormatOfFilename(file.name, endings) === 'xlsx'
}

/** "A" → 1, "AA" → 27; 0 for anything that is not a column. */
export function columnNumber(letter: string): number {
  if (!/^[A-Z]{1,3}$/.test(letter)) return 0
  let n = 0
  for (const c of letter) n = n * 26 + (c.charCodeAt(0) - 64)
  return n
}

/** Longest row 1 text shown after a column letter. */
const LABEL_TEXT_MAX = 30

/** "B (English)": the letter, then the column's text in row 1 when it has any. */
export function columnLabel({ letter, title }: XLSXColumnInfo): string {
  const text = (title ?? '').trim()
  if (!text) return letter
  return `${letter} (${text.length > LABEL_TEXT_MAX ? `${text.slice(0, LABEL_TEXT_MAX)}…` : text})`
}

/**
 * The columns a sheet offers, left to right: those that hold text, and any
 * already chosen. Empty columns are never offered, so a stray value far to
 * the right adds nothing.
 */
export function sheetColumns(sheet: XLSXSheetInfo | undefined, chosen: string[] = []): XLSXColumnInfo[] {
  const cols = [...(sheet?.columns ?? [])]
  const have = new Set(cols.map(c => c.letter))
  for (const letter of chosen) if (!have.has(letter)) cols.push({ letter })
  return cols.sort((a, b) => columnNumber(a.letter) - columnNumber(b.letter))
}

/**
 * One sheet's choices. No columns means every text cell of the sheet. Target
 * columns come from the Excel filter profile and are kept as they are.
 */
export interface SheetChoice {
  name: string
  header_row: boolean
  columns: string[]
  target_columns: XLSXTargetColumn[]
  /** The column whose cell is its row's context; '' for none. */
  context_column: string
  /** The column whose cell is the most characters its row's translation may have; '' for none. */
  limit_column: string
  included: boolean
}

/**
 * The sheets on offer, in workbook order: those of `initial` (the stored
 * layout or the suggestion) included, any other suggested sheet left out.
 */
export function sheetChoices(inspection: XLSXInspection, initial: XLSXLayout): SheetChoice[] {
  const chosen = new Map(initial.sheets.map(s => [s.name, s]))
  const suggested = new Map((inspection.suggested_layout?.sheets ?? []).map(s => [s.name, s]))
  const out: SheetChoice[] = []
  for (const { name } of inspection.sheets) {
    const base = chosen.get(name) ?? suggested.get(name)
    if (!base) continue
    out.push({
      name, header_row: base.header_row ?? false, columns: base.columns ?? [], target_columns: base.target_columns ?? [],
      context_column: base.context_column ?? '', limit_column: base.limit_column ?? '', included: chosen.has(name),
    })
  }
  return out
}

/** Column letters in sheet order. */
function sortColumns(columns: string[]): string[] {
  return [...columns].sort((a, b) => columnNumber(a) - columnNumber(b))
}

/** A collapsed sheet's one-line summary; `offered` is the sheet's column count. */
export function sheetSummary(c: SheetChoice, offered: number): string {
  if (!c.included) return 'Not translated'
  const context = c.context_column ? ` · context in ${c.context_column}` : ''
  const limit = c.limit_column ? ` · limit in ${c.limit_column}` : ''
  const info = `${context}${limit}`
  if (c.columns.length === 0) return `Whole sheet${info}`
  const targets = c.target_columns.length
    ? ` · translations in ${c.target_columns.map(t => targetColumnLabel(t)).join(', ')}`
    : ''
  if (offered > 1 && c.columns.length >= offered) return `All columns${targets}${info}`
  return `${c.columns.length === 1 ? 'Column' : 'Columns'} ${sortColumns(c.columns).join(', ')}${targets}${info}`
}

/** layoutProblem's answer when no sheet is included. */
export const NO_SHEET = 'Choose at least one sheet to translate.'

/** The first problem with the choices, as a sentence; null when there is none. */
export function layoutProblem(choices: SheetChoice[]): string | null {
  if (!choices.some(c => c.included)) return NO_SHEET
  for (const c of choices) {
    const problem = c.included
      ? targetColumnsProblem(c.columns, c.target_columns)
        ?? contextColumnProblem(c.context_column, c.columns, c.target_columns)
        ?? limitColumnProblem(c.limit_column, c.context_column, c.columns, c.target_columns)
      : null
    if (problem) return `Sheet ${c.name}: ${problem}`
  }
  return null
}

/** The layout the choices make, columns in sheet order. */
export function choicesToLayout(choices: SheetChoice[]): XLSXLayout {
  return {
    sheets: choices.filter(c => c.included).map(({ name, header_row, columns, target_columns, context_column, limit_column }) => ({
      name, header_row,
      ...(columns.length > 0 && { columns: sortColumns(columns) }),
      ...(target_columns.length > 0 && { target_columns }),
      ...(context_column && { context_column }),
      ...(limit_column && { limit_column }),
    })),
  }
}
