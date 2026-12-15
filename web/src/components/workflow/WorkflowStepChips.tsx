// A workflow's steps wherever they are shown read-only — the Workflows list,
// the project / template Workflow tab, the wizard — as a vertical stepper:
// numbered dots on a rail, then the name, then a second column that opens with
// the step type's icon (who acts) and carries the AI router (in the type's
// colour) and who picks the step up (or "Automated"). Pre-translation, when it
// runs, heads the rail the same way: the MT icon in its dot instead of a
// number, since it happens before step 1, and the AI icon before its MT
// router — MT is AI too. One component, so the library and a project read the
// same. With `selection`, each step is also a radio, for a dialog that asks
// "which step?" (Reject's target). With `forLanguage`, the rail is one target
// language's workflow: only the steps that run for it, numbered as its jobs
// walk them.
import { Fragment, useId, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { listAIRouters, listAssignableVendors, listMembers } from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { cn } from '@/lib/utils'
import { EditableTitle } from '@/components/list/EditableTitle'
import { chipTextClass } from '@/components/ui/chip'
import {
  AIStepChip,
  STEP_TYPE_CHIPS,
  STEP_TYPE_PRESETS,
  type StepTypePresetKey,
} from '@/components/ui/chip-presets'
import { isAutomatedStep, stepLanguageScope, stepRunsFor } from '@/lib/workflow-steps'
import { LanguageCode } from '@/components/ui/language-code'
import type { StepLanguageScope } from '../../api'
import { StepRouterNote } from './StepRouterNote'
import { VendorName } from '@/components/vendor-org/VendorName'
import { Hint } from '@/components/ui/tooltip'

/** The fields a step needs to render as a chip. Names may come pre-resolved
 *  (the list endpoint joins them) or be looked up here from the ids. */
export interface ChipStep {
  name: string
  step_type: string
  /** null = a pre-library ("custom") row; undefined = not applicable. */
  step_definition_id?: number | null
  ai_router_id?: number | null
  ai_router_name?: string | null
  default_assignee?: number | null
  assignee_name?: string | null
  /** A vendor organization the step's tasks go to, instead of a person. */
  default_vendor_tenant_id?: number | null
  /** A project's step that runs only for some target languages; absent or
   *  `all` shows nothing. */
  language_scope?: StepLanguageScope
  scope_languages?: string[]
}

/** Names the project settings resolved (GET /settings `names`), by id. With
 *  them the rail reads no org list and links nowhere: a portal customer's
 *  read-only view of their own request. */
export interface StepNames {
  users: Record<number, string>
  ai_routers: Record<number, string>
  vendors: Record<number, string>
}

const PretranslateIcon = STEP_TYPE_PRESETS.pretranslate.Icon

/** Makes each step a radio: one step picked, some not pickable. */
export interface StepSelection {
  /** The picked step's index, or null. */
  value: number | null
  onChange: (index: number) => void
  /** Why a step cannot be picked, shown on hover; undefined = pickable. */
  blockReason?: (index: number) => string | undefined
  'aria-label': string
}

export function WorkflowStepChips({ steps, className, trailing, pretranslation, selection, names, forLanguage, 'data-testid': testId }: {
  steps: ChipStep[]
  /** Merged onto the container (spacing against the caller's layout). */
  className?: string
  /** Rendered at the right end of a step's row — the project screens put the
   *  step's deadline column there. Return null for a step that should show none. */
  trailing?: (index: number) => ReactNode
  /** Heads the rail with the Pre-translation row; what is given follows its
   *  name (the MT router link, "→ Automated"). */
  pretranslation?: ReactNode
  selection?: StepSelection
  names?: StepNames
  /** A target language code: the rail shows that language's workflow. */
  forLanguage?: string
  'data-testid'?: string
}) {
  const radioName = useId()
  const lookup = !names
  const { data: routers } = useQuery({ queryKey: queryKeys.aiRouters.all, queryFn: listAIRouters, enabled: lookup })
  const { data: members } = useQuery({ queryKey: queryKeys.members.all, queryFn: listMembers, enabled: lookup })
  const hasVendorDefault = steps.some(s => s.default_vendor_tenant_id != null)
  const { data: vendors } = useQuery({ queryKey: queryKeys.vendorOrgs.assignable, queryFn: listAssignableVendors, enabled: lookup && hasVendorDefault })
  // A step's number is its place among the steps shown: the project's order,
  // or the one language's.
  const runs = steps.map(s => forLanguage == null || stepRunsFor(s, forLanguage))
  const rows = runs.filter(Boolean).length + (pretranslation ? 1 : 0)
  const numberOf = (i: number) => runs.slice(0, i + 1).filter(Boolean).length
  return (
    <div
      className={cn('relative', rows > 0 && 'ml-3.5 pl-[26px]', className)}
      data-testid={testId}
      role={selection ? 'radiogroup' : undefined}
      aria-label={selection?.['aria-label']}
    >
      {rows === 0 && <span className="text-xs text-muted-foreground">No steps yet.</span>}
      {rows > 1 && (
        <span aria-hidden className="absolute bottom-4 left-[9px] top-4 w-px bg-gray-300 dark:bg-gray-700" />
      )}
      {/* Two columns — name + type icon, then annotations — so the routers
          and assignees line up down the rail. A long name truncates, full text
          in the tooltip, rather than pushing its row's columns out. */}
      {pretranslation && (
        <div className="relative flex w-full items-center gap-2 py-1.5" data-testid="workflow-pretranslation">
          <span
            aria-hidden
            className="absolute -left-[26px] top-1/2 flex size-5 -translate-y-1/2 items-center justify-center rounded-full border border-primary bg-card text-primary"
          >
            <PretranslateIcon className="size-3" />
          </span>
          <span className="flex w-full min-w-0 items-center gap-2 text-sm">
            <span className="w-36 shrink-0 truncate font-medium">Pre-translation</span>
            <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
              <AIStepChip iconOnly className="shrink-0 px-1 py-0" />
              {pretranslation}
            </span>
          </span>
        </div>
      )}
      {steps.map((s, i) => {
        // With `names` a user without a name reads as no one: never their email.
        const assigneeName = names
          ? (s.default_assignee != null ? names.users[s.default_assignee] || null : null)
          : s.assignee_name ?? (s.default_assignee != null ? members?.find(m => m.id === s.default_assignee)?.name : undefined) ?? null
        const assigneeDeleted = !names && s.default_assignee != null && !assigneeName && (s.assignee_name === null || members !== undefined)
        const vendorName = s.default_vendor_tenant_id != null
          ? (names ? names.vendors[s.default_vendor_tenant_id] : vendors?.find(v => v.id === s.default_vendor_tenant_id)?.name)
          : undefined
        const routerStep = names && s.ai_router_id != null ? { ...s, ai_router_name: names.ai_routers[s.ai_router_id] ?? null } : s
        // `step_type` is a free string on the wire, so an unrecognised value
        // reads as a human step. The testid keeps the RAW value, so such a
        // value stays visible to a test asserting on it.
        const typeKey = (s.step_type in STEP_TYPE_PRESETS ? s.step_type : 'human') as StepTypePresetKey
        const StepTypeChip = STEP_TYPE_CHIPS[typeKey]
        if (!runs[i]) return null
        const scope = stepLanguageScope(s)
        const blocked = selection?.blockReason?.(i)
        const Row = selection ? 'label' : 'div'
        return (
          <div key={i} className="flex w-full flex-col gap-1.5">
            {/* The row is full width so `trailing` can sit at its right edge. */}
            <Hint label={blocked}>
              <Row
                className={cn('relative flex w-full items-center gap-2 py-1.5', selection && (blocked ? 'opacity-50' : 'cursor-pointer'))}
                data-testid={selection ? `workflow-step-option-${i}` : undefined}
                data-disabled={blocked ? true : undefined}
              >
                <span
                  aria-hidden
                  className="absolute -left-[26px] top-1/2 flex size-5 -translate-y-1/2 items-center justify-center rounded-full border border-primary bg-card text-[11px] font-medium text-primary"
                  data-testid={`workflow-step-dot-${i}`}
                >
                  {numberOf(i)}
                </span>
                {selection && (
                  <input
                    type="radio"
                    name={radioName}
                    checked={selection.value === i}
                    disabled={!!blocked}
                    onChange={() => selection.onChange(i)}
                    className="shrink-0 accent-primary"
                    data-testid={`workflow-step-pick-${i}`}
                  />
                )}
                {/* The notes stay beside the name, wrapping there, while 8rem is
                    left for them; on a phone, where the due date takes half of
                    the row, they go under the name instead of running over the
                    due date and the next row. The 8rem needs a list as wide as
                    its container, not one sized to its content. */}
                <span className="flex w-full min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5 text-sm" data-testid={`workflow-step-badge-${i}`}>
                  <span className="flex w-36 max-w-full shrink-0">
                    <EditableTitle name={s.name} canEdit={false} className="font-medium" />
                  </span>
                  <span className="flex min-w-0 grow basis-32 flex-wrap items-center gap-x-2 gap-y-0.5">
                  <StepTypeChip iconOnly className="shrink-0 px-1 py-0" data-testid={`step-type-${s.step_type}`} />
                  {s.step_definition_id === null && <Hint label="Not a library step"><span className="text-gray-400">(custom)</span></Hint>}
                  <StepRouterNote step={routerStep} routers={routers} plain={!!names} />
                  {isAutomatedStep(s.step_type) ? (
                    <span className="text-gray-500">→ Automated</span>
                  ) : s.default_vendor_tenant_id != null ? (
                    <span className="flex items-center gap-1 text-gray-500">
                      → <VendorName size="small" name={vendorName ?? 'Vendor'} />
                    </span>
                  ) : assigneeName ? (
                    <span className="text-gray-500">→ {assigneeName}</span>
                  ) : assigneeDeleted ? (
                    <Hint label="Assignee was deactivated. Edit this step to re-assign."><span className={cn('italic', chipTextClass('red'))}>→ (deleted user)</span></Hint>
                  ) : null}
                  {forLanguage == null && scope.language_scope !== 'all' && (
                    <span className="text-gray-500" data-testid={`workflow-step-runs-for-${i}`}>
                      · {scope.language_scope === 'only' ? 'only' : 'all except'}{' '}
                      {scope.scope_languages.map((code, k) => (
                        <Fragment key={code}>{k > 0 && ', '}<LanguageCode code={code} /></Fragment>
                      ))}
                    </span>
                  )}
                  </span>
                </span>
                {trailing?.(i)}
              </Row>
            </Hint>
          </div>
        )
      })}
    </div>
  )
}
