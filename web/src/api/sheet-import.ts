/** The shapes the spreadsheet imports share: a glossary and a TM each name
 *  their own fields. */

/** One mapped column of a spreadsheet import. */
export interface SheetColumnMapping<F extends string> {
  /** The column letter: "A", "B", ... */
  column: string
  field: F
  /** The language of a source or target column. */
  language?: string
}

/** How to read a spreadsheet. Columns it does not name are not read. */
export interface SheetMapping<F extends string> {
  sheet?: string
  header_row: boolean
  columns: SheetColumnMapping<F>[]
}

/** One sheet as the server's preview reads it. */
export interface SheetPreviewSheet<F extends string> {
  /** Empty for a CSV. */
  name: string
  columns: { letter: string; title: string }[]
  /** The first rows, the first one included, each as long as `columns`. */
  rows: string[][]
  /** The sheet is wider than `columns`. */
  more_columns: boolean
  suggested: SheetMapping<F>
}
