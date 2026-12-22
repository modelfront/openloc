// The import options of one filter profile, by format. One case per format:
// a format that gains options gets a case here and nothing else changes.

import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { listLanguages } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { langPickerProps, toLangOptions } from '@/components/lang-options'
import { CheckboxField } from '@/components/ui/checkbox-field'
import { ChoiceToggle } from '@/components/ui/choice-toggle'
import { Combobox, MultiCombobox, type ComboboxOption } from '@/components/ui/combobox'
import { FormField } from '@/components/ui/form-field'
import { Input } from '@/components/ui/input'
import { Button } from '@/components/ui/button'
import { TooltipProvider } from '@/components/ui/tooltip'
import { RowDeleteAction } from '@/components/list/RowAction'
import { RegexRulesField, TagPatternsField } from './TagPatternsField'
import type { FilterFormat } from '@/lib/filter-formats'
import { columnNumber, type AttributeRow, type FilterOptionValues } from '@/lib/filter-options'

export interface FilterOptionErrors {
  sheets?: string
  columns?: string
  targetColumns?: string
  contextColumn?: string
  limitColumn?: string
  htmlAttributes?: string
  xmlInline?: string
  xmlNoTranslate?: string
  xmlRefElements?: string
  xmlRefAttributes?: string
  xmlSkip?: string
  xmlAttributes?: string
  xmlLimit?: string
  svgSkip?: string
  svgNoTranslate?: string
  tagPatterns?: string
  jsonExcludeKeys?: string
  regexRules?: string
}

interface Props {
  format: FilterFormat
  value: FilterOptionValues
  onChange: (patch: Partial<FilterOptionValues>) => void
  readOnly: boolean
  errors?: FilterOptionErrors
}

export function FilterOptionsEditor({ format, value, onChange, readOnly, errors }: Props) {
  const tagPatterns = (
    <TagPatternsField value={value.tagPatterns} onChange={tagPatterns => onChange({ tagPatterns })} readOnly={readOnly}
      error={errors?.tagPatterns} />
  )
  switch (format) {
    case 'json_i18n':
      return (
        <div className="grid gap-4">
          <InlineHTMLField value={value} onChange={onChange} readOnly={readOnly} />
          <NameList label="Keys to leave out" field="jsonExcludeKeys" testId="filter-json-exclude-keys" readOnly={readOnly}
            value={value.jsonExcludeKeys} onChange={jsonExcludeKeys => onChange({ jsonExcludeKeys })}
            error={errors?.jsonExcludeKeys} placeholder="None" searchPlaceholder="Type a regular expression"
            suggestions={JSON_EXCLUDE_KEY_PRESETS}
            hint="Text under a matching key is not translated. Each entry is a regular expression on the key path, such as menu.title." />
          {tagPatterns}
        </div>
      )
    case 'po':
    case 'txt':
      return (
        <div className="grid gap-4">
          <InlineHTMLField value={value} onChange={onChange} readOnly={readOnly} />
          {tagPatterns}
        </div>
      )
    case 'markdown':
    case 'mdx':
      return tagPatterns
    case 'xlsx':
      return (
        <div className="grid gap-4">
          <InlineHTMLField value={value} onChange={onChange} readOnly={readOnly} />
          {tagPatterns}
          <XLSXRulesFields value={value} onChange={onChange} readOnly={readOnly} errors={errors} />
        </div>
      )
    case 'html':
      return <HTMLFields value={value} onChange={onChange} readOnly={readOnly} errors={errors} />
    case 'xml':
      return <XMLFields value={value} onChange={onChange} readOnly={readOnly} errors={errors} />
    case 'flare':
      return <XMLFields value={value} onChange={onChange} readOnly={readOnly} errors={errors} flare />
    case 'svg':
      return (
        <div className="grid gap-4">
          <SVGFields value={value} onChange={onChange} readOnly={readOnly} errors={errors} />
          {tagPatterns}
        </div>
      )
    case 'regex':
      return (
        <div className="grid gap-4">
          <RegexRulesField value={value.regexRules} onChange={regexRules => onChange({ regexRules })} readOnly={readOnly}
            error={errors?.regexRules} />
          {tagPatterns}
        </div>
      )
    case 'idml':
      return (
        <CheckboxField checked={value.idmlParentPages} onChange={idmlParentPages => onChange({ idmlParentPages })}
          disabled={readOnly} data-testid="filter-idml-parent-pages" label="Translate text on parent pages"
          description="Headers, footers and notes on InDesign parent pages. When off, they stay in the source language." />
      )
  }
}

