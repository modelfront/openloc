import type { TermSheetField } from '@/api/terminology'
import type { SheetFieldSet } from '@/components/sheet-import/sheet-mapping'

/** What a column of a glossary spreadsheet can hold. One row is one concept. */
export const TERM_SHEET_FIELDS: SheetFieldSet<TermSheetField> = {
  labels: {
    ignore: 'Ignore',
    source_term: 'Source term',
    target_term: 'Target term',
    part_of_speech: 'Part of speech',
    definition: 'Definition',
    example: 'Example',
    domain: 'Domain',
    notes: 'Notes',
    status: 'Status',
  },
  source: 'source_term',
  target: 'target_term',
  sourceNoun: 'the source term',
  targetNoun: 'a target term',
  rowHint: 'One row becomes one concept.',
  separator: true,
}
