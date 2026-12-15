// Which picked jobs and tasks each action of the Tasks selection bar
// (BulkJobActionsBar) acts on. Eligibility is computed the same way the CAT
// editor buttons gate themselves (lib/project-logic and lib/current-task):
// Apply TM/MT need first-step + no running pipeline, Stop needs a running
// pipeline with no stop pending, Re-run needs a selected task in error, Skip
// AI step a selected Hybrid task whose AI run failed, Clear needs something
// clearable, Complete counts a task only when it is its job's active step,
// Assign skips finished steps, and Assign and Set deadline skip AI steps.
import type { Job } from '@/api'
import type { TaskState } from '@/lib/task-matrix'
import { canRerunTask, canSkipAIStep } from '@/lib/current-task'
import { canApplyTMorMT, canClearJob, canCompleteJob, canStopJob } from '@/lib/project-logic'
import { isAutomatedStep } from '@/lib/workflow-steps'
import { splitBlockedReason } from './BulkSplitButton'

/** One job's assignment for one workflow step, as a target of the step actions. */
export interface StepTarget {
  job: Job
  /** job_step_assignments.id */
  assignmentId: number
  status: string
  /** An `ai` step runs by itself: nobody is assigned to it, and it has no deadline. */
  stepType: string
  /** The task's matrix state — `error` is the job's failure painted on its current task. */
  state: TaskState
  stepName: string
  deadline: string | null
  /** Who has the task now: a person of the org, or a vendor org (never its person). */
  assignedTo: number | null
  vendorOrgId: number | null
  holderName: string | null
  /** Split into parts: each part has its own linguist, set in the Split dialog. */
  split: boolean
  /** The workflow step the task is of (workflow_steps.id). */
  workflowStepId: number
  /** The filtered view the task is joined in; its tasks hold the linguists. */
  viewId: number | null
  /** That view is done: its files have moved on, so it is never cancelled. */
  viewDone?: boolean
}

/** Why the selected tasks Assign leaves out are left out, each reason once:
 *  "completed, split into parts or in a filtered view". */
export function assignSkipReason(skipped: readonly StepTarget[]): string {
  const reasons = [
    skipped.some(t => t.status === 'completed') && 'completed',
    skipped.some(t => t.status !== 'completed' && isAutomatedStep(t.stepType)) && 'an automated step',
    skipped.some(t => t.status !== 'completed' && t.split) && 'split into parts',
    skipped.some(t => t.status !== 'completed' && t.viewId != null) && 'in a view',
  ].filter((r): r is string => !!r)
  return reasons.length < 2 ? reasons.join('') : `${reasons.slice(0, -1).join(', ')} or ${reasons.at(-1)}`
}

/** Each action's eligible subset of the selection. */
export function bulkJobEligibility(selectedJobs: Job[], stepTargets: StepTarget[], isManager: boolean) {
  const tmMtEligible = selectedJobs.filter(canApplyTMorMT)
  // A finished step has nobody left to hand it to.
  // An automated step runs by itself: it takes neither a person nor a deadline.
  const assignEligible = stepTargets.filter(t => t.status !== 'completed' && !isAutomatedStep(t.stepType) && !t.split && t.viewId == null)
  // One split task: Assign opens the Split dialog, where each part gets its
  // linguist. Several: Assign has nothing it can hand out.
  const assignOpensSplit = assignEligible.length === 0 && stepTargets.length === 1 && stepTargets[0].split
    && splitBlockedReason(stepTargets) === null
  const assignBlocked = assignEligible.length === 0 && stepTargets.length > 1 && stepTargets.every(t => t.split && t.status !== 'completed')
    ? 'These tasks are split into parts. Select one to pick its linguists.'
    : undefined
  const deadlineEligible = stepTargets.filter(t => !isAutomatedStep(t.stepType))
  const clearEligible = selectedJobs.filter(canClearJob)
  // Complete advances a job's active step, so a task counts only when it is
  // that step. A task joined in a filtered view completes through the view's
  // tasks, which the server keeps to.
  const completeEligible = [
    ...new Map(stepTargets.filter(t => t.assignmentId === t.job.workflow_step?.id && t.viewId == null).map(t => [t.job.id, t.job])).values(),
  ].filter(canCompleteJob)
  const stopEligible = selectedJobs.filter(canStopJob)
  // Re-run repeats a failed job's automation, so it counts each job once,
  // from a selected task in error.
  const rerunEligible = [
    ...new Map(stepTargets.filter(t => t.state === 'error').map(t => [t.job.id, t.job])).values(),
  ].filter(j => canRerunTask(j, isManager))
  // Skip AI step clears a hybrid step's AI error, from a selected task in error.
  const skipAIEligible = [
    ...new Map(stepTargets
      .filter(t => t.state === 'error' && canSkipAIStep(t.job, { status: t.status, step_type: t.stepType }, isManager))
      .map(t => [t.job.id, t.job])).values(),
  ]
  // Summed upper-bound counts for the clear dialog (server skips locked rows).
  const clearCounts = {
    non_confirmed: clearEligible.reduce((n, j) => n + j.counts.clearable_non_confirmed, 0),
    all: clearEligible.reduce((n, j) => n + j.counts.clearable_all, 0),
  }
  return {
    tmMtEligible, assignEligible, assignOpensSplit, assignBlocked, deadlineEligible, clearEligible,
    completeEligible, stopEligible, rerunEligible, skipAIEligible, clearCounts,
  }
}