type FieldProps = Omit<Props, 'format'>

function InlineHTMLField({ value, onChange, readOnly }: FieldProps) {
  return (
    <CheckboxField
      checked={value.inlineHTML}
      onChange={inlineHTML => onChange({ inlineHTML })}
      disabled={readOnly}
      data-testid="filter-inline-html"
      label="Strings contain HTML"
      description="Tags in the strings, such as <b>, become protected tags. Only tags: the options of an HTML file configuration, such as attributes, do not apply here. Turn off for plain text."
    />
  )
}

/** A–Z to pick from; any other letter is typed in. */
const BASE_COLUMNS = Array.from({ length: 26 }, (_, i) => String.fromCharCode(65 + i))

/** None, then A–Z and the chosen letter, for a field that holds one column. */
function oneColumnOptions(chosen: string): ComboboxOption[] {
  const letters = [...new Set([...BASE_COLUMNS, ...(chosen ? [chosen] : [])])]
  letters.sort((a, b) => (columnNumber(a) || Infinity) - (columnNumber(b) || Infinity))
  return [{ value: '', label: 'None' }, ...letters.map(l => ({ value: l, label: l }))]
}

function XLSXRulesFields({ value, onChange, readOnly, errors }: FieldProps) {
  const columnOptions: ComboboxOption[] = useMemo(() => {
    const letters = [...new Set([...BASE_COLUMNS, ...value.columns])]
    // Typed values that are not letters sort last, where their error points.
    letters.sort((a, b) => (columnNumber(a) || Infinity) - (columnNumber(b) || Infinity))
    return letters.map(l => ({ value: l, label: l }))
  }, [value.columns])
  const contextOptions = useMemo(() => oneColumnOptions(value.contextColumn), [value.contextColumn])
  const limitOptions = useMemo(() => oneColumnOptions(value.limitColumn), [value.limitColumn])
  const sheetOptions: ComboboxOption[] = value.sheets.map(s => ({ value: s, label: s }))
  const add = (list: string[], text: string, upper: boolean) => {
    const v = upper ? text.trim().toUpperCase() : text.trim()
    return v && !list.includes(v) ? [...list, v] : list
  }

  return (
    <div className="grid gap-4" data-testid="filter-xlsx-rules">
      <p className="text-xs text-muted-foreground">
        These rules choose what to translate in a workbook. With no sheets, no columns, no header row and no target
        columns, the upload asks which columns to translate. A workbook with language codes in row 1 is read by its languages and ignores
        these rules.
      </p>
      <FormField label="Sheets" error={errors?.sheets}>
        <div data-field="sheets">
          <MultiCombobox value={value.sheets} options={sheetOptions} wrap disabled={readOnly}
            placeholder="Every visible sheet" searchPlaceholder="Type a sheet name" createOptionLabel={'Add "{}"'}
            onCreateOption={text => onChange({ sheets: add(value.sheets, text, false) })}
            onChange={sheets => onChange({ sheets })} aria-label="Sheets" aria-invalid={!!errors?.sheets} data-testid="filter-xlsx-sheets" />
        </div>
      </FormField>
      <CheckboxField
        checked={value.headerRow}
        onChange={headerRow => onChange({ headerRow })}
        disabled={readOnly}
        data-testid="filter-xlsx-header-row"
        label="Row 1 is a header"
        description="Its cells are column titles, not text to translate."
      />
      <FormField label="Columns" error={errors?.columns}>
        <div data-field="columns">
          <MultiCombobox value={value.columns} options={columnOptions} wrap disabled={readOnly}
            placeholder="Every text cell" searchPlaceholder="Search or type a column letter" createOptionLabel={'Add "{}"'}
            onCreateOption={text => onChange({ columns: add(value.columns, text, true) })}
            onChange={columns => onChange({ columns })} aria-label="Columns" aria-invalid={!!errors?.columns} data-testid="filter-xlsx-columns" />
        </div>
      </FormField>
      <TargetColumnsFields value={value} onChange={onChange} readOnly={readOnly} errors={errors} />
      <FormField label="Context column" error={errors?.contextColumn}>
        <div data-field="contextColumn">
          <Combobox value={value.contextColumn} options={contextOptions} disabled={readOnly}
            placeholder="None" searchPlaceholder="Search or type a column letter" createOptionLabel={'Use "{}"'}
            onCreateOption={text => onChange({ contextColumn: text.trim().toUpperCase() })}
            onChange={contextColumn => onChange({ contextColumn })} aria-label="Context column"
            aria-invalid={!!errors?.contextColumn} data-testid="filter-xlsx-context-column" />
          <p className="mt-1 text-xs text-muted-foreground">
            Each cell describes the text in its row: the editor shows it as the segment's context. It is never translated.
          </p>
        </div>
      </FormField>
      <FormField label="Character limit column" error={errors?.limitColumn}>
        <div data-field="limitColumn">
          <Combobox value={value.limitColumn} options={limitOptions} disabled={readOnly}
            placeholder="None" searchPlaceholder="Search or type a column letter" createOptionLabel={'Use "{}"'}
            onCreateOption={text => onChange({ limitColumn: text.trim().toUpperCase() })}
            onChange={limitColumn => onChange({ limitColumn })} aria-label="Character limit column"
            aria-invalid={!!errors?.limitColumn} data-testid="filter-xlsx-limit-column" />
          <p className="mt-1 text-xs text-muted-foreground">
            The cell holds the most characters the translation of its row may have. Never translated.
          </p>
        </div>
      </FormField>
    </div>
  )
}

