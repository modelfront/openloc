// The cells a project's step row shows when the step editor is set to one
// target language: that language's date, and which other languages run the
// step. Also the rule for taking a step off one language.
import { Chip } from '@/components/ui/chip'
import { DeadlinePicker } from '@/components/ui/deadline-picker'
import { LanguageCode } from '@/components/ui/language-code'
import { stepRunsFor, stepRunsForNone, withLanguageToggled } from '@/lib/workflow-steps'
import type { WorkflowStep } from '../WorkflowStepsEditor'
import { DATE_CELL } from './step-row-layout'

/** The steps without `index`'s step for `language`. A step left with no
 *  language goes away, as it would leave nothing to run. */
export function withoutStepFor(steps: WorkflowStep[], index: number, language: string, targetLanguages: string[]): WorkflowStep[] {
  const next = withLanguageToggled(steps[index], language, false)
  return stepRunsForNone(next, targetLanguages)
    ? steps.filter((_, i) => i !== index)
    : steps.map((s, i) => (i === index ? next : s))
}

/** The date `language`'s jobs get for the step: its own when it has one (with
 *  its code beside it), else the step's. A date picked here is the language's
 *  own; clearing it brings back the step's. */
export function LanguageDeadlineCell({ step, index, language, onChange }: {
  step: WorkflowStep
  index: number
  language: string
  onChange: (language_deadlines: Record<string, string>) => void
}) {
  const own = step.language_deadlines?.[language]
  const setOwn = (deadline: string | null) => {
    const next = { ...(step.language_deadlines ?? {}) }
    if (deadline) next[language] = deadline
    else delete next[language]
    onChange(next)
  }
  return (
    <span className="flex items-center justify-end gap-2">
      {own && <LanguageCode code={language} className="text-xs text-muted-foreground" data-testid={`workflow-deadline-own-${index}`} />}
      <span className={DATE_CELL}>
        <DeadlinePicker
          value={own ?? step.deadline}
          onChange={setOwn}
          aria-label={`Deadline for ${step.name || 'the new step'}, ${language.toUpperCase()}`}
          data-testid={`workflow-deadline-input-${index}`}
        />
      </span>
    </span>
  )
}

/** Which of the other target languages also run the step: "All languages",
 *  "Also DE, JA" or "Only FR". The step and its assignee are theirs too. */
export function OtherLanguagesNote({ step, index, language, targetLanguages }: {
  step: WorkflowStep
  index: number
  language: string
  targetLanguages: string[]
}) {
  const others = targetLanguages.filter(l => l !== language && stepRunsFor(step, l))
  const testId = `workflow-step-other-languages-${index}`
  if (others.length === targetLanguages.length - 1) return <Chip color="grey" size="small" className="justify-self-start" data-testid={testId}>All languages</Chip>
  return (
    <Chip color="grey" size="small" className="justify-self-start" data-testid={testId}>
      {others.length === 0 ? 'Only' : 'Also'}{' '}
      {(others.length === 0 ? [language] : others).map((code, i) => (
        <span key={code}>{i > 0 && ', '}<LanguageCode code={code} /></span>
      ))}
    </Chip>
  )
}
