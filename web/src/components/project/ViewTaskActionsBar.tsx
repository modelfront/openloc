// The selection bar for the tasks ticked on a step's Views list (managers).
// A task acts only while its view is ready; a skipped task is named in the
// toast. Cancel view shows once every task of a view is ticked. On an
// archived project only Open in editor and Download stay on.
import { useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Upload } from 'lucide-react'

import {
  completeFilteredViewTask,
  downloadFilteredViewTask,
  listFilteredViews,
  reopenFilteredViewTask,
  updateFilteredViewTask,
  type FilteredView,
  type FilteredViewTask,
} from '@/api'
import { useBulkJobActions } from '@/hooks/useBulkJobActions'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'
import { count } from '@/lib/plural'
import { viewTaskLabel } from '@/lib/filtered-view'
import { openEditorTab, viewTaskPath } from '@/lib/editor-link'
import { ARCHIVED_HINT } from '@/lib/task-edit'
import { SelectionBar, SelectionBarDivider } from '@/components/list/SelectionBar'
import ConfirmDialog from '@/components/ConfirmDialog'
import { BulkButton } from './BulkButton'
import { BulkAssignMenu } from './BulkAssignMenu'
import { BulkDeadlineButton } from './BulkDeadlineButton'
import { BulkCancelViewButton } from './BulkCancelViewButton'
import { ImportFileAction } from './ImportFileAction'
import { DOWNLOAD_OPTIONS, isBilingualDownload, type BilingualDownloadKind } from './DownloadMenu'
import { DownloadOptionsMenu } from '@/components/ui/download-options-menu'
import type { AssignPick } from './AssignConfirmDialog'
import { viewStaleKeys } from './task-matrix/view-actions'

interface Target {
  view: FilteredView
  task: FilteredViewTask
}

const ready = (t: Target) => t.view.state === 'ready'
const isOpen = (t: Target) => ready(t) && t.task.status === 'open'
const isDone = (t: Target) => ready(t) && t.task.status === 'completed'

const ONE_TASK = 'Select one task of a ready view'

interface Props {
  projectId: number
  /** The project is archived: the write actions are off and say why. */
  archived: boolean
  /** The ticked view tasks (FilteredViewTask ids). */
  picked: ReadonlySet<number>
  onClear: () => void
}