/**
 * One row per target language: the column its translations go into, next to
 * the one source column. No rows: each translation replaces its source cell.
 */
function TargetColumnsFields({ value, onChange, readOnly, errors }: FieldProps) {
  const { data: languages } = useQuery({ queryKey: queryKeys.languages.all, queryFn: listLanguages })
  const rows = value.targetColumns
  const setRow = (i: number, row: Partial<(typeof rows)[number]>) =>
    onChange({ targetColumns: rows.map((r, j) => (j === i ? { ...r, ...row } : r)) })
  // Each picker offers the languages no other row holds.
  const optionsFor = (own: string) =>
    toLangOptions((languages ?? []).filter(l => l.code === own || !rows.some(r => r.language === l.code)))
  return (
    <FormField label="Target columns" error={errors?.targetColumns}>
      <div data-field="targetColumns" className="grid gap-2" data-testid="filter-xlsx-targets">
        <p className="text-xs text-muted-foreground">
          For a multilingual workbook: each language's translation goes into its own column on the same row, and the
          source text stays. Choose one source column above. A language with no column here cannot be exported. With
          no languages, each translation replaces its source text.
        </p>
        <TooltipProvider delay={200}>
          {rows.map((row, i) => (
            <div key={i} className="grid grid-cols-[1fr_6rem_auto] items-start gap-2" data-testid={`filter-xlsx-target-${i}`}>
              <Combobox {...langPickerProps} value={row.language} options={optionsFor(row.language)} disabled={readOnly}
                placeholder="Language" aria-label={`Language of target column ${i + 1}`} data-testid={`filter-xlsx-target-language-${i}`}
                onChange={language => setRow(i, { language })} />
              <Input value={row.column} disabled={readOnly} placeholder="Column" clearable={false}
                aria-label={`Column for ${row.language || `target ${i + 1}`}`} data-testid={`filter-xlsx-target-column-${i}`}
                onChange={e => setRow(i, { column: e.target.value.toUpperCase() })} />
              {!readOnly && (
                <RowDeleteAction label={`Delete ${row.language || 'this language'}`} testId={`filter-xlsx-target-delete-${i}`}
                  onClick={() => onChange({ targetColumns: rows.filter((_, j) => j !== i) })} />
              )}
            </div>
          ))}
        </TooltipProvider>
        {!readOnly && (
          <div>
            <Button variant="outline" size="sm" data-testid="filter-xlsx-target-add"
              onClick={() => onChange({ targetColumns: [...rows, { language: '', column: '' }] })}>
              Add language
            </Button>
          </div>
        )}
      </div>
    </FormField>
  )
}

