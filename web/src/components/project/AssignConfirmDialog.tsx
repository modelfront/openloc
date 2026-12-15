// The Tasks tab's Assign asks before it writes: picking a name from the menu
// opens this summary — who, on which steps, which tasks (language, file,
// deadline) and whose tasks it takes over — and only
// "Assign" sends the request.

import type { AssignTarget } from '@/api'
import ConfirmDialog from '@/components/ConfirmDialog'
import { Chip } from '@/components/ui/chip'
import { LanguageCode } from '@/components/ui/language-code'
import { deadlineChipProps } from '@/lib/deadline'
import { count, countIs } from '@/lib/plural'
import { stepLabel } from '@/lib/task-matrix'
import type { StepTarget } from './bulk-job-actions-eligibility'
import { Hint } from '@/components/ui/tooltip'

/** Who the Assign menu picked: a member of the org, or a vendor's queue. */
export interface AssignPick {
  to: AssignTarget
  name: string
  /** The member's role, or "Vendor". */
  detail: string
}

/** Tasks listed by name before the rest collapse into "+N more". */
export const ASSIGN_LIST_MAX = 5

interface Props {
  pick: AssignPick | null
  /** The tasks the request will carry (open, human steps). */
  targets: StepTarget[]
  /** Selected tasks left out, and why (`assignSkipReason`). */
  skippedCount: number
  skippedReason: string
  onCancel: () => void
  onConfirm: (pick: AssignPick) => void
}

/** Whether the task is already with the picked person, or with the picked vendor (whichever of its people has it). */
function heldByPick(t: StepTarget, to: AssignTarget): boolean {
  if ('user_id' in to) return t.vendorOrgId == null && t.assignedTo === to.user_id
  return t.vendorOrgId === to.vendor_org_id
}

export function AssignConfirmDialog({ pick, targets, skippedCount, skippedReason, onCancel, onConfirm }: Props) {
  if (!pick) return null
  const toPerson = 'user_id' in pick.to
  const already = targets.filter(t => heldByPick(t, pick.to))
  const moving = targets.filter(t => !heldByPick(t, pick.to))
  const takenFrom = [...new Set(moving.map(t => t.holderName).filter((n): n is string => !!n))]
  const steps = [...new Set(targets.map(t => stepLabel(t.stepName)))]

  return (
    <ConfirmDialog
      open
      onOpenChange={o => { if (!o) onCancel() }}
      title="Confirm assignment"
      description={`Assign ${count(targets.length, 'task')} to ${pick.name}?`}
      actionLabel="Assign"
      variant="default"
      size="wide"
      testId="assign-confirm-btn"
      onConfirm={() => onConfirm(pick)}
      details={
        <div className="space-y-3 text-left" data-testid="assign-confirm-summary">
          <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
            <dt>Assign to</dt>
            <dd className="text-foreground" data-testid="assign-confirm-who">
              {pick.name} <span className="text-muted-foreground">· {toPerson ? pick.detail : "Vendor's queue"}</span>
            </dd>
            <dt>{steps.length === 1 ? 'Step' : 'Steps'}</dt>
            <dd className="text-foreground">{steps.join(', ')}</dd>
          </dl>
          <ul className="divide-y rounded-md border" data-testid="assign-confirm-tasks">
            {targets.slice(0, ASSIGN_LIST_MAX).map(t => (
              <li key={t.assignmentId} className="flex items-center gap-2 px-3 py-1.5">
                <LanguageCode code={t.job.target_language} />
                <Hint label={t.job.file_name}><span className="min-w-0 flex-1 truncate text-foreground">{t.job.file_name}</span></Hint>
                {/* One step is named once, above the list; a line names its step only when the tasks differ. */}
                {steps.length > 1 && <span className="shrink-0 text-xs">{stepLabel(t.stepName)}</span>}
                <Chip className="shrink-0" {...deadlineChipProps(t.deadline)} />
              </li>
            ))}
            {targets.length > ASSIGN_LIST_MAX && (
              <li className="px-3 py-1.5 text-xs">+{targets.length - ASSIGN_LIST_MAX} more</li>
            )}
          </ul>
          {takenFrom.length > 0 && (
            <p data-testid="assign-confirm-takeover">Takes over from {takenFrom.join(', ')}.</p>
          )}
          {already.length > 0 && (
            <p data-testid="assign-confirm-already">{countIs(already.length, 'task')} already with {pick.name}.</p>
          )}
          {skippedCount > 0 && (
            <p data-testid="assign-confirm-skipped">
              {countIs(skippedCount, 'selected task')} left out: {skippedReason}.
            </p>
          )}
        </div>
      }
    />
  )
}
