// Workflow step deadlines, per target language.
//
// A project's jobs are one file per target language, so a step can be due on a
// different date per language. Which date wins is resolved server-side, where
// an assignment is written (internal/settings/step_deadlines.go); this file
// only renders and reports edits. Only human and hybrid steps have a deadline.
//
// `WorkflowStepsWithDeadlines` hangs a `StepDeadlineColumn` off the right end
// of each step's row, so every date belonging to a step lines up under the
// step's own. The open state lives in the list, because a row cannot call a
// hook per item. The rows of a language's own date are in
// `StepLanguageOverrides.tsx`.

import { useState, type ReactNode } from 'react'
import { DeadlinePicker } from '@/components/ui/deadline-picker'
import { Globe } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Chip } from '@/components/ui/chip'
import { LanguageCode } from '@/components/ui/language-code'
import { deadlineChipProps } from '@/lib/deadline'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'
import type { WorkflowStep } from '@/components/WorkflowStepsEditor'
import { WorkflowStepChips, type ChipStep, type StepNames } from './WorkflowStepChips'
import { isAutomatedStep, stepRunsFor, stepsVaryByLanguage } from '@/lib/workflow-steps'
import { StepLanguageSwitch } from './StepLanguageSwitch'
import { StepDateChip, StepLanguageOverrides, isoOrEmpty, ownDatesId } from './StepLanguageOverrides'
import { DATE_CELL } from './step-row-layout'

/** Everything one step's deadline controls need. `index` is the position in
 *  the FULL step list, so a write lands on the right row even though AI steps
 *  show no controls. */
interface StepDeadlineProps {
  steps: WorkflowStep[]
  index: number
  targetLanguages: string[]
  onChange: (steps: WorkflowStep[]) => void
  disabled?: boolean
}

/** A step carries a deadline unless it runs itself. */
function isDatable(step: Pick<WorkflowStep, 'step_type'>): boolean {
  return !isAutomatedStep(step.step_type)
}

/** How many of a step's languages carry a date of their own. */
function languagesSet(step: WorkflowStep, targetLanguages: string[]): number {
  const byLang = step.language_deadlines ?? {}
  return targetLanguages.filter(l => byLang[l]).length
}

function patch(p: StepDeadlineProps, change: Partial<WorkflowStep>) {
  p.onChange(p.steps.map((s, i) => (i === p.index ? { ...s, ...change } : s)))
}

/** Open state for the per-language blocks, keyed by step position. */
export function useStepLanguageDisclosure() {
  const [open, setOpen] = useState<Record<number, boolean>>({})
  return {
    isOpen: (index: number) => !!open[index],
    toggle: (index: number) => setOpen(prev => ({ ...prev, [index]: !prev[index] })),
  }
}

interface ColumnProps extends StepDeadlineProps {
  open: boolean
  onToggle: () => void
  /** The caller shows the open languages itself, under the step's row (the
   *  step editor's `StepOwnDateLines`); the column is then the date and the
   *  globe alone. */
  ownDatesBelow?: boolean
}

/**
 * One step's deadlines, as a column to hang off the right end of its row:
 *
 *                    [ Due in 4d ]  (globe)
 *     [ ES, FR ]     [ Due in 2d ]  (delete)
 *     [ + Add override per language ]
 *
 * Every date is a chip in the same words the project and job lists use, all
 * ending on one right edge so they read as a column. The globe opens the
 * per-language dates; it is tinted while any language carries one, so a
 * collapsed step still says so.
 */
export function StepDeadlineColumn({ open, onToggle, ownDatesBelow = false, ...p }: ColumnProps) {
  const step = p.steps[p.index]
  if (!isDatable(step)) return null

  const setCount = languagesSet(step, p.targetLanguages)
  const hasLanguages = p.targetLanguages.length > 0
  const row = 'flex items-center justify-end gap-2'
  const sectionId = ownDatesId(p.index)
  const langsHint = setCount > 0
    ? `Deadline override per language (${setCount} ${setCount === 1 ? 'language' : 'languages'} set)`
    : 'Deadline override per language'

  return (
    // `min-w-0`, not `shrink-0`: in a narrow container the 23.5rem override
    // block must shrink rather than overflow.
    <div className="flex min-w-0 flex-col gap-1.5">
      <div className={row}>
        <span className={DATE_CELL}>
          <DeadlinePicker
            value={step.deadline}
            onChange={deadline => patch(p, { deadline })}
            disabled={p.disabled}
            aria-label={`Deadline for ${step.name}`}
            data-testid={`workflow-deadline-input-${p.index}`}
          />
        </span>
        {hasLanguages && (
          <TooltipProvider delay={100}>
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    // Outline, not ghost: the frame is what says "clickable"
                    // for a glyph someone might otherwise read as decoration.
                    // The variant tints itself while aria-expanded, so an open
                    // step's button looks pressed.
                    variant="outline"
                    // icon-xs, not icon: these end a row beside a chip, and the
                    // deadline chips only form a column while the globe and the
                    // delete below it are the same size.
                    size="icon-xs"
                    onClick={onToggle}
                    disabled={p.disabled}
                    aria-expanded={open}
                    aria-controls={sectionId}
                    aria-label={`${langsHint}, ${step.name}`}
                    color={setCount > 0 ? 'primary' : undefined}
                    className="shrink-0"
                    data-testid={`workflow-deadline-langs-toggle-${p.index}`}
                  />
                }
              >
                <Globe aria-hidden />
              </TooltipTrigger>
              <TooltipContent className="text-xs">{langsHint}</TooltipContent>
            </Tooltip>
          </TooltipProvider>
        )}
      </div>
      {hasLanguages && open && !ownDatesBelow && (
        <div id={sectionId}>
          <StepLanguageOverrides
            // Remounts each time the section opens, which is deliberate: the
            // rows are derived from the saved overrides on mount, so there is
            // no second copy of the truth to keep in sync while it is closed.
            stepName={step.name}
            index={p.index}
            overrides={step.language_deadlines ?? {}}
            targetLanguages={p.targetLanguages}
            onChange={next => patch(p, { language_deadlines: next })}
            disabled={p.disabled}
            rowClassName={row}
          />
        </div>
      )}
    </div>
  )
}