/** Common "Keys to leave out" patterns, offered in the picker. */
const JSON_EXCLUDE_KEY_PRESETS: ComboboxOption[] = [{ value: '^@', label: '^@', description: 'Flutter .arb metadata' }]

/** A list of names typed in one by one: elements, attributes or markers. */
function NameList({ label, hint, value, onChange, readOnly, error, placeholder, testId, field, searchPlaceholder = 'Type a name', suggestions = [] }: {
  label: string; hint: string; value: string[]; onChange: (v: string[]) => void; readOnly: boolean
  error?: string; placeholder: string; testId: string; field: string; searchPlaceholder?: string
  /** Common values offered before anything is typed. */
  suggestions?: ComboboxOption[]
}) {
  const options: ComboboxOption[] = [
    ...suggestions,
    ...value.filter(v => !suggestions.some(s => s.value === v)).map(v => ({ value: v, label: v })),
  ]
  return (
    <FormField label={label} error={error}>
      <div data-field={field}>
        <MultiCombobox value={value} options={options} wrap disabled={readOnly}
          placeholder={placeholder} searchPlaceholder={searchPlaceholder} createOptionLabel={'Add "{}"'}
          onCreateOption={text => { const v = text.trim(); if (v && !value.includes(v)) onChange([...value, v]) }}
          onChange={onChange} aria-label={label} aria-invalid={!!error} data-testid={testId} />
        <p className="mt-1 text-xs text-muted-foreground">{hint}</p>
      </div>
    </FormField>
  )
}

/** The attributes translated per element, one row per element. */
function AttributeRows({ rows, onChange, readOnly, error, field, testId, hint, elementPlaceholder, lower }: {
  rows: AttributeRow[]; onChange: (rows: AttributeRow[]) => void; readOnly: boolean; error?: string
  /** The form field the rows belong to, for scrolling to its error. */
  field: string
  /** Prefix of the rows' and the Add button's test ids. */
  testId: string
  hint: string; elementPlaceholder: string
  /** Lower-case a typed attribute: HTML names are case-insensitive. */
  lower: boolean
}) {
  const setRow = (i: number, row: Partial<AttributeRow>) => onChange(rows.map((r, j) => (j === i ? { ...r, ...row } : r)))
  return (
    <FormField label="Attributes to translate" error={error}>
      <div data-field={field} className="grid gap-2">
        <p className="text-xs text-muted-foreground">{hint}</p>
        <TooltipProvider delay={200}>
          {rows.map((row, i) => (
            <div key={i} className="grid grid-cols-[10rem_1fr_auto] items-start gap-2" data-testid={`${testId}-row-${i}`}>
              <Input value={row.element} disabled={readOnly} placeholder={elementPlaceholder}
                aria-label="Element" onChange={e => setRow(i, { element: e.target.value })} />
              <MultiCombobox value={row.attributes} options={row.attributes.map(a => ({ value: a, label: a }))} wrap
                disabled={readOnly} placeholder="Attributes, such as alt" searchPlaceholder="Type an attribute"
                createOptionLabel={'Add "{}"'} aria-label={`Attributes of ${row.element || 'the element'}`}
                data-testid={`${testId}-attributes-${i}`}
                onCreateOption={text => {
                  const a = lower ? text.trim().toLowerCase() : text.trim()
                  if (a && !row.attributes.includes(a)) setRow(i, { attributes: [...row.attributes, a] })
                }}
                onChange={attributes => setRow(i, { attributes })} />
              {!readOnly && (
                <RowDeleteAction label={`Delete ${row.element || 'this element'}`} testId={`${testId}-row-delete-${i}`}
                  onClick={() => onChange(rows.filter((_, j) => j !== i))} />
              )}
            </div>
          ))}
        </TooltipProvider>
        {!readOnly && (
          <div>
            <Button variant="outline" size="sm" data-testid={`${testId}-add`}
              onClick={() => onChange([...rows, { element: '', attributes: [] }])}>
              Add element
            </Button>
          </div>
        )}
      </div>
    </FormField>
  )
}

