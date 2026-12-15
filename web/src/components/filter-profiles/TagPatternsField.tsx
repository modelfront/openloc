// A filter profile's tag patterns: one row per regular expression, with an
// optional name. Text a pattern matches becomes a protected tag.

import type { TagPattern } from '@/api'
import { DropdownMenuItem } from '@/components/ui/dropdown-menu'
import { FormField } from '@/components/ui/form-field'
import { Input } from '@/components/ui/input'
import { SplitButton } from '@/components/ui/split-button'
import { TooltipProvider } from '@/components/ui/tooltip'
import { RowDeleteAction } from '@/components/list/RowAction'
import { MAX_TAG_PATTERNS, TAG_PATTERN_PRESETS } from '@/lib/filter-options'

interface Props {
  value: TagPattern[]
  onChange: (rows: TagPattern[]) => void
  readOnly: boolean
  error?: string
}

export function TagPatternsField({ value: rows, onChange, readOnly, error }: Props) {
  const setRow = (i: number, row: Partial<TagPattern>) => onChange(rows.map((r, j) => (j === i ? { ...r, ...row } : r)))
  const full = rows.length >= MAX_TAG_PATTERNS
  const presets = TAG_PATTERN_PRESETS.filter(p => !rows.some(r => r.pattern === p.pattern))
  return (
    <FormField label="Tag patterns" error={error}>
      <div data-field="tagPatterns" className="grid gap-2" data-testid="filter-tag-patterns">
        <p className="text-xs text-muted-foreground">
          Text that matches a pattern becomes a tag that translators cannot change, such as template code. Patterns
          are regular expressions (Go RE2 syntax).
        </p>
        <TooltipProvider delay={200}>
          {rows.map((row, i) => (
            <div key={i} className="grid grid-cols-[10rem_1fr_auto] items-start gap-2" data-testid={`filter-tag-pattern-${i}`}>
              <Input value={row.name} disabled={readOnly} placeholder="Name" clearable={false}
                aria-label={`Name of tag pattern ${i + 1}`} data-testid={`filter-tag-pattern-name-${i}`}
                onChange={e => setRow(i, { name: e.target.value })} />
              <Input value={row.pattern} disabled={readOnly} placeholder="Regular expression" clearable={false}
                inputClassName="font-mono" aria-label={`Tag pattern ${i + 1}`} data-testid={`filter-tag-pattern-regex-${i}`}
                onChange={e => setRow(i, { pattern: e.target.value })} />
              {!readOnly && (
                <RowDeleteAction label={`Delete ${row.name || `tag pattern ${i + 1}`}`} testId={`filter-tag-pattern-delete-${i}`}
                  onClick={() => onChange(rows.filter((_, j) => j !== i))} />
              )}
            </div>
          ))}
        </TooltipProvider>
        {!readOnly && (
          <SplitButton label="Add pattern" onClick={() => onChange([...rows, { name: '', pattern: '' }])}
            disabled={full} disabledReason={`A file configuration can have at most ${MAX_TAG_PATTERNS} tag patterns.`}
            menuLabel="Add a common pattern" testId="filter-tag-pattern-add" menuTestId="filter-tag-pattern-presets">
            {presets.map(p => (
              <DropdownMenuItem key={p.pattern} description={p.example} data-testid={`filter-tag-pattern-preset-${p.name}`}
                onClick={() => onChange([...rows, { name: p.name, pattern: p.pattern }])}>
                {p.name}
              </DropdownMenuItem>
            ))}
            {presets.length === 0 && <DropdownMenuItem disabled>Every common pattern is in the list</DropdownMenuItem>}
          </SplitButton>
        )}
      </div>
    </FormField>
  )
}