/**
 * One step's date, read-only; its chip opens the dates of the languages that
 * have their own. With `language`, the date that language's jobs get, named
 * by its code when it is the language's own.
 */
function StepDeadlineView({ step, index, targetLanguages, language }: {
  step: WorkflowStep
  index: number
  targetLanguages: string[]
  language?: string | null
}) {
  if (!isDatable(step)) return null
  if (language != null) {
    const own = step.language_deadlines?.[language]
    const date = own || step.deadline
    return (
      <div className="flex items-center justify-end gap-2">
        {own && <LanguageCode code={language} className="text-gray-500 dark:text-gray-400" data-testid={`workflow-deadline-own-${index}`} />}
        <span className={DATE_CELL}>
          <Chip {...deadlineChipProps(date)} data-testid={`workflow-deadline-${index}`} data-value={isoOrEmpty(date)} />
        </span>
      </div>
    )
  }
  return (
    <span className={DATE_CELL}>
      <StepDateChip
        index={index}
        stepName={step.name}
        deadline={step.deadline}
        overrides={step.language_deadlines ?? {}}
        // A language the step does not run for has no task to date.
        targetLanguages={targetLanguages.filter(l => stepRunsFor(step, l))}
      />
    </span>
  )
}

interface ListProps {
  steps: WorkflowStep[]
  targetLanguages: string[]
  /** Absent: the deadlines are shown, not edited. */
  onChange?: (steps: WorkflowStep[]) => void
  disabled?: boolean
  /** Heads the rail with the Pre-translation row (see WorkflowStepChips). */
  pretranslation?: ReactNode
  /** Names from the project settings; see WorkflowStepChips. */
  names?: StepNames
  /** The language "Show steps for" shows, held by the caller (null = all
   *  steps), so the choice outlives this list. Absent: the list holds it. */
  language?: string | null
  onLanguageChange?: (language: string | null) => void
  'data-testid'?: string
}

/**
 * The read-only step list with each step's deadline column on the same row.
 * One list, not two: a step and when it is due are the same thought. Without
 * `onChange` the deadlines are read-only too: a step's date chip opens the
 * dates of the languages that have their own, and a list whose steps differ per
 * target language (any list with several, when the caller holds the choice)
 * gets the "Show steps for" choice above it.
 */
export function WorkflowStepsWithDeadlines({
  steps, targetLanguages, onChange, disabled, pretranslation, names, language: heldLanguage, onLanguageChange, 'data-testid': testId,
}: ListProps) {
  const langs = useStepLanguageDisclosure()
  const [ownPick, setOwnPick] = useState<string | null>(null)
  const picked = onLanguageChange ? heldLanguage ?? null : ownPick
  const setPicked = onLanguageChange ?? setOwnPick
  // A caller that holds the choice shares it with an editor, which offers it
  // on every project with several languages; this list offers it there too.
  const canPickLanguage = !onChange && targetLanguages.length > 1 && (onLanguageChange != null || stepsVaryByLanguage(steps))
  // A language taken off the project while it was picked shows all again.
  const language = canPickLanguage && picked != null && targetLanguages.includes(picked) ? picked : null

  const list = (
    <WorkflowStepChips
      steps={steps as ChipStep[]}
      pretranslation={pretranslation}
      names={names}
      forLanguage={language ?? undefined}
      data-testid={testId}
      trailing={i => onChange ? (
        <StepDeadlineColumn
          steps={steps}
          index={i}
          targetLanguages={targetLanguages}
          onChange={onChange}
          disabled={disabled}
          open={langs.isOpen(i)}
          onToggle={() => langs.toggle(i)}
        />
      ) : (
        <StepDeadlineView step={steps[i]} index={i} targetLanguages={targetLanguages} language={language} />
      )}
    />
  )
  if (!canPickLanguage) return list
  return (
    <div className="space-y-3">
      <StepLanguageSwitch targetLanguages={targetLanguages} value={language} onChange={setPicked} />
      {list}
    </div>
  )
}
