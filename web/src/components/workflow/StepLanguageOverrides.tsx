// A step's deadlines per target language: the languages that have a date of
// their own, grouped by the date they share. The stored shape is one date per
// language (`language_deadlines`); every language without one is due with the
// step.
//
// Three renderings of the same rows: the block under a step's date in the New
// project form (`StepLanguageOverrides`), the lines under a step's row in the
// step editor (`StepOwnDateLines`) and the read-only card that a step's date
// chip opens (`StepDateChip`).
import { Fragment, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { listLanguages } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { cn } from '@/lib/utils'
import { AddItemButton } from '@/components/list'
import { Badge } from '@/components/ui/badge'
import { Chip, ChipButton } from '@/components/ui/chip'
import { MultiCombobox } from '@/components/ui/combobox'
import { DeadlinePicker } from '@/components/ui/deadline-picker'
import { DeleteButton } from '@/components/ui/delete-button'
import { LanguageCode } from '@/components/ui/language-code'
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from '@/components/ui/popover'
import { langPickerProps, namedLanguages, toLangOptions } from '@/components/lang-options'
import { deadlineChipProps } from '@/lib/deadline'
import { DATE_CELL, StepRowLine } from './step-row-layout'

/** One override: a set of target languages that share a deadline. */
interface OverrideRow {
  key: number
  langs: string[]
  deadline: string | null
}

/** Saved overrides → rows, grouping the languages that share a date. Two rows
 *  the user kept apart but gave the same date come back as one; they mean the
 *  same thing, and the grouping is what the stored shape can express. */
function rowsFromOverrides(overrides: Record<string, string>, targetLanguages: string[]): OverrideRow[] {
  const byDeadline = new Map<string, string[]>()
  for (const lang of targetLanguages) {
    const deadline = overrides[lang]
    if (!deadline) continue
    byDeadline.set(deadline, [...(byDeadline.get(deadline) ?? []), lang])
  }
  return [...byDeadline].map(([deadline, langs], i) => ({ key: i, langs, deadline }))
}

/** Rows → the stored shape. A row still being filled in (no language yet, or
 *  no date) simply contributes nothing. */
function overridesFromRows(rows: OverrideRow[]): Record<string, string> {
  const out: Record<string, string> = {}
  for (const r of rows) {
    if (!r.deadline) continue
    for (const lang of r.langs) out[lang] = r.deadline
  }
  return out
}

/** The `data-value` the pickers and chips carry, for tests: the instant as
 *  ISO, or empty. */
export const isoOrEmpty = (d: string | null | undefined) => (d ? new Date(d).toISOString() : '')

/** The id of a step's own-date section, which its globe button controls. */
export const ownDatesId = (index: number) => `workflow-deadline-langs-${index}`

interface OverridesProps {
  stepName: string
  index: number
  overrides: Record<string, string>
  /** The languages on offer. */
  targetLanguages: string[]
  onChange: (overrides: Record<string, string>) => void
  disabled?: boolean
}

/**
 * The rows being edited: a row per group of languages that share a date. A
 * language belongs to at most one row, so each row's picker offers only what
 * the others have not taken, and adding stops once every language is spoken
 * for.
 */
function useOverrideRows({ overrides, targetLanguages, onChange }: Pick<OverridesProps, 'overrides' | 'targetLanguages' | 'onChange'>) {
  // A step with no overrides yet opens on an empty row rather than on a lone
  // button: the section exists to add one, so the first click should be into
  // the language picker. Seeding state does not call onChange, so merely
  // opening the section leaves the draft clean.
  const [rows, setRows] = useState<OverrideRow[]>(() => {
    const saved = rowsFromOverrides(overrides, targetLanguages)
    return saved.length > 0 ? saved : [{ key: 0, langs: [], deadline: null }]
  })
  const nextKey = useRef(rows.length)
  const { data: languages } = useQuery({ queryKey: queryKeys.languages.all, queryFn: listLanguages })

  const commit = (next: OverrideRow[]) => {
    setRows(next)
    onChange(overridesFromRows(next))
  }
  // A language the OTHER rows have taken is not on offer here — one override
  // per language is the rule the stored shape enforces anyway.
  const taken = (exceptKey: number) =>
    new Set(rows.filter(r => r.key !== exceptKey).flatMap(r => r.langs))
  const everyTaken = taken(-1)
  // An override needs both halves to mean anything, so one unfinished row is
  // as many as there is any use for — a second would just be another blank.
  const hasUnfinished = rows.some(r => r.langs.length === 0 || !r.deadline)

  return {
    rows,
    update: (key: number, change: Partial<OverrideRow>) => commit(rows.map(r => (r.key === key ? { ...r, ...change } : r))),
    remove: (key: number) => commit(rows.filter(r => r.key !== key)),
    add: () => {
      const key = nextKey.current++
      commit([...rows, { key, langs: [], deadline: null }])
    },
    optionsFor: (key: number) => {
      const used = taken(key)
      return toLangOptions(namedLanguages(targetLanguages.filter(c => !used.has(c)), languages))
    },
    canAdd: everyTaken.size < targetLanguages.length && !hasUnfinished,
  }
}

/**
 * The overrides of one step as a block under its date, where the step list is
 * a rail (the New project form): a row per group of languages, and a button
 * that adds another.
 */
export function StepLanguageOverrides({ stepName, index, disabled, rowClassName, ...data }: OverridesProps & { rowClassName: string }) {
  const o = useOverrideRows(data)
  return (
    <div className="mt-1.5 space-y-1.5">
      {o.rows.map(r => (
        <div
          key={r.key}
          // 23.5rem is how much room the languages get once the chip and the
          // delete are placed: three language chips before they collapse into "+N".
          className={cn(rowClassName, 'w-[23.5rem] max-w-full text-sm')}
          data-testid={`workflow-deadline-override-${index}-${r.key}`}
        >
          {/* Flexes into everything the chip and the delete do not use, so no
              dead space opens up between the languages and the date. */}
          <span className="min-w-0 flex-1">
            <MultiCombobox
              options={o.optionsFor(r.key)}
              value={r.langs}
              onChange={langs => o.update(r.key, { langs })}
              placeholder="Languages"
              className="w-full"
              disabled={disabled}
              aria-label={`Languages for this ${stepName} deadline override`}
              {...langPickerProps}
            />
          </span>
          <span className="shrink-0">
            <DeadlinePicker
              value={r.deadline}
              onChange={deadline => o.update(r.key, { deadline })}
              disabled={disabled}
              aria-label={`Override deadline for ${stepName}`}
              data-testid={`workflow-deadline-override-input-${index}-${r.key}`}
            />
          </span>
          <DeleteButton
            size="icon-xs"
            className="shrink-0"
            onClick={() => o.remove(r.key)}
            disabled={disabled}
            aria-label="Remove this override"
            data-testid={`workflow-deadline-override-remove-${index}-${r.key}`}
          />
        </div>
      ))}
      {/* The standard add-a-row affordance, spanning the whole block — the
          languages, the date and the delete column — so it reads as "another
          one of these" rather than a control beside them. `min-h-input` keeps
          it the height of the fields, as the router dialog's does. */}
      <AddItemButton
        label="Add override per language"
        onClick={o.add}
        disabled={disabled || !o.canAdd}
        className="min-h-input"
        testId={`workflow-deadline-override-add-${index}`}
      />
    </div>
  )
}

/**
 * The overrides of one step in the step editor: lines of their own under the
 * step's row, on the row's columns. The languages take the assignee and
 * languages columns, the date sits under the step's date and the delete under
 * the step's delete, so the step's row keeps its width while they are open.
 */
export function StepOwnDateLines({ stepName, index, disabled, withLanguages, ...data }: OverridesProps & { withLanguages: boolean }) {
  const o = useOverrideRows(data)
  const wide = withLanguages && 'col-span-2'
  return (
    <div id={ownDatesId(index)} className="space-y-1.5 rounded-md bg-muted/50 py-1.5" data-testid={`workflow-own-dates-${index}`}>
      {o.rows.map(r => (
        <StepRowLine
          key={r.key}
          withLanguages={withLanguages}
          data-testid={`workflow-deadline-override-${index}-${r.key}`}
          deadline={
            <span className="flex items-center justify-end gap-2">
              <span className={DATE_CELL}>
                <DeadlinePicker
                  value={r.deadline}
                  onChange={deadline => o.update(r.key, { deadline })}
                  disabled={disabled}
                  aria-label={`Own date for ${stepName}`}
                  data-testid={`workflow-deadline-override-input-${index}-${r.key}`}
                />
              </span>
              {/* The globe's slot on the step's row: the dates share one right edge. */}
              <span className="size-6 shrink-0" aria-hidden />
            </span>
          }
          end={
            <DeleteButton
              size="icon-xs"
              onClick={() => o.remove(r.key)}
              disabled={disabled}
              aria-label="Remove this own date"
              data-testid={`workflow-deadline-override-remove-${index}-${r.key}`}
            />
          }
        >
          <span />
          <span />
          <span />
          <span className={cn('min-w-0', wide)}>
            <MultiCombobox
              options={o.optionsFor(r.key)}
              value={r.langs}
              onChange={langs => o.update(r.key, { langs })}
              placeholder="Languages"
              className="w-full"
              disabled={disabled}
              aria-label={`Languages with this own date for ${stepName}`}
              {...langPickerProps}
            />
          </span>
        </StepRowLine>
      ))}
      <StepRowLine withLanguages={withLanguages} deadline={null}>
        <span />
        <span />
        <span />
        <span className={cn('min-w-0', wide)}>
          <AddItemButton
            label="Add a date for other languages"
            onClick={o.add}
            disabled={disabled || !o.canAdd}
            className="min-h-input"
            testId={`workflow-deadline-override-add-${index}`}
          />
        </span>
      </StepRowLine>
    </div>
  )
}

/**
 * One step's date, read-only. When some language has a date of its own, the
 * chip carries how many and opens a card with those languages and their
 * dates; a language that is due with the step is not listed.
 */
export function StepDateChip({ index, stepName, deadline, overrides, targetLanguages }: Pick<OverridesProps, 'index' | 'stepName' | 'overrides' | 'targetLanguages'> & {
  deadline: string | null | undefined
}) {
  const own = targetLanguages.filter(l => overrides[l])
  const { children, ...chip } = { ...deadlineChipProps(deadline), 'data-testid': `workflow-deadline-${index}`, 'data-value': isoOrEmpty(deadline) }
  if (own.length === 0) return <Chip {...chip}>{children}</Chip>
  return (
    <Popover>
      <span className="relative inline-flex">
        <PopoverTrigger
          render={<ChipButton {...chip} aria-label={`${children}. Deadline per language, ${stepName}: ${own.length} with a date of their own`} />}
        >
          {children}
        </PopoverTrigger>
        {/* On the chip's corner; clicks go through it to the chip. */}
        <Badge variant="count-primary" pinned className="pointer-events-none" data-testid={`workflow-deadline-own-count-${index}`}>
          {own.length}
        </Badge>
      </span>
      <PopoverContent align="end" size="compact" className="w-auto" data-testid={`workflow-own-dates-${index}`}>
        <PopoverTitle>Deadline per language</PopoverTitle>
        <div className="grid grid-cols-[1fr_auto] items-center gap-x-6 gap-y-1.5">
          {own.map(l => (
            <Fragment key={l}>
              <LanguageCode code={l} />
              <Chip {...deadlineChipProps(overrides[l])} data-testid={`workflow-deadline-override-value-${index}-${l}`} data-value={isoOrEmpty(overrides[l])} />
            </Fragment>
          ))}
        </div>
      </PopoverContent>
    </Popover>
  )
}
