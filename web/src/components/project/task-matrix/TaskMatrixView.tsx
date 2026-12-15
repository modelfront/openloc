// A project's tasks on the page: a collapsible section per workflow step
// holding each job's current task (TaskStepSections). Expand opens the full
// matrix — every task — in a full-screen modal. Both share the toolbar state
// and the selection bar, which the caller supplies: the client's Tasks tab
// acts on the picks with its bulk bar, a vendor's project page with Assign.
// Tasks of a filtered view, ticked on a step's Views list, get their
// own bar (ViewTaskActionsBar); either kind of pick clears the other.

import { useMemo, useState, type ReactNode } from 'react'
import { useSearchParams } from 'react-router-dom'

import type { Job, ProjectTask } from '@/api'
import {
  buildTaskMatrix,
  currentTaskMatrix,
  stepTones,
  parseTaskMatrixFilters,
  selectedTasks,
  type MatrixTask,
} from '@/lib/task-matrix'
import { EmptyState } from '@/components/layout/EmptyState'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { oneSelectionKind, wholeViews } from '@/lib/filtered-view'
import { TaskMatrix } from './TaskMatrix'
import { TaskStepSections } from './TaskStepSections'
import { ViewTaskActionsBar } from '../ViewTaskActionsBar'
import { TaskMatrixToolbar, type TaskMatrixFile } from './TaskMatrixToolbar'
import { useTaskStateDisplay } from './task-state-display'
import type { OpenBlocked } from './OpenJobButton'

interface Props {
  projectId: number
  jobs: Job[]
  tasks: ProjectTask[]
  /** The bar shown while tasks are picked; `clear` empties the selection. */
  renderBar: (picked: MatrixTask[], clear: () => void) => ReactNode
  /** Shown when the project has no jobs at all. */
  noJobsMessage: string
  /** Jobs this viewer may not open in the editor, and why. */
  openBlocked?: OpenBlocked
}

export function TaskMatrixView({ projectId, jobs, tasks, renderBar, noJobsMessage, openBlocked }: Props) {
  const [params] = useSearchParams()
  const filters = useMemo(() => parseTaskMatrixFilters(params), [params])
  const [selected, setSelected] = useState<Set<number>>(() => new Set())
  const [viewSelected, setViewSelected] = useState<Set<number>>(() => new Set())
  const [fullScreen, setFullScreen] = useState(false)

  const matrix = useMemo(() => buildTaskMatrix(jobs, tasks, filters), [jobs, tasks, filters])
  // The page shows one task per job, so its legend, its rows and what the
  // bar acts on all come from this; the modal works on the whole matrix.
  const pageMatrix = useMemo(() => currentTaskMatrix(matrix), [matrix])
  // From every task, not the current ones: a step every job is past is done.
  const display = useTaskStateDisplay()
  const tones = useMemo(() => stepTones(matrix, display), [matrix, display])
  const shown = fullScreen ? matrix : pageMatrix
  const targets = useMemo(() => [...new Set(jobs.map(j => j.target_language))].sort(), [jobs])
  const files = useMemo<TaskMatrixFile[]>(
    () => [...new Map(jobs.map(j => [j.file_id, { id: j.file_id, name: j.file_name, uploadedAt: j.file_created_at }])).values()]
      .sort((a, b) => a.name.localeCompare(b.name) || b.uploadedAt.localeCompare(a.uploadedAt)),
    [jobs],
  )

  const picked = useMemo(() => selectedTasks(shown, selected), [shown, selected])
  const clearSelection = () => setSelected(new Set())
  // The picks hold one kind at a time: tasks joined in a filtered view, which
  // have their own actions, or other tasks.
  // A view's joined tasks are picked together: one cell of a view picks it.
  const views = useMemo(() => {
    const viewOf = new Map(tasks.flatMap(t => (t.task_view_id ? [[t.id, t.task_view_id] as const] : [])))
    const tasksOf = new Map<number, number[]>()
    for (const [id, view] of viewOf) tasksOf.set(view, [...(tasksOf.get(view) ?? []), id])
    return { viewOf: (id: number) => viewOf.get(id), tasksOf: (view: number) => tasksOf.get(view) ?? [] }
  }, [tasks])
  const inView = (id: number) => views.viewOf(id) !== undefined
  const select = (next: Set<number>) => {
    setSelected(prev => oneSelectionKind(prev, wholeViews(prev, next, views.viewOf, views.tasksOf), inView))
    if (next.size > 0) setViewSelected(new Set())
  }
  const selectView = (next: Set<number>) => {
    setViewSelected(next)
    if (next.size > 0) setSelected(new Set())
  }

  const view = (inModal: boolean) => (
    <div className={inModal ? 'flex min-h-0 flex-1 flex-col gap-3' : 'flex flex-col gap-3'}>
      <TaskMatrixToolbar
        matrix={inModal ? matrix : pageMatrix}
        tasks={tasks}
        targets={targets}
        files={files}
        onExpand={inModal ? undefined : () => setFullScreen(true)}
        fullScreen={inModal}
      />
      {/* The bar of the view on screen only: the page stays mounted under
          the modal, and a second bar there would act on the same picks. */}
      {picked.length > 0 && inModal === fullScreen && renderBar(picked, clearSelection)}
      {viewSelected.size > 0 && !inModal && !fullScreen && (
        <ViewTaskActionsBar
          projectId={projectId}
          archived={jobs.some(j => j.project_archived)}
          picked={viewSelected}
          onClear={() => setViewSelected(new Set())}
        />
      )}
      {(inModal ? matrix : pageMatrix).rows.length === 0 ? (
        <EmptyState message={jobs.length === 0 ? noJobsMessage : 'No tasks match the current filters.'} />
      ) : inModal ? (
        <TaskMatrix
          projectId={projectId}
          matrix={matrix}
          selected={selected}
          onSelectedChange={select}
          openBlocked={openBlocked}
          className="min-h-0 flex-1"
        />
      ) : (
        <TaskStepSections
          projectId={projectId}
          matrix={pageMatrix}
          selected={selected}
          onSelectedChange={select}
          viewSelected={viewSelected}
          onViewSelectedChange={selectView}
          tones={tones}
          openBlocked={openBlocked}
        />
      )}
    </div>
  )

  return (
    <>
      {view(false)}
      <Dialog
        open={fullScreen}
        onOpenChange={(open, details) => {
          // Escape clears a selection first, wherever focus is; it closes the
          // modal only once nothing is selected.
          if (!open && details.reason === 'escape-key' && picked.length > 0) {
            details.cancel()
            clearSelection()
            return
          }
          setFullScreen(open)
        }}
      >
        <DialogContent
          size="full"
          data-testid="task-matrix-modal"
        >
          <DialogHeader>
            <DialogTitle>Tasks</DialogTitle>
          </DialogHeader>
          {fullScreen && view(true)}
        </DialogContent>
      </Dialog>
    </>
  )
}