function HTMLFields({ value, onChange, readOnly, errors }: FieldProps) {
  return (
    <div className="grid gap-4" data-testid="filter-html-options">
      <AttributeRows rows={value.htmlAttributes} onChange={htmlAttributes => onChange({ htmlAttributes })} readOnly={readOnly}
        error={errors?.htmlAttributes} field="htmlAttributes" testId="filter-html" lower elementPlaceholder="Element, such as img"
        hint="Text between tags is always translated. These attributes are translated too, per element. Only text attributes can be added, such as alt, title, placeholder, label and aria-label, and value on an input; the attributes of meta, link, base, html and head cannot." />
      <CheckboxField checked={value.metaDescription} onChange={metaDescription => onChange({ metaDescription })}
        disabled={readOnly} data-testid="filter-html-meta" label="Translate the meta description"
        description='The page summary in <meta name="description">, which search engines show.' />
      <CheckboxField checked={value.skipPre} onChange={skipPre => onChange({ skipPre })}
        disabled={readOnly} data-testid="filter-html-skip-pre" label="Leave preformatted text as is"
        description="Text in <pre>, such as code samples, is not translated." />
    </div>
  )
}

/** The options of a generic XML file and of a MadCap Flare file, which is read with XML options. */
function XMLFields({ value, onChange, readOnly, errors, flare = false }: FieldProps & { flare?: boolean }) {
  return (
    <div className="grid gap-4" data-testid="filter-xml-options">
      <p className="text-xs text-muted-foreground">
        Every element with text is translated, except what these lists leave out. Names are case-sensitive, as in XML.
        {flare && ' Write a MadCap name without its prefix: variable, not MadCap:variable.'}
      </p>
      <NameList label="Elements to skip" field="xmlSkip" testId="filter-xml-skip" readOnly={readOnly}
        value={value.xmlSkip} onChange={xmlSkip => onChange({ xmlSkip })} error={errors?.xmlSkip} placeholder="None"
        hint="Not translated, with everything inside them; kept as they are in the translated file." />
      <NameList label="Do-not-translate markers" field="xmlNoTranslate" testId="filter-xml-no-translate" readOnly={readOnly}
        value={value.xmlNoTranslate} onChange={xmlNoTranslate => onChange({ xmlNoTranslate })} error={errors?.xmlNoTranslate}
        placeholder="None" hint="attribute=value, such as translate=no: an element that has it is not translated." />
      <NameList label="Inline elements" field="xmlInline" testId="filter-xml-inline" readOnly={readOnly}
        value={value.xmlInline} onChange={xmlInline => onChange({ xmlInline })} error={errors?.xmlInline} placeholder="None"
        hint="Formatting inside a sentence, such as b or em: a tag in the segment instead of a new segment." />
      <NameList label="Reference elements" field="xmlRefElements" testId="filter-xml-ref-elements" readOnly={readOnly}
        value={value.xmlRefElements} onChange={xmlRefElements => onChange({ xmlRefElements })} error={errors?.xmlRefElements}
        placeholder="None" hint="Cross-references whose text comes from elsewhere: one tag, not translated." />
      <NameList label="Reference attributes" field="xmlRefAttributes" testId="filter-xml-ref-attributes" readOnly={readOnly}
        value={value.xmlRefAttributes} onChange={xmlRefAttributes => onChange({ xmlRefAttributes })} error={errors?.xmlRefAttributes}
        placeholder="None" hint="An element with one of these attributes set is a cross-reference too." />
      <AttributeRows rows={value.xmlAttributes} onChange={xmlAttributes => onChange({ xmlAttributes })} readOnly={readOnly}
        error={errors?.xmlAttributes} field="xmlAttributes" testId="filter-xml-attr" lower={false}
        elementPlaceholder="Element, or * for all"
        hint="Text in these attributes is translated too, each value as a segment of its own. Write names without a prefix; the element * means every element. Identifiers, links, languages, styles and scripts (names such as onclick) cannot be translated." />
      <FormField label="Character limit" error={errors?.xmlLimit}>
        <div data-field="xmlLimitName" className="flex flex-wrap items-center gap-2">
          <ChoiceToggle size="sm" aria-label="Where the character limit is stored" data-testid="filter-xml-limit-kind"
            value={value.xmlLimitKind} onChange={xmlLimitKind => { if (!readOnly) onChange({ xmlLimitKind }) }}
            options={XML_LIMIT_KINDS.map(o => ({ ...o, disabled: readOnly && o.value !== value.xmlLimitKind }))} />
          {value.xmlLimitKind !== '' && (
            <Input className="w-48" value={value.xmlLimitName} disabled={readOnly} aria-invalid={!!errors?.xmlLimit}
              onChange={e => onChange({ xmlLimitName: e.target.value })}
              placeholder={value.xmlLimitKind === 'tag' ? 'Tag name' : 'Attribute name'}
              aria-label={`Name of the character limit ${value.xmlLimitKind}`} data-testid="filter-xml-limit-name" />
          )}
        </div>
        <p className="mt-1 text-xs text-muted-foreground">
          The most characters a translation may have. An attribute is read on the element that holds the text, or on
          its nearest parent that has it; a tag is read next to the text and is never translated. An element with a
          limit stays one segment.
        </p>
      </FormField>
    </div>
  )
}