export function ViewTaskActionsBar({ projectId, archived, picked, onClear }: Props) {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  // The list's own read: cached, so the bar asks the server nothing.
  const viewsQ = useQuery({
    queryKey: queryKeys.filteredView.byProject(projectId),
    queryFn: () => listFilteredViews(projectId, { progress: true }),
  })
  const targets = useMemo<Target[]>(
    () => (viewsQ.data ?? []).flatMap(view => view.tasks.filter(task => picked.has(task.id)).map(task => ({ view, task }))),
    [viewsQ.data, picked],
  )
  const { run, runningAction } = useBulkJobActions(projectId)
  const [assignPick, setAssignPick] = useState<AssignPick | null>(null)
  const [completeOpen, setCompleteOpen] = useState(false)
  const busy = runningAction !== null

  // An archived project takes no write: its write actions see no task.
  const open = archived ? [] : targets.filter(isOpen)
  const done = archived ? [] : targets.filter(isDone)
  const one = targets.length === 1 && ready(targets[0]) ? targets[0] : null
  const writeOne = archived ? null : one
  // The views every task of which is ticked, unless already being cancelled.
  const wholeViews = (viewsQ.data ?? [])
    .filter(v => v.state !== 'cancelling' && v.tasks.length > 0 && v.tasks.every(t => picked.has(t.id)))
    .map(v => v.id)
  const staleKeys = viewStaleKeys(projectId)
  const refresh = () => staleKeys.forEach(queryKey => queryClient.invalidateQueries({ queryKey }))

  const runOn = async (actionKey: string, label: string, items: Target[], skippedReason: string, worker: (t: Target) => Promise<unknown>) => {
    await run({
      actionKey, label, items, unit: 'task',
      worker: async t => { await worker(t) },
      skipped: { count: targets.length - items.length, reason: skippedReason },
    })
    refresh()
  }

  const download = useMutationWithToast({
    mutationFn: ({ target, kind }: { target: Target; kind: BilingualDownloadKind }) =>
      downloadFilteredViewTask(target.view.id, target.task.id, kind),
    successMessage: () => null,
    errorMessage: 'Could not download the task',
  })

  return (
    <SelectionBar label={`${count(targets.length, 'task')} selected`} onClear={onClear} busy={busy} testIdPrefix="view-task">
      <BulkButton
        label="Open in editor"
        pending={false}
        eligibleCount={one ? 1 : 0}
        disabled={busy}
        tooltip="Open this task in the editor"
        ineligibleTooltip={ONE_TASK}
        onClick={() => one && openEditorTab(viewTaskPath(projectId, one.view.members.map(m => m.job_id), one.task.id), navigate)}
        testid="view-task-open-editor-btn"
      />
      <DownloadOptionsMenu
        options={DOWNLOAD_OPTIONS.filter(o => isBilingualDownload(o.kind)).map(o => ({
          id: o.kind as BilingualDownloadKind,
          label: o.label,
          hint: `${o.hint} · one per file, a .zip when several`,
          icon: o.icon,
          testId: `view-task-download-${o.kind}`,
        }))}
        onSelect={kind => one && download.mutate({ target: one, kind })}
        busy={download.isPending}
        disabled={busy || !one}
        size="xs"
        variant="outline"
        testId="view-task-download-btn"
      />
      <ImportFileAction
        projectId={projectId}
        job={null}
        viewTask={writeOne ? { viewId: writeOne.view.id, taskId: writeOne.task.id, targetLanguage: writeOne.view.target_language, onApplied: refresh } : null}
      >
        {(pick, pending) => (
          <BulkButton
            label="Update from file"
            icon={<Upload />}
            pending={pending}
            eligibleCount={writeOne ? 1 : 0}
            disabled={busy || pending}
            tooltip="Update the task from an XLIFF its download gave: only its segments change"
            ineligibleTooltip={archived ? ARCHIVED_HINT : ONE_TASK}
            onClick={pick}
            testid="view-task-reimport-btn"
          />
        )}
      </ImportFileAction>

      <SelectionBarDivider />

      <BulkAssignMenu
        membersOnly
        disabled={busy || open.length === 0}
        disabledReason={archived ? ARCHIVED_HINT : open.length === 0 ? 'Select an open task of a ready view' : undefined}
        pending={runningAction === 'assign'}
        // Judged on the tasks the views joined: same files, language and step.
        taskIds={[...new Set(open.flatMap(t => t.view.members.map(m => m.task_id)))]}
        onAssign={setAssignPick}
      />
      <BulkDeadlineButton
        pending={runningAction === 'deadline'}
        disabled={busy || open.length === 0}
        disabledReason={archived ? ARCHIVED_HINT : undefined}
        onApply={deadline => void runOn('deadline', 'Set deadline', open, 'are completed', t =>
          updateFilteredViewTask(t.view.id, t.task.id, { assigned_to: t.task.assigned_to, deadline }))}
      />
      <BulkButton
        label="Complete"
        pending={runningAction === 'complete'}
        eligibleCount={open.length}
        disabled={busy}
        tooltip="Complete the selected tasks"
        ineligibleTooltip={archived ? ARCHIVED_HINT : 'Select an open task of a ready view'}
        onClick={() => setCompleteOpen(true)}
        testid="view-task-complete-btn"
        variant="success-outline"
      />
      <BulkButton
        label="Reopen"
        pending={runningAction === 'reopen'}
        eligibleCount={done.length}
        disabled={busy}
        tooltip="Reopen the selected completed tasks"
        ineligibleTooltip={archived ? ARCHIVED_HINT : 'Select a completed task'}
        onClick={() => void runOn('reopen', 'Reopen', done, 'are not completed', t => reopenFilteredViewTask(t.view.id, t.task.id))}
        testid="view-task-reopen-btn"
      />
      {wholeViews.length > 0 && (
        <>
          <SelectionBarDivider />
          <BulkCancelViewButton
            projectId={projectId} viewIds={wholeViews} disabled={busy} archived={archived}
            done={(viewsQ.data ?? []).some(v => wholeViews.includes(v.id) && v.done_at != null)} onDone={onClear}
          />
        </>
      )}

      <ConfirmDialog
        open={assignPick !== null}
        onOpenChange={o => { if (!o) setAssignPick(null) }}
        title="Confirm assignment"
        description={`Assign ${count(open.length, 'task')} to ${assignPick?.name ?? ''}: ${open.map(t => viewTaskLabel(t.task)).join(', ')}?`}
        actionLabel="Assign"
        variant="default"
        onConfirm={() => {
          const pick = assignPick
          setAssignPick(null)
          if (!pick || !('user_id' in pick.to)) return
          const userId = pick.to.user_id
          void runOn('assign', 'Assign', open, 'are completed', t =>
            updateFilteredViewTask(t.view.id, t.task.id, { assigned_to: userId, deadline: t.task.deadline }))
        }}
        testId="view-task-assign-confirm"
      />
      <ConfirmDialog
        open={completeOpen}
        onOpenChange={setCompleteOpen}
        title={`Complete ${count(open.length, 'task')}?`}
        description="A joined file moves on to its next step once every task of its view is completed."
        actionLabel="Complete"
        variant="default"
        onConfirm={() => {
          setCompleteOpen(false)
          void runOn('complete', 'Complete', open, 'are already completed', t => completeFilteredViewTask(t.view.id, t.task.id))
        }}
        testId="view-task-complete-confirm"
      />
    </SelectionBar>
  )
}
