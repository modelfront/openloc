// Lists of named regular expressions in a filter profile: the tag patterns
// (text a pattern matches becomes a protected tag) and the rules of a regex
// text profile (named groups say what to translate). One row per expression,
// with an optional name.

import type { TagPattern } from '@/api'
import { DropdownMenuItem } from '@/components/ui/dropdown-menu'
import { FormField } from '@/components/ui/form-field'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { SplitButton } from '@/components/ui/split-button'
import { TooltipProvider } from '@/components/ui/tooltip'
import { RowDeleteAction } from '@/components/list/RowAction'
import { MAX_REGEX_RULES, MAX_TAG_PATTERNS, REGEX_RULE_PRESETS, TAG_PATTERN_PRESETS } from '@/lib/filter-options'

interface Props {
  value: TagPattern[]
  onChange: (rows: TagPattern[]) => void
  readOnly: boolean
  error?: string
}

/** What sets one list apart from the other: its words, its cap, its presets and its test ids. */
interface ListKind {
  label: string
  /** The form field, for scrolling to its error. */
  field: string
  /** Prefix of the test ids. */
  testId: string
  intro: string
  /** One row, as an error or a label names it: "tag pattern", "rule". */
  noun: string
  placeholder: string
  addLabel: string
  max: number
  presets: readonly (TagPattern & { example: string })[]
  multiline?: boolean
}

const TAG_PATTERNS: ListKind = {
  label: 'Tag patterns',
  field: 'tagPatterns',
  testId: 'filter-tag-pattern',
  intro: 'Text that matches a pattern becomes a tag that translators cannot change, such as template code. Patterns are regular expressions (Go RE2 syntax).',
  noun: 'tag pattern',
  placeholder: 'Regular expression',
  addLabel: 'Add pattern',
  max: MAX_TAG_PATTERNS,
  presets: TAG_PATTERN_PRESETS,
}

const REGEX_RULES: ListKind = {
  label: 'Rules',
  field: 'regexRules',
  testId: 'filter-regex-rule',
  intro: 'Each rule finds text in the file. Mark the text to translate with (?P<source>…). Optional: (?P<target>…) for a translation already there, (?P<key>…) for its name.',
  noun: 'rule',
  placeholder: 'Regular expression with (?P<source>…)',
  addLabel: 'Add rule',
  max: MAX_REGEX_RULES,
  presets: REGEX_RULE_PRESETS,
  multiline: true,
}

export function TagPatternsField(props: Props) {
  return <PatternList kind={TAG_PATTERNS} {...props} />
}

export function RegexRulesField(props: Props) {
  return <PatternList kind={REGEX_RULES} {...props} />
}

function PatternList({ kind, value: rows, onChange, readOnly, error }: Props & { kind: ListKind }) {
  const setRow = (i: number, row: Partial<TagPattern>) => onChange(rows.map((r, j) => (j === i ? { ...r, ...row } : r)))
  const full = rows.length >= kind.max
  const presets = kind.presets.filter(p => !rows.some(r => r.pattern === p.pattern))
  const { testId } = kind
  return (
    <FormField label={kind.label} error={error}>
      <div data-field={kind.field} className="grid gap-2" data-testid={`${testId}s`}>
        <p className="text-xs text-muted-foreground">{kind.intro}</p>
        <TooltipProvider delay={200}>
          {rows.map((row, i) => (
            <div key={i} className="grid grid-cols-[10rem_1fr_auto] items-start gap-2" data-testid={`${testId}-${i}`}>
              <Input value={row.name} disabled={readOnly} placeholder="Name" clearable={false}
                aria-label={`Name of ${kind.noun} ${i + 1}`} data-testid={`${testId}-name-${i}`}
                onChange={e => setRow(i, { name: e.target.value })} />
              {kind.multiline ? (
                <Textarea value={row.pattern} disabled={readOnly} placeholder={kind.placeholder} rows={1}
                  className="py-1.5" inputClassName="min-h-0 resize-none font-mono break-all"
                  aria-label={`${kind.noun[0].toUpperCase()}${kind.noun.slice(1)} ${i + 1}`}
                  data-testid={`${testId}-regex-${i}`}
                  // The box only wraps: a line break would become part of the rule.
                  onKeyDown={e => { if (e.key === 'Enter') e.preventDefault() }}
                  onChange={e => setRow(i, { pattern: e.target.value.replace(/[\r\n]+/g, '') })} />
              ) : (
                <Input value={row.pattern} disabled={readOnly} placeholder={kind.placeholder} clearable={false}
                  inputClassName="font-mono" aria-label={`${kind.noun[0].toUpperCase()}${kind.noun.slice(1)} ${i + 1}`}
                  data-testid={`${testId}-regex-${i}`}
                  onChange={e => setRow(i, { pattern: e.target.value })} />
              )}
              {!readOnly && (
                <RowDeleteAction label={`Delete ${row.name || `${kind.noun} ${i + 1}`}`} testId={`${testId}-delete-${i}`}
                  onClick={() => onChange(rows.filter((_, j) => j !== i))} />
              )}
            </div>
          ))}
        </TooltipProvider>
        {!readOnly && (
          <SplitButton label={kind.addLabel} onClick={() => onChange([...rows, { name: '', pattern: '' }])}
            disabled={full} disabledReason={`A file configuration can have at most ${kind.max} ${kind.noun}s.`}
            menuLabel={`Add a common ${kind.noun}`} testId={`${testId}-add`} menuTestId={`${testId}-presets`}>
            {presets.map(p => (
              <DropdownMenuItem key={p.pattern} description={p.example} data-testid={`${testId}-preset-${p.name}`}
                onClick={() => onChange([...rows, { name: p.name, pattern: p.pattern }])}>
                {p.name}
              </DropdownMenuItem>
            ))}
            {presets.length === 0 && <DropdownMenuItem disabled>Every common {kind.noun} is in the list</DropdownMenuItem>}
          </SplitButton>
        )}
      </div>
    </FormField>
  )
}
