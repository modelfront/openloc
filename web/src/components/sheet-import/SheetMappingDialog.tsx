import { useMemo, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { listLanguages } from '@/api'
import { langPickerProps, toLangOptions } from '@/components/lang-options'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { CheckboxField } from '@/components/ui/checkbox-field'
import { Combobox } from '@/components/ui/combobox'
import { DataTable, type ColumnDef } from '@/components/ui/data-table'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { FormField } from '@/components/ui/form-field'
import { Input } from '@/components/ui/input'
import type { SheetPreviewSheet } from '@/api/sheet-import'
import { queryKeys } from '@/lib/query-keys'
import {
  choicesFromSheet, choicesToMapping, fieldOptions, hasLanguage, mappingProblem, withField,
  type ColumnChoice, type SheetFieldSet, type SheetMappingWithSeparator,
} from './sheet-mapping'

/** The longest separator the import accepts. */
const SEPARATOR_MAX = 3
/** The width of a column of the preview table, in px. */
const PREVIEW_COLUMN_WIDTH = 180

export interface SheetMappingDialogProps<F extends string> {
  open: boolean
  fileName: string
  /** The server's reading of the file; kept while the dialog closes. */
  preview: { sheets: SheetPreviewSheet<F>[] } | null
  /** The language a column takes when the user makes it the source. */
  sourceLanguage: string
  importing: boolean
  onImport: (mapping: SheetMappingWithSeparator<F>) => void
  onCancel: () => void
  /** More choices of the import, under the columns and the first rows. */
  extra?: ReactNode
}

interface Setup<F extends string> {
  fields: SheetFieldSet<F>
  /** The prefix of every test id in the dialog. */
  testId: string
}

/**
 * The mapping step of a spreadsheet import (.xlsx or .csv): the user says
 * what each column holds, sees the first rows, then imports. The field set
 * says what a column can hold.
 */
export function SheetMappingDialog<F extends string>({ open, fileName, preview, ...props }: SheetMappingDialogProps<F> & Setup<F>) {
  return (
    // Stays open while the import runs, so a failed import keeps the choices.
    <Dialog open={open} keepOpen={props.importing} onOpenChange={o => { if (!o) props.onCancel() }}>
      <DialogContent className="sm:max-w-5xl" data-testid={`${props.testId}-mapping`}>
        {/* Keyed by the file, so a new pick starts from its own suggestion. */}
        {preview && <MappingBody key={fileName} fileName={fileName} sheets={preview.sheets} {...props} />}
      </DialogContent>
    </Dialog>
  )
}

function MappingBody<F extends string>({
  fileName, sheets, sourceLanguage, importing, onImport, onCancel, extra, fields, testId,
}: Omit<SheetMappingDialogProps<F>, 'open' | 'preview'> & Setup<F> & { sheets: SheetPreviewSheet<F>[] }) {
  const { data: languages } = useQuery({ queryKey: queryKeys.languages.all, queryFn: listLanguages })
  const langOptions = useMemo(() => toLangOptions(languages ?? []), [languages])

  const [sheet, setSheet] = useState<SheetPreviewSheet<F>>(sheets[0])
  const [headerRow, setHeaderRow] = useState(sheet.suggested.header_row)
  const [separator, setSeparator] = useState('')
  const [choices, setChoices] = useState<ColumnChoice<F>[]>(() => choicesFromSheet(sheet))

  const pickSheet = (name: string) => {
    const next = sheets.find(s => s.name === name)
    if (!next) return
    setSheet(next)
    setHeaderRow(next.suggested.header_row)
    setChoices(choicesFromSheet(next))
  }
  const setChoice = (letter: string, change: (c: ColumnChoice<F>) => ColumnChoice<F>) =>
    setChoices(all => all.map(c => (c.letter === letter ? change(c) : c)))

  const rows = headerRow ? sheet.rows.slice(1) : sheet.rows
  const problem = mappingProblem(fields, choices)

  return (
    <>
      <DialogHeader>
        <DialogTitle>Map the columns</DialogTitle>
        <DialogDescription>
          {fileName}: choose what each column holds. {fields.rowHint}
        </DialogDescription>
      </DialogHeader>

      <div className="-mx-1 max-h-[60vh] space-y-4 overflow-y-auto px-1">
        {(sheets.length > 1 || fields.separator) && (
          <div className="grid gap-3 sm:grid-cols-2">
            {sheets.length > 1 && (
              <FormField label="Sheet">
                <Combobox
                  value={sheet.name}
                  onChange={pickSheet}
                  options={sheets.map(s => ({ value: s.name, label: s.name }))}
                  disabled={importing}
                  aria-label="Sheet"
                  data-testid={`${testId}-sheet`}
                />
              </FormField>
            )}
            {fields.separator && (
              <FormField label="Split terms by">
                <Input
                  value={separator}
                  onChange={e => setSeparator(e.target.value)}
                  maxLength={SEPARATOR_MAX}
                  disabled={importing}
                  placeholder="For example ;"
                  aria-label="Split terms by"
                  data-testid={`${testId}-separator`}
                />
                <p className="mt-1 text-xs text-muted-foreground">
                  For cells that list several terms, such as “car; automobile”. Leave it empty when each cell holds one term.
                </p>
              </FormField>
            )}
          </div>
        )}
        <CheckboxField
          checked={headerRow}
          onChange={setHeaderRow}
          disabled={importing}
          label="First row is a header"
          description="The first row names the columns and is not imported."
          data-testid={`${testId}-header-row`}
        />

        {sheet.more_columns && (
          <Alert tone="warning" data-testid={`${testId}-more-columns`}>
            This sheet has more than {sheet.columns.length} columns. Only the first {sheet.columns.length} can be imported.
          </Alert>
        )}

        <div className="grid gap-2" data-testid={`${testId}-columns`}>
          {choices.map((choice, i) => (
            <ColumnRow
              key={choice.letter}
              choice={choice}
              fields={fields}
              testId={testId}
              showTitle={headerRow}
              sample={rows.map(r => r[i]).find(Boolean) ?? ''}
              langOptions={langOptions}
              disabled={importing}
              onField={field => setChoice(choice.letter, c => withField(fields, c, field, sourceLanguage))}
              onLanguage={language => setChoice(choice.letter, c => ({ ...c, language }))}
            />
          ))}
        </div>

        <FormField label="First rows">
          <PreviewTable sheet={sheet} rows={rows} headerRow={headerRow} />
        </FormField>
        {extra}
      </div>

      {problem && <Alert tone="error" data-testid={`${testId}-problem`}>{problem}</Alert>}

      <DialogFooter>
        <Button variant="outline" onClick={onCancel} disabled={importing}>Cancel</Button>
        <Button
          onClick={() => onImport(choicesToMapping(fields, choices, { sheet: sheet.name, headerRow, separator }))}
          loading={importing}
          disabled={problem !== null}
          disabledReason={problem ?? undefined}
          data-testid={`${testId}-submit`}
        >
          Import
        </Button>
      </DialogFooter>
    </>
  )
}

/** One column of the file: its letter, heading and first value, then what it
 *  holds and, for the source or a target, its language. */
function ColumnRow<F extends string>({ choice, fields, testId, showTitle, sample, langOptions, disabled, onField, onLanguage }: {
  choice: ColumnChoice<F>
  fields: SheetFieldSet<F>
  testId: string
  showTitle: boolean
  sample: string
  langOptions: ReturnType<typeof toLangOptions>
  disabled: boolean
  onField: (field: ColumnChoice<F>['field']) => void
  onLanguage: (language: string) => void
}) {
  const name = showTitle && choice.title ? choice.title : `Column ${choice.letter}`
  const options = useMemo(() => fieldOptions(fields), [fields])
  return (
    <div
      className="grid grid-cols-[2rem_minmax(0,1fr)_auto] items-center gap-2 max-md:grid-cols-[2rem_minmax(0,1fr)] max-md:items-start"
      data-testid={`${testId}-column-${choice.letter}`}
    >
      <span className="font-mono text-xs text-muted-foreground">{choice.letter}</span>
      <div className="min-w-0">
        <div className="truncate text-sm">{name}</div>
        {sample && <div className="truncate text-xs text-muted-foreground">{sample}</div>}
      </div>
      {/* The pickers keep fixed widths, so the rows line up. Below md they
          move under the name, which then has the row's width to itself. */}
      <div className="grid grid-cols-[11rem_17rem] gap-2 max-md:col-start-2 max-md:grid-cols-2">
        <Combobox
          value={choice.field}
          onChange={value => onField(value as ColumnChoice<F>['field'])}
          options={options}
          searchable={false}
          disabled={disabled}
          aria-label={`What column ${choice.letter} holds`}
          data-testid={`${testId}-field-${choice.letter}`}
        />
        {hasLanguage(fields, choice.field) && (
          <Combobox
            {...langPickerProps}
            value={choice.language}
            onChange={onLanguage}
            options={langOptions}
            disabled={disabled}
            placeholder="Language"
            aria-label={`Language of column ${choice.letter}`}
            data-testid={`${testId}-language-${choice.letter}`}
          />
        )}
      </div>
    </div>
  )
}

/** The first rows of the sheet as they are in the file. */
function PreviewTable<F extends string>({ sheet, rows, headerRow }: { sheet: SheetPreviewSheet<F>; rows: string[][]; headerRow: boolean }) {
  const columns = useMemo<ColumnDef<string[]>[]>(() => sheet.columns.map((column, i) => ({
    id: column.letter,
    header: headerRow && column.title ? `${column.letter} · ${column.title}` : column.letter,
    size: PREVIEW_COLUMN_WIDTH,
    cell: ({ row }) => <span className="block truncate">{row.original[i]}</span>,
  })), [sheet, headerRow])
  return <DataTable columns={columns} data={rows} className="overflow-x-auto" emptyMessage="The sheet has no rows under the header." />
}