const XML_LIMIT_KINDS = [
  { value: '', label: 'None' },
  { value: 'attribute', label: 'Attribute' },
  { value: 'tag', label: 'Tag' },
]

function SVGFields({ value, onChange, readOnly, errors }: FieldProps) {
  return (
    <div className="grid gap-4" data-testid="filter-svg-options">
      <CheckboxField checked={value.svgTitleDesc} onChange={svgTitleDesc => onChange({ svgTitleDesc })}
        disabled={readOnly} data-testid="filter-svg-title-desc" label="Translate the title and description"
        description="The drawing's <title> and <desc>, which screen readers read. They are not drawn." />
      <NameList label="Elements to skip" field="svgSkip" testId="filter-svg-skip" readOnly={readOnly}
        value={value.svgSkip} onChange={svgSkip => onChange({ svgSkip })} error={errors?.svgSkip} placeholder="None"
        hint="Not translated, with everything inside them; kept as they are in the translated file. Names are case-sensitive." />
      <NameList label="Do-not-translate markers" field="svgNoTranslate" testId="filter-svg-no-translate" readOnly={readOnly}
        value={value.svgNoTranslate} onChange={svgNoTranslate => onChange({ svgNoTranslate })} error={errors?.svgNoTranslate}
        placeholder="None" hint="attribute=value, such as class=logo: an element that has it is not translated." />
    </div>
  )
}
