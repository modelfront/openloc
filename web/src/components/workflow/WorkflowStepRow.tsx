// One row of WorkflowStepsEditor: grip, number, step picker, default
// assignee, the deadline column on a project, and the trailing delete. On a
// project with several target languages the row also says which of them the
// step runs for. `WorkflowStepHeadings` names a project's columns. A step's
// globe opens the dates of the languages that have their own, as lines under
// its row; all of them sit on the columns of `StepRowLine`. Set to one target
// language, the row edits that language's date instead, says which other
// languages run the step, and its remove takes the step off that language.
//
// A locked row is one jobs have reached (or one before it): its grip is a lock
// that says why, its step cannot be swapped and it has no delete, but its
// assignee, deadline and languages stay editable — they decide who, when and
// for which jobs, not what.
import { useMemo, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Lock } from 'lucide-react'
import { Combobox, type ComboboxAction } from '@/components/ui/combobox'
import { DeleteButton } from '@/components/ui/delete-button'
import { SectionInfo } from '@/components/ui/section-info'
import { STEP_TYPE_CHIPS, VendorOrgChip } from '@/components/ui/chip-presets'
import { listStepDefaultCandidates, type AIRouter, type AssignableVendor, type LimitVerdict, type Member } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { isAutomatedStep, runsAIStep, stepRunsFor } from '@/lib/workflow-steps'
import type { WorkflowStep } from '../WorkflowStepsEditor'
import { StepDeadlineColumn } from './WorkflowDeadlines'
import { StepOwnDateLines } from './StepLanguageOverrides'
import { StepRowLine } from './step-row-layout'
import { StepLanguagesPicker } from './StepLanguagesPicker'
import { LanguageDeadlineCell, OtherLanguagesNote, withoutStepFor } from './StepLanguageCells'
import { StepRouterNote } from './StepRouterNote'
import { Hint } from '@/components/ui/tooltip'

export interface StepOption {
  value: string
  label: string
  chip: ReactNode
}

/** What a project's step sets per target language (its deadlines and the
 *  languages it runs for); absent outside a project. */
export interface RowDeadlines {
  targetLanguages: string[]
  open: boolean
  onToggle: () => void
  /** The editor shows one target language's steps: the row edits that
   *  language's date, says which other languages run the step, and its
   *  remove takes the step off this language only. */
  language?: string
}

interface Props {
  steps: WorkflowStep[]
  index: number
  onChange: (steps: WorkflowStep[]) => void
  stepOptions: StepOption[]
  newStepActions: ComboboxAction[]
  onPickDefinition: (index: number, value: string) => void
  /** Who the assignee picker offers (the project's language-pair filter). */
  assignees: Member[]
  /** Every member, to name the current pick; undefined while loading, so no
   *  assignee reads as deleted yet. */
  members: Member[] | undefined
  /** For an AI step's router line; undefined while loading. */
  routers: AIRouter[] | undefined
  /** Vendor organizations a step may default to; undefined offers none (the
   *  library, whose workflows have no vendors). */
  vendors?: AssignableVendor[]
  deadlines?: RowDeadlines
  /** The drag grip, for a row in the sortable part of the list. */
  grip?: ReactNode
  /** The number shown; default the row's place in the whole list. */
  number?: number
}

/** With one target language there is nothing to choose between. */
const hasLanguageChoice = (targetLanguages: string[]) => targetLanguages.length > 1

/** The column names over a project's step rows. Each control carries its own
 *  accessible name, so the headings are for the eye only. */
export function WorkflowStepHeadings({ targetLanguages, language }: { targetLanguages: string[]; language?: string }) {
  const scoped = hasLanguageChoice(targetLanguages)
  return (
    <div className="text-xs text-gray-500 dark:text-gray-400" aria-hidden data-testid="workflow-step-headings">
      {/* Over the date chip: the globe beside it takes the padding's width.
          One language's rows have no globe. */}
      <StepRowLine
        heading
        withLanguages={scoped}
        deadline={language ? <span>Deadline for {language.toUpperCase()}</span> : <span className="pr-8">Deadline</span>}
      >
        <span />
        <span />
        <span>Step</span>
        <span>Default assignee</span>
        {scoped && <span>{language ? 'Other languages' : 'Runs for'}</span>}
      </StepRowLine>
    </div>
  )
}

