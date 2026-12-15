import type { TMSheetField } from '@/api/tms'
import type { SheetFieldSet } from '@/components/sheet-import/sheet-mapping'

/** What a column of a spreadsheet imported into a TM can hold. Each filled
 *  target cell becomes one entry. */
export const TM_SHEET_FIELDS: SheetFieldSet<TMSheetField> = {
  labels: {
    ignore: 'Ignore',
    source: 'Source',
    target: 'Target',
  },
  source: 'source',
  target: 'target',
  sourceNoun: 'the source text',
  targetNoun: 'a translation',
  rowHint: 'Each filled target cell becomes one TM entry.',
  separator: false,
}
