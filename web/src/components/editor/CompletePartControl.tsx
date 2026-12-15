// The editor's task control for a linguist on a shared task: their part(s)
// of a task split into parts, or their task(s) of a filtered view, and
// Complete in place of Complete step. Complete asks first, as Complete step
// does, and then leaves the editor: the work is read-only for its linguist
// once completed. The last part completed moves the job to its next step; a
// filtered view moves all its joined jobs on once every task of it is done.
import { useState, type ReactNode } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'

import {
  completeFilteredViewTask, completeJob, completeTaskPart, getFilteredView, listTaskParts,
  type FilteredView, type FilteredViewTask, type Job, type TaskPart,
} from '@/api'
import { count } from '@/lib/plural'
import { viewTaskLabel } from '@/lib/filtered-view'
import { invalidateJobContext, invalidateJobsContext, invalidateProjectStatus } from '@/lib/query-invalidation'
import { ARCHIVED_HINT } from '@/lib/task-edit'
import { queryKeys } from '@/lib/query-keys'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { Button } from '@/components/ui/button'
import { Chip } from '@/components/ui/chip'
import ConfirmDialog from '@/components/ConfirmDialog'

/** What a shared task's control shows; each kind fills it in. */
interface ShellProps {
  /** The user's share, as a chip, and its hover. */
  summary: ReactNode
  summaryTooltip: string
  /** The button's label, or null when the user's share is done. */
  completeLabel: string | null
  /** Why the button is off, or none. */
  completeBlocked?: string
  completedLabel: string
  completedTooltip: string
  confirmTitle: string
  /** Read when the dialog opens: the user's unconfirmed segments. */
  unconfirmed: number
  /** What the work is called in the dialog: "your part", "your task". */
  workName: string
  confirmLabel: string
  onAsk: (asking: boolean) => void
  asking: boolean
  onConfirm: () => void
  pending: boolean
  testId: 'part' | 'view'
}

function SharedTaskControl(p: ShellProps) {
  return (
    <div className="flex items-center gap-2" data-testid={`${p.testId}-actions`}>
      <Chip tooltip={p.summaryTooltip}>{p.summary}</Chip>
      {p.completeLabel ? (
        <Button
          variant="success"
          size="sm"
          className="h-7 text-xs"
          onClick={() => p.onAsk(true)}
          loading={p.pending}
          disabled={p.completeBlocked != null}
          disabledReason={p.completeBlocked}
          data-testid={`${p.testId}-complete-btn`}
        >
          {p.completeLabel}
        </Button>
      ) : (
        <Chip color="green" tooltip={p.completedTooltip} data-testid={`${p.testId}-completed-chip`}>{p.completedLabel}</Chip>
      )}
      <ConfirmDialog
        open={p.asking}
        onOpenChange={p.onAsk}
        variant="default"
        title={p.confirmTitle}
        description={[
          p.unconfirmed > 0 ? `${count(p.unconfirmed, 'segment')} of ${p.workName} ${p.unconfirmed === 1 ? 'is' : 'are'} not confirmed yet.` : null,
          `After this, you cannot edit ${p.workName}. A manager can reopen it.`,
        ].filter(Boolean).join(' ')}
        actionLabel={p.confirmLabel}
        onConfirm={() => { p.onAsk(false); p.onConfirm() }}
        testId={`${p.testId}-complete-confirm`}
      />
    </div>
  )
}

interface Props {
  job: Job
  /** The user's parts of the task in progress. */
  parts: TaskPart[]
  /** Every part is completed but the step did not move on (its advance
   *  failed): completing again retries it. */
  allCompleted?: boolean
  /** The segment number of a position (the editor's # column). */
  numberOf: (position: number) => number
  lastNumber: number
}

