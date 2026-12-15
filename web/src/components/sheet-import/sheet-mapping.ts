import type { SheetMapping, SheetPreviewSheet } from '@/api/sheet-import'

/** What an import can read from a column, and the words the dialog uses for
 *  it. `source` and `target` are the two fields that carry a language. */
export interface SheetFieldSet<F extends string> {
  /** Every field with its label; the dialog lists them in this order. */
  labels: Record<F | 'ignore', string>
  source: F
  target: F
  /** How the problems name them: "the source term", "a target term". */
  sourceNoun: string
  targetNoun: string
  /** What one row of the file becomes, as a sentence. */
  rowHint: string
  /** The dialog asks how to split a cell that lists several terms. */
  separator: boolean
}

/** What the user picked for one column of the file. */
export interface ColumnChoice<F extends string> {
  letter: string
  /** The column's text in the first row. */
  title: string
  field: F | 'ignore'
  /** The language of a source or target column; '' while not picked. */
  language: string
}

export const fieldOptions = <F extends string>(fields: SheetFieldSet<F>) =>
  (Object.keys(fields.labels) as (F | 'ignore')[]).map(value => ({ value, label: fields.labels[value] }))

export const hasLanguage = <F extends string>(fields: SheetFieldSet<F>, field: F | 'ignore') =>
  field === fields.source || field === fields.target

/** One choice per column of the sheet, from the server's suggestion. */
export function choicesFromSheet<F extends string>(sheet: SheetPreviewSheet<F>): ColumnChoice<F>[] {
  const suggested = new Map(sheet.suggested.columns.map(c => [c.column, c]))
  return sheet.columns.map(({ letter, title }) => {
    const guess = suggested.get(letter)
    return { letter, title, field: guess?.field ?? 'ignore', language: guess?.language ?? '' }
  })
}

/** A change of what a column holds: the source takes the source language, a
 *  new target starts without one, and any other column drops its language. */
export function withField<F extends string>(
  fields: SheetFieldSet<F>, choice: ColumnChoice<F>, field: F | 'ignore', sourceLanguage: string,
): ColumnChoice<F> {
  if (field === fields.source) return { ...choice, field, language: sourceLanguage }
  if (field === fields.target) return { ...choice, field, language: choice.field === fields.target ? choice.language : '' }
  return { ...choice, field, language: '' }
}

/** Why the choices cannot be imported yet, or null when they can. */
export function mappingProblem<F extends string>(fields: SheetFieldSet<F>, choices: ColumnChoice<F>[]): string | null {
  const sources = choices.filter(c => c.field === fields.source)
  const targets = choices.filter(c => c.field === fields.target)
  if (sources.length === 0) return `Choose the column that holds ${fields.sourceNoun}.`
  if (sources.length > 1) return `Only one column can hold ${fields.sourceNoun}.`
  if (targets.length === 0) return `Choose at least one column that holds ${fields.targetNoun}.`
  for (const c of [...sources, ...targets]) {
    if (!c.language) return `Choose the language of column ${c.letter}.`
  }
  const sameAsSource = targets.find(c => c.language === sources[0].language)
  if (sameAsSource) return `Column ${sameAsSource.letter} has the same language as ${fields.sourceNoun}.`
  const seen = new Set<string>()
  for (const c of choices) {
    if (c.field === 'ignore' || hasLanguage(fields, c.field)) continue
    if (seen.has(c.field)) return `Only one column can hold the ${fields.labels[c.field].toLowerCase()}.`
    seen.add(c.field)
  }
  return null
}

/** A mapping with the term separator, which only a field set with a separator
 *  sends. */
export type SheetMappingWithSeparator<F extends string> = SheetMapping<F> & { term_separator?: string }

/** The mapping the import route takes. Ignored columns are left out. */
export function choicesToMapping<F extends string>(
  fields: SheetFieldSet<F>, choices: ColumnChoice<F>[], opts: { sheet: string; headerRow: boolean; separator: string },
): SheetMappingWithSeparator<F> {
  const separator = fields.separator ? opts.separator.trim() : ''
  return {
    ...(opts.sheet ? { sheet: opts.sheet } : {}),
    header_row: opts.headerRow,
    ...(separator ? { term_separator: separator } : {}),
    columns: choices.flatMap(c => {
      if (c.field === 'ignore') return []
      return [{ column: c.letter, field: c.field, ...(hasLanguage(fields, c.field) ? { language: c.language } : {}) }]
    }),
  }
}
