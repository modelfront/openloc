// A step's Views list on the Tasks tab (the step header's Tasks | Views
// toggle): for each filtered view of the step, one bordered
// group with a line naming its joined files, then one row per task it
// created, laid out like the step's own rows: its state's tint and stripe, a
// box, the task, words, assignee and status. A manager ticks tasks to act on
// them from the selection bar (ViewTaskActionsBar), which cancels a view
// whose tasks are all ticked; a click on a row opens the task in the
// multi-file editor. A view being cancelled offers no box.
import { useContext, useEffect, useRef } from 'react'
import { useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'

import { listFilteredViews, type FilteredView, type FilteredViewTask } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { count } from '@/lib/plural'
import { cn } from '@/lib/utils'
import type { TaskState } from '@/lib/task-matrix'
import { viewNumbers, viewPoll, viewTaskLabel, type ViewPoll } from '@/lib/filtered-view'
import { useViewPoll } from '@/hooks/useViewPoll'
import { openEditorTab, viewTaskPath } from '@/lib/editor-link'
import { drawAttention } from '@/lib/attention'
import { chipSurfaceClass, chipSurfaceHoverClass, chipTextClass } from '@/components/ui/chip'
import { Hint } from '@/components/ui/tooltip'
import { DataTable, type ColumnDef, type DataTableColumnMeta } from '@/components/ui/data-table'
import { SelectAllCheckbox } from '@/components/list/SelectAllCheckbox'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { PartStatus, StateSelectCell } from './task-cell-parts'
import { useTaskStateDisplay, type TaskStateDisplay } from './task-state-display'
import { useProjectRefreshOnReturn } from './refresh-on-return'
import { ViewChip } from './view-chip'
import { ViewManagerContext } from './task-cell-view'

interface Props {
  projectId: number
  stepId: number
  /** The view to point at once it shows (Show views came from it). */
  attentionView?: number | null
  /** Called once that view was pointed at. */
  onAttention?: () => void
  /** The ticked view tasks (FilteredViewTask ids), of every view. */
  selected: ReadonlySet<number>
  onSelectedChange: (next: Set<number>) => void
}

export function StepViewTasks({ projectId, stepId, attentionView, onAttention, selected, onSelectedChange }: Props) {
  const poll = useViewPoll()
  const viewsQ = useQuery({
    queryKey: queryKeys.filteredView.byProject(projectId),
    queryFn: () => listFilteredViews(projectId, { progress: true }),
    // A view being created, cancelled or moving its files on changes in the
    // background.
    refetchInterval: q => poll((q.state.data ?? []).map(viewPoll).filter((p): p is ViewPoll => p != null)),
  })
  if (viewsQ.isPending) return <LoadingPlaceholder size="sm" message="Loading the views…" />
  if (viewsQ.isError) return <div className="p-3"><LoadFailed what="views" error={viewsQ.error} onRetry={() => void viewsQ.refetch()} /></div>
  // By number, the order they were made, as on Files.
  const views = viewsQ.data.filter(v => v.workflow_step_id === stepId).sort((a, b) => a.id - b.id)
  const numbers = viewNumbers(views.map(v => v.id))
  if (views.length === 0) return <p className="px-3 py-2 text-sm text-muted-foreground">No view on this step.</p>
  const toggle = (ids: number[], on: boolean) => {
    const next = new Set(selected)
    for (const id of ids) {
      if (on) next.add(id)
      else next.delete(id)
    }
    onSelectedChange(next)
  }
  return (
    // One bordered group per view: its line of files, then its tasks.
    <div className="space-y-3 p-3" data-testid={`step-view-tasks-${stepId}`}>
      {views.map(v => (
        <ViewTasks
          key={v.id}
          projectId={projectId}
          view={v}
          number={numbers.get(v.id) ?? 0}
          attention={v.id === attentionView}
          onAttention={onAttention}
          selected={selected}
          onToggle={toggle}
        />
      ))}
    </div>
  )
}

interface RowMeta {
  /** A manager, on a view that is not being cancelled. */
  manager: boolean
  view: FilteredView
  display: TaskStateDisplay
  selected: ReadonlySet<number>
  onToggle: (ids: number[], on: boolean) => void
}

const metaOf = (meta: unknown) => meta as RowMeta

/** Where a view task stands, in the step rows' states: grey until its view
 *  is ready, red when creating it failed. */
export function viewTaskState(view: FilteredView, t: FilteredViewTask): TaskState {
  if (view.state === 'failed') return 'error'
  if (view.state !== 'ready') return 'not_started'
  return t.status === 'completed' ? 'completed' : 'in_progress'
}

// Module scope, so cells keep their identity across renders. The columns
// match the step's own table: box, name, words, assignee, status.
const columns: ColumnDef<FilteredViewTask>[] = [
  {
    id: 'select',
    size: 36,
    meta: {
      // Holds the row's state stripe, drawn on its left edge.
      className: 'relative',
      // The whole cell toggles, not just the 14px box.
      onCellClick: (t, table) => {
        const m = metaOf(table.options.meta)
        if (m.manager) m.onToggle([t.id], !m.selected.has(t.id))
      },
    } satisfies DataTableColumnMeta<FilteredViewTask>,
    header: ({ table }) => {
      const m = metaOf(table.options.meta)
      if (!m.manager) return null
      const ids = m.view.tasks.map(t => t.id)
      return (
        <span className="flex items-center">
          <SelectAllCheckbox
            checked={ids.every(id => m.selected.has(id))}
            indeterminate={ids.some(id => m.selected.has(id))}
            onChange={on => m.onToggle(ids, on)}
            aria-label="Select every task of this view"
            data-testid={`step-view-select-all-${m.view.id}`}
          />
        </span>
      )
    },
    cell: ({ row, table }) => {
      const m = metaOf(table.options.meta)
      const t = row.original
      const { label, color } = m.display[viewTaskState(m.view, t)]
      return (
        <StateSelectCell
          color={color}
          label={label}
          select={m.manager ? {
            checked: m.selected.has(t.id),
            onToggle: () => m.onToggle([t.id], !m.selected.has(t.id)),
            label: `Select ${viewTaskLabel(t)}`,
            testId: `step-view-select-${t.id}`,
          } : null}
        />
      )
    },
  },
  {
    id: 'task',
    header: 'View',
    cell: ({ row }) => (
      <span className="block truncate text-sm text-gray-900 dark:text-gray-100">
        {row.original.order + 1} · {viewTaskLabel(row.original)}
      </span>
    ),
  },
  {
    id: 'words',
    header: () => <span className="block text-right">Words</span>,
    size: 104,
    cell: ({ row }) => (
      // The segments it holds, on hover: the words are what a task is sized by.
      <Hint label={count(row.original.segments ?? null, 'segment')}>
        <span className="block truncate text-right text-sm tabular-nums" data-testid={`step-view-task-size-${row.original.id}`}>
          {row.original.words?.toLocaleString() ?? '—'}
        </span>
      </Hint>
    ),
  },
  {
    id: 'assignee',
    header: 'Assignee',
    cell: ({ row }) => (
      <span className="flex min-w-0 text-sm">
        {row.original.assignee_name
          ? <span className="truncate font-medium text-gray-900 dark:text-gray-100">{row.original.assignee_name}</span>
          : <span className="text-gray-400 italic dark:text-gray-500">Unassigned</span>}
      </span>
    ),
  },
  {
    // No header, like the step's own status column: a due date or a done chip.
    id: 'status',
    size: 200,
    cell: ({ row }) => (
      <div className="flex min-w-0 overflow-hidden text-xs">
        <PartStatus part={{ completed: row.original.status === 'completed', deadline: row.original.deadline }} size="default" />
      </div>
    ),
  },
]

/** One view: the line naming its files, then its tasks. */
function ViewTasks({ projectId, view, number, attention, onAttention, selected, onToggle }: {
  projectId: number
  view: FilteredView
  /** Its number on the step (viewNumbers). */
  number: number
  attention: boolean
  onAttention?: () => void
  selected: ReadonlySet<number>
  onToggle: (ids: number[], on: boolean) => void
}) {
  const manager = useContext(ViewManagerContext) != null && view.state !== 'cancelling'
  const display = useTaskStateDisplay()
  const navigate = useNavigate()
  const refreshOnReturn = useProjectRefreshOnReturn(projectId)
  const files = view.members.map(m => m.file_name)
  const label = `View ${number} · ${count(files.length, 'file')}: ${files.join(', ')}`
  // Show views came from this view: scroll to it, focus it and ring it until
  // the user's next click or key press, then forget it.
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!attention || !ref.current) return
    drawAttention({ target: ref.current, focus: `[data-testid="step-view-${view.id}"]`, hold: true })
    onAttention?.()
  }, [attention, onAttention, view.id])
  const meta: RowMeta = { manager, view, display, selected, onToggle }
  return (
    <div
      ref={ref}
      role="group"
      aria-label={label}
      // Focusable from code only, for Show views; its ring is drawAttention's.
      tabIndex={-1}
      className="overflow-hidden rounded-lg border outline-none"
      data-testid={`step-view-${view.id}`}
    >
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b bg-muted/50 px-3 py-2 text-xs text-muted-foreground">
        <ViewChip number={number} />
        <span className="min-w-0 flex-1">{count(files.length, 'file')}: {files.join(', ')}</span>
        {view.state === 'creating' && <span>Creating…</span>}
        {view.state === 'cancelling' && <span>Cancelling…</span>}
        {view.state === 'failed' && <span className={chipTextClass('red')}>Not created: {view.failure_reason}</span>}
      </div>
      {/* The group draws the line under the last row. */}
      <div className="[&_tbody_tr:last-child]:border-b-0">
        <DataTable
          columns={columns}
          data={view.tasks}
          meta={meta as unknown as Record<string, unknown>}
          rowTestId={t => `step-view-task-${t.id}`}
          rowClassName={t => {
            const { color } = display[viewTaskState(view, t)]
            return cn(chipSurfaceClass(color), chipSurfaceHoverClass(color))
          }}
          onRowClick={view.state === 'ready' ? t => {
            refreshOnReturn()
            openEditorTab(viewTaskPath(projectId, view.members.map(m => m.job_id), t.id), navigate)
          } : undefined}
        />
      </div>
    </div>
  )
}