export function CompletePartControl({ job, parts, allCompleted = false, numberOf, lastNumber }: Props) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [asking, setAsking] = useState(false)
  const taskId = job.workflow_step?.id ?? 0
  const open = parts.filter(p => p.status === 'open')
  // Completing a completed part again only retries the step's advance.
  const toComplete = open.length > 0 ? open : allCompleted ? parts.slice(0, 1) : []
  const completeMut = useMutationWithToast({
    mutationFn: async () => {
      let advanced = false
      for (const p of toComplete) {
        const res = await completeTaskPart(job.id, taskId, p.id)
        advanced = res.step_advanced || advanced
        // The last part of the final step finished the workflow: closing the
        // job (status, approved segments to TM) is the /complete call, as
        // after Complete step.
        if (res.workflow_completed) await completeJob(job.id)
      }
      return advanced
    },
    successMessage: advanced => (advanced ? 'Part completed. All parts are done, so the step is complete.' : 'Part completed'),
    errorMessage: 'Could not complete the part',
    invalidateKeys: [queryKeys.job.steps(job.id), queryKeys.job.detail(job.id), queryKeys.jobs.tasks(job.project_id)],
    onSuccess: advanced => {
      invalidateJobContext(queryClient, job.project_id, job.id)
      if (advanced) invalidateProjectStatus(queryClient, job.project_id)
      navigate('/tasks')
    },
  })
  // The unconfirmed segments of the parts to complete, read when the dialog opens.
  const progressQ = useQuery({
    queryKey: [...queryKeys.job.parts(job.id, taskId), 'progress'],
    queryFn: () => listTaskParts(job.id, taskId, true),
    enabled: asking,
  })
  const ids = new Set(toComplete.map(p => p.id))
  const unconfirmed = (progressQ.data ?? []).filter(p => ids.has(p.id)).reduce((n, p) => n + p.segments - p.confirmed, 0)
  // A user with no part of the task (the next step's linguist, say) reads the
  // file and edits nothing.
  if (parts.length === 0) {
    return (
      <Chip tooltip="This task is split into parts between other linguists." data-testid="part-read-only">
        Read-only
      </Chip>
    )
  }
  const ranges = parts.map(p => {
    const from = numberOf(p.start_position)
    const to = p.end_position == null ? lastNumber : numberOf(p.end_position) - 1
    return `${from}–${to}`
  })
  return (
    <SharedTaskControl
      summary={<>{parts.length === 1 ? 'Your part' : 'Your parts'}: segments {ranges.join(', ')}</>}
      summaryTooltip={`You work on ${count(parts.length, 'part')} of this task. The other segments are read-only.`}
      completeLabel={toComplete.length === 0 ? null : open.length > 0 ? 'Complete part →' : 'Finish the step →'}
      completedLabel="Part completed"
      completedTooltip="Your part is read-only now. A manager can reopen it."
      confirmTitle={open.length > 0 ? 'Complete your part?' : 'Finish the step?'}
      unconfirmed={unconfirmed}
      workName="your part"
      confirmLabel={open.length > 0 ? 'Complete part' : 'Finish the step'}
      asking={asking}
      onAsk={setAsking}
      onConfirm={() => completeMut.mutate()}
      pending={completeMut.isPending}
      testId="part"
    />
  )
}

/** The multi-file editor's control for a user with tasks of a filtered
 *  view: the task they work on (`current`, from the Tasks card; the editor
 *  then lists its rows only) and Complete task for that task only. With
 *  several open tasks and none named, Complete waits for a task opened from
 *  Tasks. */
export function CompleteViewTaskControl({ view, mine, current, ambiguous, archived }: {
  view: FilteredView
  mine: FilteredViewTask[]
  current: FilteredViewTask | null
  ambiguous: boolean
  /** The project is archived: Complete task is off and says why. */
  archived: boolean
}) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [asking, setAsking] = useState(false)
  const jobIds = view.members.map(m => m.job_id)
  // The server marks the task completed; the joined files whose segments
  // are then all done move on, and close after their last step, in the
  // background.
  const completeMut = useMutationWithToast({
    mutationFn: (task: FilteredViewTask) => completeFilteredViewTask(view.id, task.id),
    successMessage: 'Task completed. Once every task of the view is done, its files move on to their next step.',
    errorMessage: 'Could not complete the task',
    invalidateKeys: [queryKeys.filteredView.all, queryKeys.tasks.all, queryKeys.jobs.tasks(view.project_id)],
    onSuccess: () => {
      invalidateJobsContext(queryClient, view.project_id, jobIds)
      invalidateProjectStatus(queryClient, view.project_id)
      navigate('/tasks')
    },
  })
  // The task's unconfirmed segments, read when the dialog opens.
  const progressQ = useQuery({
    queryKey: queryKeys.filteredView.detail(view.id, 'progress'),
    queryFn: () => getFilteredView(view.id, { progress: true }),
    enabled: asking,
  })
  const progress = progressQ.data?.tasks.find(t => t.id === current?.id)
  const unconfirmed = (progress?.segments ?? 0) - (progress?.confirmed ?? 0)
  if (mine.length === 0) {
    return (
      <Chip tooltip="These files are in a view whose tasks other linguists hold." data-testid="view-read-only">
        Read-only
      </Chip>
    )
  }
  const shown = current ? [current] : mine
  return (
    <SharedTaskControl
      summary={<>{shown.length === 1 ? 'Your task' : 'Your tasks'}: {shown.map(viewTaskLabel).join(', ')}</>}
      summaryTooltip={current ? 'The editor lists the segments of this task only.' : 'The editor lists the segments of your open tasks of this view.'}
      completeLabel={ambiguous || current?.status === 'open' ? 'Complete task →' : null}
      completeBlocked={archived ? ARCHIVED_HINT : ambiguous ? 'Open a task from the Tasks list' : undefined}
      completedLabel="Task completed"
      completedTooltip="Your task is read-only now. A manager can reopen it."
      confirmTitle={current ? `Complete your ${viewTaskLabel(current)} task?` : 'Complete your task?'}
      unconfirmed={unconfirmed}
      workName="your task"
      confirmLabel="Complete task"
      asking={asking}
      onAsk={setAsking}
      onConfirm={() => { if (current) completeMut.mutate(current) }}
      pending={completeMut.isPending}
      testId="view"
    />
  )
}