function lockReason(step: WorkflowStep): string {
  const n = step.reached_jobs ?? 0
  return n > 0
    ? `${n} ${n === 1 ? 'job has' : 'jobs have'} reached this step, so it keeps its place. You can still change its assignee, deadline and languages.`
    : 'Jobs have reached a later step, so this one keeps its place. You can still change its assignee, deadline and languages.'
}

export function WorkflowStepRow({
  steps, index, onChange, stepOptions, newStepActions, onPickDefinition, assignees, members, routers, vendors, deadlines, grip, number,
}: Props) {
  const step = steps[index]
  const locked = !!step.locked
  const isLegacy = step.step_definition_id == null && step.id != null
  const pickerValue = step.step_definition_id != null ? String(step.step_definition_id) : isLegacy ? `legacy:${step.id}` : ''
  const LegacyStepTypeChip = STEP_TYPE_CHIPS[step.step_type]
  const options = isLegacy
    ? [{ value: `legacy:${step.id}`, label: `${step.name} (custom)`, chip: <LegacyStepTypeChip /> }, ...stepOptions]
    : stepOptions
  const assigneeID = step.default_assignee
  const current = assigneeID != null ? members?.find(m => m.id === assigneeID) : undefined
  // Deleted: no longer a member. A member the filter does not offer stays
  // picked under their own name.
  const isStaleAssignee = assigneeID != null && members !== undefined && !current
  const currentOutsideFilter = current && !assignees.some(m => m.id === current.id)
  const vendorID = step.default_vendor_tenant_id
  // A vendor no longer the org's (removed, or its access ended) stays picked
  // until someone picks another.
  const isStaleVendor = vendorID != null && vendors !== undefined && !vendors.some(v => v.id === vendorID)
  const defaultValue = vendorID != null ? `v:${vendorID}` : assigneeID != null ? String(assigneeID) : ''
  // Who the step's limits let take it: a person or vendor whose steps refuse
  // it is greyed out. The pick the step already has stays usable.
  const defID = step.step_definition_id
  const { data: verdicts } = useQuery({
    queryKey: queryKeys.assignCandidates.step(defID ?? 0),
    queryFn: () => listStepDefaultCandidates(defID!),
    enabled: defID != null && !isAutomatedStep(step.step_type),
  })
  const refused = (v: LimitVerdict | undefined, value: string) =>
    v != null && !v.qualified && value !== defaultValue ? { disabled: true, chip: 'Unavailable' } : {}
  const byID = useMemo(() => ({
    members: new Map((verdicts?.members ?? []).map(m => [m.id, m])),
    vendors: new Map((verdicts?.vendor_orgs ?? []).map(v => [v.id, v])),
  }), [verdicts])
  const memberVerdict = (id: number) => byID.members.get(id)
  const vendorVerdict = (id: number) => byID.vendors.get(id)
  const memberOptions = assignees.map(m => ({ value: String(m.id), label: m.name, ...refused(memberVerdict(m.id), String(m.id)) }))
  const vendorOptions = (vendors ?? []).map(v => ({ value: `v:${v.id}`, label: v.name, chip: <VendorOrgChip />, ...refused(vendorVerdict(v.id), `v:${v.id}`) }))
  // Whoever the step's limits refuse sits at the bottom, below everyone who may take it.
  const open = (o: { disabled?: boolean }) => !o.disabled
  const patch = (change: Partial<WorkflowStep>) => onChange(steps.map((s, i) => (i === index ? { ...s, ...change } : s)))
  const scoped = deadlines != null && hasLanguageChoice(deadlines.targetLanguages)
  const language = deadlines?.language
  const removed = language ? withoutStepFor(steps, index, language, deadlines.targetLanguages) : steps.filter((_, i) => i !== index)
  // Taking a locked step off one language is fine; removing it is not.
  const canRemove = !locked || removed.length === steps.length

  return (
    <div className="space-y-1 text-sm" data-testid={`workflow-step-row-${index}`} data-locked={locked ? 'true' : undefined}>
      <StepRowLine
        withLanguages={scoped}
        // Holds the column's place on an automated step, which has none, so
        // the deletes stay in one column.
        deadline={deadlines && (language ? (
          !isAutomatedStep(step.step_type) && (
            <LanguageDeadlineCell step={step} index={index} language={language} onChange={language_deadlines => patch({ language_deadlines })} />
          )
        ) : (
          <StepDeadlineColumn
            steps={steps}
            index={index}
            targetLanguages={deadlines.targetLanguages}
            onChange={onChange}
            open={deadlines.open}
            onToggle={deadlines.onToggle}
            ownDatesBelow
          />
        ))}
        end={canRemove && (
          <DeleteButton
            aria-label={language ? `Remove ${step.name || 'step'} from ${language.toUpperCase()}` : 'Remove step'}
            onClick={() => onChange(removed)}
            data-testid={`workflow-step-remove-${index}`}
          />
        )}
      >
        <span className="flex justify-center">
          {locked ? (
            <SectionInfo icon={Lock} label="Locked step" data-testid={`workflow-step-locked-${index}`}>
              {lockReason(step)}
            </SectionInfo>
          ) : grip}
        </span>
        <span className="text-gray-400 tabular-nums" data-testid={`workflow-step-number-${index}`}>{number ?? index + 1}.</span>
        <Combobox
          value={pickerValue}
          onChange={v => { if (!v.startsWith('legacy:')) onPickDefinition(index, v) }}
          options={options}
          actions={newStepActions}
          disabled={locked}
          placeholder="Choose a step…"
          searchPlaceholder="Search steps…"
          emptyText="No step with that name — create it in the step library."
          aria-invalid={pickerValue === ''}
          className="min-w-0 w-full"
          contentClassName="w-80"
          aria-label="Workflow step"
          data-testid={`workflow-step-picker-${index}`}
        />
        {isAutomatedStep(step.step_type) ? (
          <Hint label="An automated step completes itself — nobody is assigned">
            <span className="px-2 text-xs text-gray-500 dark:text-gray-400" data-testid={`workflow-step-automated-${index}`}>
              Automated
            </span>
          </Hint>
        ) : (
          <Combobox
            value={defaultValue}
            onChange={v => patch(v.startsWith('v:')
              ? { default_vendor_tenant_id: Number(v.slice(2)), default_assignee: undefined }
              : { default_assignee: v === '' ? undefined : Number(v), default_vendor_tenant_id: undefined })}
            options={[
              { value: '', label: 'No default' },
              ...(isStaleAssignee ? [{ value: String(assigneeID), label: '(deleted user — pick replacement)' }] : []),
              ...(currentOutsideFilter ? [{ value: String(current.id), label: current.name }] : []),
              ...memberOptions.filter(open),
              ...(isStaleVendor ? [{ value: `v:${vendorID}`, label: '(vendor no longer available — pick replacement)' }] : []),
              ...vendorOptions.filter(open),
              ...memberOptions.filter(o => !open(o)),
              ...vendorOptions.filter(o => !open(o)),
            ]}
            data-testid={`workflow-step-assignee-${index}`}
            aria-invalid={isStaleAssignee || isStaleVendor}
            className="min-w-0 w-full"
            aria-label="Default assignee"
          />
        )}
        {scoped && language && (
          <OtherLanguagesNote step={step} index={index} language={language} targetLanguages={deadlines.targetLanguages} />
        )}
        {scoped && !language && (
          <StepLanguagesPicker
            index={index}
            scope={step.language_scope ?? 'all'}
            languages={step.scope_languages ?? []}
            targetLanguages={deadlines.targetLanguages}
            onChange={patch}
          />
        )}
      </StepRowLine>
      {deadlines?.open && !language && !isAutomatedStep(step.step_type) && (
        <StepOwnDateLines
          stepName={step.name}
          index={index}
          overrides={step.language_deadlines ?? {}}
          // A language the step does not run for has no task to date; one that
          // already carries a date stays, so it can be taken off.
          targetLanguages={deadlines.targetLanguages.filter(l => stepRunsFor(step, l) || !!step.language_deadlines?.[l])}
          withLanguages={scoped}
          onChange={language_deadlines => patch({ language_deadlines })}
        />
      )}
      {/* Under the picker: which router the AI step runs, and what is wrong with it. */}
      {runsAIStep(step.step_type) && (
        <div className="flex flex-wrap items-center gap-x-2 pl-14 text-xs" data-testid={`workflow-step-router-${index}`}>
          <StepRouterNote step={step} routers={routers} />
        </div>
      )}
    </div>
  )
}
