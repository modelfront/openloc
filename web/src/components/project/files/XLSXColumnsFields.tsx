// What to translate in an Excel workbook without language codes in row 1:
// one collapsed row per sheet with its choice as a summary; open, it has the
// columns to translate (none: every text cell of the sheet) and the header
// row. Shared by the upload dialog and the New project wizard's Excel columns.

import { useId, useMemo, useState } from 'react'

import type { XLSXColumnInfo, XLSXInspection, XLSXSheetInfo } from '@/api'
import { columnLabel, sheetColumns, sheetSummary, type SheetChoice } from '@/lib/xlsx-columns'
import { targetColumnLabel } from '@/lib/filter-options'
import { CheckboxField } from '@/components/ui/checkbox-field'
import { Combobox, MultiCombobox, type ComboboxOption } from '@/components/ui/combobox'
import { DisclosureToggle } from '@/components/ui/disclosure-toggle'
import { FormField } from '@/components/ui/form-field'
import { TextLink } from '@/components/ui/text-link'

interface Props {
  inspection: XLSXInspection
  choices: SheetChoice[]
  onChange: (choices: SheetChoice[]) => void
  /** Prefixes the rows' test ids, to tell several workbooks apart. */
  testId?: string
}

export function XLSXColumnsFields({ inspection, choices, onChange, testId = 'xlsx' }: Props) {
  const update = (name: string, patch: Partial<SheetChoice>) =>
    onChange(choices.map(c => (c.name === name ? { ...c, ...patch } : c)))
  return (
    <ul className="divide-y divide-gray-200 rounded-lg border border-gray-200 dark:divide-gray-800 dark:border-gray-800">
      {choices.map(c => (
        <SheetRow
          key={c.name}
          choice={c}
          sheet={inspection.sheets.find(s => s.name === c.name)}
          // A single sheet is always translated.
          canLeaveOut={choices.length > 1}
          onChange={patch => update(c.name, patch)}
          testId={`${testId}-sheet-${c.name}`}
        />
      ))}
    </ul>
  )
}

interface SheetRowProps {
  choice: SheetChoice
  sheet: XLSXSheetInfo | undefined
  canLeaveOut: boolean
  onChange: (patch: Partial<SheetChoice>) => void
  testId: string
}

function SheetRow({ choice: c, sheet, canLeaveOut, onChange, testId }: SheetRowProps) {
  const [open, setOpen] = useState(false)
  const bodyId = useId()
  // A chosen column the inspection did not list is still offered, so its
  // field shows it instead of falling back to "None".
  const allColumns = useMemo(
    () => sheetColumns(sheet, [...c.columns, c.context_column, c.limit_column].filter(Boolean)),
    [sheet, c.columns, c.context_column, c.limit_column],
  )
  // The context and character limit columns are never translated: the columns
  // to translate and Select all leave them out, and each of the two offers
  // only the columns that are neither translated nor the other one. Its own
  // value is always offered, so a typed letter that clashes shows in its field
  // beside the error that names it.
  const columns = useMemo(
    () => allColumns.filter(col => col.letter !== c.context_column && col.letter !== c.limit_column),
    [allColumns, c.context_column, c.limit_column],
  )
  const toOption = (col: XLSXColumnInfo): ComboboxOption => ({ value: col.letter, label: columnLabel(col), shortLabel: col.letter })
  const options: ComboboxOption[] = useMemo(() => columns.map(toOption), [columns])
  const [contextOptions, limitOptions] = useMemo(() => {
    const offer = (own: string, other: string): ComboboxOption[] => [
      { value: '', label: 'None' },
      ...allColumns.filter(col => col.letter === own || (col.letter !== other && !c.columns.includes(col.letter))).map(toOption),
    ]
    return [offer(c.context_column, c.limit_column), offer(c.limit_column, c.context_column)]
  }, [allColumns, c.columns, c.context_column, c.limit_column])
  const count = columns.length
  const multilingual = c.target_columns.length > 0
  // Select all picks every column the sheet offers; once all are picked, Clear
  // empties the field, which translates the whole sheet.
  const allPicked = count > 0 && c.columns.length >= count
  const selectAll = count > 1 && (
    <TextLink
      onClick={() => onChange({ columns: allPicked ? [] : columns.map(col => col.letter) })}
      data-testid={`${testId}-select-all`}
    >
      {allPicked ? 'Clear' : 'Select all'}
    </TextLink>
  )

  return (
    <li className="px-3 py-2" data-testid={testId}>
      <div className="flex items-center gap-2">
        {canLeaveOut && (
          <input
            type="checkbox"
            checked={c.included}
            onChange={e => onChange({ included: e.target.checked })}
            className="size-3.5 cursor-pointer accent-primary"
            aria-label={`Translate sheet ${c.name}`}
            data-testid={`${testId}-include`}
          />
        )}
        <DisclosureToggle
          variant="row"
          open={open && c.included}
          onToggle={() => setOpen(o => !o)}
          disabled={!c.included}
          controls={bodyId}
          summary={sheetSummary(c, count)}
          data-testid={`${testId}-toggle`}
        >
          {c.name}
        </DisclosureToggle>
      </div>
      {open && c.included && (
        <div id={bodyId} className="mt-2 space-y-2 pl-6">
          <FormField label={multilingual ? 'Source column' : 'Columns to translate'} action={(!multilingual && selectAll) || undefined}>
            <MultiCombobox
              options={options}
              className="w-full"
              value={c.columns}
              onChange={columns => onChange({ columns })}
              placeholder="Whole sheet"
              aria-label={`Columns to translate on sheet ${c.name}`}
              data-testid={`${testId}-columns`}
            />
          </FormField>
          {multilingual && (
            <p className="text-xs text-muted-foreground" data-testid={`${testId}-targets`}>
              The file configuration writes each language into its own column and keeps the source text:{' '}
              {c.target_columns.map(t => targetColumnLabel(t, ' in ')).join(', ')}.
            </p>
          )}
          <FormField label="Context column">
            <Combobox
              options={contextOptions}
              className="w-full"
              value={c.context_column}
              onChange={context_column => onChange({ context_column })}
              placeholder="None"
              aria-label={`Context column on sheet ${c.name}`}
              data-testid={`${testId}-context-column`}
            />
            <p className="mt-1 text-xs text-muted-foreground">Each cell describes the text in its row and is never translated.</p>
          </FormField>
          <FormField label="Character limit column">
            <Combobox
              options={limitOptions}
              className="w-full"
              value={c.limit_column}
              onChange={limit_column => onChange({ limit_column })}
              onCreateOption={text => onChange({ limit_column: text.trim().toUpperCase() })}
              createOptionLabel={'Use "{}"'}
              searchPlaceholder="Search or type a column letter"
              placeholder="None"
              aria-label={`Character limit column on sheet ${c.name}`}
              data-testid={`${testId}-limit-column`}
            />
            <p className="mt-1 text-xs text-muted-foreground">
              Each cell holds the most characters the translation of its row may have and is never translated.
            </p>
          </FormField>
          <CheckboxField
            size="compact"
            checked={c.header_row}
            onChange={header_row => onChange({ header_row })}
            label="Row 1 is a header"
            description="Its cells are column titles, not text to translate."
          />
        </div>
      )}
    </li>
  )
}
