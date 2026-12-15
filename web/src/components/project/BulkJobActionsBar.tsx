// BulkJobActionsBar — appears above the Tasks matrix once tasks are
// selected, and owns every action on them. Each action fans out across the
// selection via useBulkJobActions. The CAT editor keeps its own per-job
// buttons, among them the manager re-run of a healthy AI step; Re-run here
// repeats the automation that failed a job.
//
// Open in editor opens the selected jobs in one CAT editor grid (one project,
// one target language), or the single-file editor for one job.
//
// Two kinds of action. The step actions — Assign, Set deadline, Complete
// step — act on the exact steps picked (`stepTargets`), so a later Review
// step can be assigned before it starts. The job actions — Download,
// Update from file, Pre-translate, Stop, Re-run, Skip AI step, Clear, Delete —
// run on the jobs those tasks belong to; Update from file takes exactly one.
//
// Which tasks each action takes is bulk-job-actions-eligibility. Ineligible
// selections are skipped and reported in the summary toast, never acted on.
//
// On an archived project only Open in editor, Download and Stop stay on: the
// eligibility predicates refuse every write, and Pre-translate says why.
//
// Permission gating mirrors the routes (internal/api/api.go): Assign, Set
// deadline, Clear, Delete and Skip AI step are manager-only; Re-run of an
// AI-step error is manager-only, Re-run of a pre-translation error is open; Apply*, Stop and
// Complete are open (the backend re-checks assignee/role). Update from file is
// open to everyone (the backend checks a linguist holds the task).

import { useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { Upload } from 'lucide-react'

import {
  advanceJobStep,
  pretranslateProject,
  assignProjectTasks,
  MAX_ASSIGN_TASKS,
  clearJobTranslations,
  completeJob,
  deleteJob,
  rerunJob,
  skipJobAIStep,
  setStepDeadline,
  stopJob,
  type ClearScope,
  type Job,
} from '../../api'
import { useBulkJobActions } from '../../hooks/useBulkJobActions'
import { BulkAssignMenu } from './BulkAssignMenu'
import { AssignConfirmDialog, type AssignPick } from './AssignConfirmDialog'
import { BULK_COMPLETE_CLAUSE } from '../../lib/completion-copy'
import { warnHeldSkipped } from '../../lib/segment-bulk'
import { Button } from '../ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '../ui/dropdown-menu'
import ClearTranslationsDialog from '../ClearTranslationsDialog'
import ConfirmDialog from '../ConfirmDialog'
import { DownloadMenu } from './DownloadMenu'
import { BulkButton } from './BulkButton'
import { ImportFileAction } from './ImportFileAction'
import { BulkDeadlineButton } from './BulkDeadlineButton'
import { BulkSplitButton } from './BulkSplitButton'
import { assignSkipReason, bulkJobEligibility, type StepTarget } from './bulk-job-actions-eligibility'
import { BulkFilteredViewButton } from './BulkFilteredViewButton'
import { BulkCancelViewButton } from './BulkCancelViewButton'
import { ARCHIVED_HINT } from '@/lib/task-edit'
import { SelectionBar, SelectionBarDivider } from '@/components/list/SelectionBar'
import { editorScopePath, openEditorTab } from '@/lib/editor-link'
import { openTogetherBlock } from '@/lib/editor-scope'
import { UPDATE_FROM_FILE, updateFromFileHint } from '@/lib/file-update'
import { useProjectMTRouter } from '@/hooks/useProjectMTRouter'
import { chunk } from '@/lib/utils'


interface Props {
  projectId: number
  /** The resolved Job objects for the current selection. */
  selectedJobs: Job[]
  /** The selected tasks — what the step actions act on. */
  stepTargets: StepTarget[]
  isManager: boolean
  onClear: () => void
  /** More manager actions on the picked tasks, at the end of the bar. */
  extraActions?: ReactNode
}

export function BulkJobActionsBar({ projectId, selectedJobs, stepTargets, isManager, onClear, extraActions }: Props) {
  const { run, runQueued, runningAction } = useBulkJobActions(projectId)
  const mtRouter = useProjectMTRouter(projectId, true)
  const navigate = useNavigate()
  const [clearOpen, setClearOpen] = useState(false)
  const [completeOpen, setCompleteOpen] = useState(false)
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [assignPick, setAssignPick] = useState<AssignPick | null>(null)

  const total = selectedJobs.length
  const targetTotal = stepTargets.length
  // The files of a filtered view are picked on their own (the box on the
  // view's group row): the bar then offers the view's actions only.
  const viewOnly = targetTotal > 0 && stepTargets.every(t => t.viewId != null)
  // One project's jobs: all archived or none.
  const archived = selectedJobs.some(j => j.project_archived)

  const {
    tmMtEligible, assignEligible, assignOpensSplit, assignBlocked, deadlineEligible, clearEligible,
    completeEligible, stopEligible, rerunEligible, skipAIEligible, clearCounts,
  } = bulkJobEligibility(selectedJobs, stepTargets, isManager)
  const [splitOpen, setSplitOpen] = useState(false)
  const openBlock = openTogetherBlock(selectedJobs)

  const busy = runningAction !== null

  // Runs worker on each eligible job. A job's answer may carry `held` (its
  // segments someone else has open, left alone); the counts add up to one
  // warning at the end.
  const runApply = (
    actionKey: string,
    label: string,
    eligible: Job[],
    worker: (id: number) => Promise<unknown>,
    reason: string,
  ) => {
    let held = 0
    return run({
      actionKey,
      label,
      items: eligible,
      // Jobs run in parallel: read each answer before adding it, so no job's
      // count is lost.
      worker: async (j) => {
        const res = await worker(j.id)
        if (typeof res === 'object' && res !== null && 'held' in res && typeof res.held === 'number') held += res.held
      },
      skipped: { count: total - eligible.length, reason },
    }).then(() => warnHeldSkipped(held))
  }

  // Apply TM / Apply MT: one request queues a worker task per eligible job.
  const runPretranslate = (phase: 'tm' | 'mt', label: string) =>
    runQueued({
      actionKey: phase,
      label,
      items: tmMtEligible,
      call: jobs => pretranslateProject(projectId, { jobIds: jobs.map(j => j.id), phase }),
      skipped: { count: total - tmMtEligible.length, reason: 'not in first step / still running' },
      serverSkipReason: 'running or not in first step',
    })

  // One request per MAX_ASSIGN_TASKS, so the person hears about the tasks
  // once rather than once per task.
  const runAssign = ({ to }: AssignPick) =>
    run({
      actionKey: 'assign',
      label: 'Assign',
      unit: 'task',
      items: chunk(assignEligible.map(t => t.assignmentId), MAX_ASSIGN_TASKS),
      size: ids => ids.length,
      worker: async (ids) => { await assignProjectTasks(projectId, ids, to) },
      skipped: { count: targetTotal - assignEligible.length, reason: 'are completed, AI steps, split into parts or in a view' },
    })

  const runClear = (scope: ClearScope) =>
    runApply('clear', 'Clear', clearEligible, id => clearJobTranslations(id, scope), 'nothing to clear / past the first human or hybrid step')

  const runComplete = () =>
    run({
      actionKey: 'complete',
      label: 'Complete step',
      items: completeEligible,
      // Advance the active step; if that finished the final step, chain
      // /complete so the job actually closes out (same flow as the CAT editor's
      // "Complete final step").
      worker: async (j) => {
        const data = await advanceJobStep(j.id)
        if (data.status === 'workflow_completed') await completeJob(j.id)
      },
      skipped: { count: total - completeEligible.length, reason: 'no active step / already done / in a view' },
    })

  const runDelete = () =>
    run({
      actionKey: 'delete',
      label: 'Delete',
      items: selectedJobs,
      worker: async (j) => { await deleteJob(j.id) },
    }).then(() => onClear()) // deleted ids are gone — drop them from the selection

  const onPickDeadline = (iso: string | null) => {
    run({
      actionKey: 'deadline',
      label: iso ? 'Set deadline' : 'Clear deadline',
      unit: 'task',
      items: deadlineEligible,
      worker: async (t) => { await setStepDeadline(t.job.id, t.assignmentId, iso) },
      skipped: { count: targetTotal - deadlineEligible.length, reason: 'are AI steps, which take no deadline' },
    })
  }

  return (
    <SelectionBar
      label={`${targetTotal} ${targetTotal === 1 ? 'task' : 'tasks'} selected`}
      onClear={onClear}
      busy={busy}
    >

      <BulkButton
        label="Open in editor"
        pending={false}
        eligibleCount={openBlock ? 0 : total}
        disabled={busy}
        tooltip={total === 1 ? 'Open this task in the CAT editor' : `Work through the ${total} files in one editor grid`}
        ineligibleTooltip={openBlock ?? undefined}
        onClick={() => openEditorTab(editorScopePath(projectId, selectedJobs.map(j => j.id)), navigate)}
        testid="bulk-open-editor-btn"
      />

      {/* Not offered for a filtered view's files: they are worked through
          the view's own tasks. */}
      {!viewOnly && (
        <>
          {/* Download leads the file actions: it's the action users hunt for,
              and unlike the rest it needs no eligibility from the workflow — any
              selection has something to download. */}
          <DownloadMenu
            projectId={projectId}
            jobs={selectedJobs}
            fileIds={selectedJobs.map(j => j.file_id)}
            testidPrefix="bulk-download"
          />
          <ImportFileAction projectId={projectId} job={total === 1 ? selectedJobs[0] : null}>
            {(pick, pending) => (
              <BulkButton
                label={UPDATE_FROM_FILE}
                icon={<Upload />}
                pending={pending}
                eligibleCount={total === 1 && !archived ? 1 : 0}
                disabled={busy || pending}
                tooltip={total === 1 ? updateFromFileHint(selectedJobs[0].target_language) : ''}
                ineligibleTooltip="Select one task to update it from its XLIFF or review file"
                onClick={pick}
                testid="bulk-reimport-btn"
              />
            )}
          </ImportFileAction>
        </>
      )}

      {/* Pre-translation and the step actions belong to the view's own
          tasks, never to its joined files. */}
      {!viewOnly && (
        <>
          <SelectionBarDivider />

          {/* Apply TM + Apply MT are one menu, not two buttons: they're the same
              decision (which pre-translation source), they share one eligibility
              rule, and eight top-level buttons wrapped the bar onto a second row.
              The trigger keeps the running label so the spinner stays visible
              without opening the menu. */}
          <DropdownMenu>
            <DropdownMenuTrigger
              render={
                <Button
                  variant="outline"
                  size="xs"
                  disabled={busy || tmMtEligible.length === 0}
                  tooltip={tmMtEligible.length === 0
                    ? archived ? ARCHIVED_HINT : 'No selected jobs are in their first step / all are still running'
                    : `Pre-translate ${tmMtEligible.length} eligible job(s) from TM or MT`}
                  data-testid="bulk-pretranslate-btn"
                >
                  {runningAction === 'tm' ? 'Apply TM…' : runningAction === 'mt' ? 'Apply MT…' : 'Pre-translate'}
                </Button>
              }
            />
            <DropdownMenuContent className="min-w-64">
              <DropdownMenuItem
                onClick={() => runPretranslate('tm', 'Apply TM')}
                data-testid="bulk-apply-tm-btn"
                className="items-start"
              >
                <span className="flex flex-col">
                  <span>Apply TM{tmMtEligible.length > 1 ? ` (${tmMtEligible.length})` : ''}</span>
                  <span className="text-xs text-gray-500 dark:text-gray-400">
                    Fill TM matches into untranslated and MT-filled segments
                  </span>
                </span>
              </DropdownMenuItem>
              <DropdownMenuItem
                onClick={() => runPretranslate('mt', 'Apply MT')}
                disabled={mtRouter.noRouter}
                data-testid="bulk-apply-mt-btn"
                className="items-start"
              >
                <span className="flex flex-col">
                  <span>Apply MT{tmMtEligible.length > 1 ? ` (${tmMtEligible.length})` : ''}</span>
                  <span className="text-xs text-gray-500 dark:text-gray-400">
                    {mtRouter.noRouter ? mtRouter.noRouterMessage : `Translate empty segments with ${mtRouter.using}`}
                  </span>
                </span>
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>

          {/* Stop only appears when something in the selection is actually
              running — it's a no-op for idle jobs and would otherwise sit greyed
              out in every idle selection. No confirm: the stop is cooperative and
              keeps what's translated so far. */}
          {stopEligible.length > 0 && (
            <BulkButton
              label="Stop"
              pending={runningAction === 'stop'}
              eligibleCount={stopEligible.length}
              disabled={busy}
              tooltip="Stop the running pipeline after its current chunk; translated segments are kept and Pre-translate resumes from there"
              onClick={() => runApply('stop', 'Stop', stopEligible, stopJob, 'not running / already stopping')}
              testid="bulk-stop-btn"
              variant="warning-outline"
            />
          )}

          {/* Like Stop, Re-run appears only when the selection holds a task it can
              act on. */}
          {rerunEligible.length > 0 && (
            <BulkButton
              label="Re-run"
              pending={runningAction === 'rerun'}
              eligibleCount={rerunEligible.length}
              disabled={busy}
              tooltip="Run the failed AI step or pre-translation again"
              onClick={() => run({
                actionKey: 'rerun',
                label: 'Re-run',
                items: rerunEligible,
                worker: async (j) => { await rerunJob(j.id) },
                skipped: { count: total - rerunEligible.length, reason: 'have no error you can re-run' },
                outcome: 'queued',
              })}
              testid="bulk-rerun-btn"
            />
          )}

          {skipAIEligible.length > 0 && (
            <BulkButton
              label="Skip AI step"
              pending={runningAction === 'skip-ai'}
              eligibleCount={skipAIEligible.length}
              disabled={busy}
              tooltip="Clear the AI error on these Hybrid steps and work them without the AI pass"
              onClick={() => run({
                actionKey: 'skip-ai',
                label: 'Skip AI step',
                items: skipAIEligible,
                worker: async (j) => { await skipJobAIStep(j.id) },
                skipped: { count: total - skipAIEligible.length, reason: 'have no Hybrid step AI error you can skip' },
              })}
              testid="bulk-skip-ai-btn"
            />
          )}

          <SelectionBarDivider />

          <BulkButton
            label="Complete step"
            pending={runningAction === 'complete'}
            eligibleCount={completeEligible.length}
            disabled={busy}
            tooltip={`Complete the current workflow step across the selected jobs (on the final step, ${BULK_COMPLETE_CLAUSE})`}
            onClick={() => setCompleteOpen(true)}
            testid="bulk-complete-btn"
            variant="success-outline"
          />
        </>
      )}

      {isManager && (
        <>
          <SelectionBarDivider />
          {viewOnly ? (
            <BulkCancelViewButton
              projectId={projectId}
              viewIds={[...new Set(stepTargets.map(t => t.viewId!))]}
              disabled={busy}
              archived={archived}
              done={stepTargets.some(t => t.viewDone)}
              onDone={onClear}
            />
          ) : (
            <>
              {assignOpensSplit ? (
                <Button
                  variant="outline"
                  size="xs"
                  onClick={() => setSplitOpen(true)}
                  disabled={busy}
                  tooltip="This task is split into parts. Pick a linguist for each part."
                  data-testid="bulk-assign-btn"
                >
                  Assign
                </Button>
              ) : (
                <BulkAssignMenu
                  taskIds={assignEligible.map(t => t.assignmentId)}
                  disabled={busy || assignEligible.length === 0}
                  disabledReason={assignBlocked}
                  pending={runningAction === 'assign'}
                  onAssign={setAssignPick}
                />
              )}

              <BulkDeadlineButton
                onApply={onPickDeadline}
                pending={runningAction === 'deadline'}
                disabled={busy || deadlineEligible.length === 0}
              />
              <BulkSplitButton projectId={projectId} targets={stepTargets} disabled={busy} open={splitOpen} onOpenChange={setSplitOpen} />
              <BulkFilteredViewButton projectId={projectId} targets={stepTargets} disabled={busy} archived={archived} onCreated={onClear} />
            </>
          )}

          <SelectionBarDivider />

          <BulkButton
            label="Clear"
            pending={runningAction === 'clear'}
            eligibleCount={clearEligible.length}
            disabled={busy}
            tooltip="Empty the translations of the selected jobs"
            onClick={() => setClearOpen(true)}
            testid="bulk-clear-btn"
            variant="destructive"
          />
          <BulkButton
            label="Delete"
            pending={runningAction === 'delete'}
            eligibleCount={total}
            disabled={busy}
            tooltip="Delete the selected jobs (removes their translations; other language jobs are unaffected)"
            onClick={() => setDeleteOpen(true)}
            testid="bulk-delete-btn"
            variant="destructive"
          />
        </>
      )}

      {isManager && extraActions}
      <ClearTranslationsDialog
        open={clearOpen}
        onOpenChange={setClearOpen}
        title="Clear translations?"
        description={`Revert translations across ${clearEligible.length} selected job(s).`}
        counts={clearCounts}
        onConfirm={(scope) => runClear(scope)}
      />
      <ConfirmDialog
        open={completeOpen}
        onOpenChange={setCompleteOpen}
        title={`Complete step for ${completeEligible.length} job(s)?`}
        description={`Advances each selected job's current workflow step. Jobs on their final step are completed — ${BULK_COMPLETE_CLAUSE}.`}
        actionLabel="Complete"
        variant="default"
        onConfirm={() => runComplete()}
      />
      <AssignConfirmDialog
        pick={assignPick}
        targets={assignEligible}
        skippedCount={targetTotal - assignEligible.length}
        skippedReason={assignSkipReason(stepTargets.filter(t => !assignEligible.includes(t)))}
        onCancel={() => setAssignPick(null)}
        onConfirm={pick => { setAssignPick(null); void runAssign(pick) }}
      />
      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title={`Delete ${total} job(s)?`}
        description={`This removes all translations for the selected jobs. Segments and other language jobs are not affected.${stepTargets.some(t => t.viewId != null && t.status !== 'completed') ? ' Their view is cancelled first: every segment of its other files goes back to how it was when the view began.' : ''} This cannot be undone.`}
        actionLabel="Delete"
        onConfirm={() => runDelete()}
      />
    </SelectionBar>
  )
}
