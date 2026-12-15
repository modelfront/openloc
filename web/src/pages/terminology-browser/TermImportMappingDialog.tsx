import type { TermSheetField, TermSheetMapping } from '@/api/terminology'
import { SheetMappingDialog, type SheetMappingDialogProps } from '@/components/sheet-import/SheetMappingDialog'
import { TERM_SHEET_FIELDS } from './term-import-mapping'

type Props = Omit<SheetMappingDialogProps<TermSheetField>, 'onImport'> & {
  onImport: (mapping: TermSheetMapping) => void
}

/** The mapping step of a glossary spreadsheet import: one row becomes one
 *  concept, and the source term takes the term base's source language. */
export function TermImportMappingDialog(props: Props) {
  return <SheetMappingDialog {...props} fields={TERM_SHEET_FIELDS} testId="term-import" />
}
