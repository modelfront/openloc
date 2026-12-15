// A filtered view's rules as the browser applies them: which selections may
// be joined, what a created task is called, whether the dialog's tasks can be
// saved, and why a row is read-only for a linguist in the editor.
// The server checks all of it again (internal/workflow/view.go).
import type { FilteredView, FilteredViewFilter, FilteredViewKind, FilteredViewPreview, FilteredViewState } from '@/api/filtered-views'
import type { ProjectTask } from '@/api/analytics'
import { isAutomatedStep } from '@/lib/workflow-steps'

/** The most tasks one view joins (the multi-file editor's limit). */
export const MAX_VIEW_TASKS = 500
/** The most filtered tasks one view creates. */
export const MAX_VIEW_FILTERS = 20

/** What a selected task needs to say for the join check. */
export interface ViewCandidate {
  status: string
  stepType: string
  workflowStepId: number
  targetLanguage: string
  vendorOrgId: number | null
  split: boolean
  viewId: number | null
}

/** Why the selection cannot be joined in a filtered view, or null. */
export function filteredViewBlockedReason(targets: readonly ViewCandidate[]): string | null {
  if (targets.length === 0 || targets.length > MAX_VIEW_TASKS) return `Select 1 to ${MAX_VIEW_TASKS} tasks.`
  const first = targets[0]
  for (const t of targets) {
    if (t.workflowStepId !== first.workflowStepId) return 'Select tasks of one workflow step.'
    if (t.targetLanguage !== first.targetLanguage) return 'Select tasks of one target language.'
    if (isAutomatedStep(t.stepType)) return 'An automated step runs by itself and cannot join a view.'
    if (t.status === 'completed') return 'A completed task cannot join a view.'
    if (t.vendorOrgId != null) return 'A task with a vendor cannot join a view.'
    if (t.viewId != null) return 'A task is already in a view.'
    if (t.split) return 'A task split into parts cannot join a view.'
  }
  return null
}

/** The selection after a tick, holding one kind of task: tasks joined in a
 *  filtered view (acted on with the view's own actions) or other tasks.
 *  What the tick added decides; when it added both, the other tasks win. */
export function oneSelectionKind(prev: ReadonlySet<number>, next: Set<number>, inView: (taskId: number) => boolean): Set<number> {
  const added = [...next].filter(id => !prev.has(id))
  if (added.length === 0) return next
  const keepView = added.every(inView)
  return new Set([...next].filter(id => inView(id) === keepView))
}

/** The selection after a tick, with each view's joined tasks ticked or
 *  unticked together: one cell of a view in the Expand view picks the view,
 *  as its group box does on the step list. `viewOf` is a task's view, if
 *  any; `tasksOf` a view's joined tasks. */
export function wholeViews(
  prev: ReadonlySet<number>,
  next: ReadonlySet<number>,
  viewOf: (taskId: number) => number | undefined,
  tasksOf: (viewId: number) => readonly number[],
): Set<number> {
  const out = new Set(next)
  for (const id of next) {
    const view = prev.has(id) ? undefined : viewOf(id)
    if (view) for (const t of tasksOf(view)) out.add(t)
  }
  for (const id of prev) {
    const view = next.has(id) ? undefined : viewOf(id)
    if (view) for (const t of tasksOf(view)) out.delete(t)
  }
  return out
}

/** Why Complete step is off on a task joined in a filtered view: the
 *  server refuses it, the view's tasks complete the step. */
export const VIEW_COMPLETE_BLOCKED = "This file is in a view: its step completes when the view's tasks are completed."

/** The name of the task that takes what no filter takes (kind `rest`). */
export const NOT_CAPTURED = 'Not captured'

/** A created task's name: "Repetitions", "TM match 99–101 %" or "Not captured". */
export function viewTaskLabel(t: { kind: FilteredViewKind; min_match: number | null; max_match: number | null }): string {
  if (t.kind === 'repetitions') return 'Repetitions'
  if (t.kind === 'rest') return NOT_CAPTURED
  return t.min_match === t.max_match ? `TM match ${t.min_match} %` : `TM match ${t.min_match}–${t.max_match} %`
}

const REPETITIONS: FilteredViewFilter = { kind: 'repetitions', min_match: null, max_match: null }
const tmMatch = (min: number, max: number): FilteredViewFilter => ({ kind: 'tm_match', min_match: min, max_match: max })

/** The dialog's "Start from" sets of filters; Not captured takes what they leave. */
export const VIEW_PRESETS: readonly { id: string; label: string; filters: FilteredViewFilter[] }[] = [
  { id: 'repetitions', label: `Repetitions + ${NOT_CAPTURED}`, filters: [REPETITIONS] },
  { id: 'bands', label: 'One task per TM match band', filters: [REPETITIONS, tmMatch(101, 101), tmMatch(100, 100), tmMatch(95, 99), tmMatch(85, 94), tmMatch(75, 84)] },
]

/** One filtered task of the dialog, before it is saved. */
export interface DraftViewTask {
  kind: FilteredViewFilter['kind']
  min: number | null
  max: number | null
  assignedTo: number | null
  deadline: string | null
}

/** A preset's filters as tasks with nobody on them yet. */
export function draftsOf(filters: readonly FilteredViewFilter[]): DraftViewTask[] {
  return filters.map(f => ({ kind: f.kind, min: f.min_match, max: f.max_match, assignedTo: null, deadline: null }))
}

/** The filters of the dialog's tasks, as the preview and the create send them. */
export function filtersOf(drafts: readonly DraftViewTask[]): FilteredViewFilter[] {
  return drafts.map(d => d.kind === 'tm_match'
    ? { kind: d.kind, min_match: d.min, max_match: d.max }
    : { kind: d.kind, min_match: null, max_match: null })
}

/** For each draft, a warning when its TM match range shares percents with
 *  an earlier task's: those segments go to the earlier task (first filter
 *  wins), so the overlap is allowed but rarely meant. It names only the first
 *  earlier task it overlaps, one overlap at a time. Null otherwise. */
export function rangeOverlaps(drafts: readonly DraftViewTask[]): (string | null)[] {
  const range = (d: DraftViewTask) =>
    d.kind === 'tm_match' && d.min != null && d.max != null && d.min <= d.max ? { min: d.min, max: d.max } : null
  return drafts.map((d, i) => {
    const r = range(d)
    if (!r) return null
    for (let j = 0; j < i; j++) {
      const o = range(drafts[j])
      if (!o) continue
      const lo = Math.max(o.min, r.min)
      const hi = Math.min(o.max, r.max)
      if (lo <= hi) return `Overlaps task ${j + 1} (${lo === hi ? lo : `${lo}–${hi}`} %): those segments go to task ${j + 1}.`
    }
    return null
  })
}

/** Why a draft's filter is wrong, or null. */
function filterProblem(d: DraftViewTask, n: number): string | null {
  if (d.kind !== 'tm_match') return null
  const ok = (v: number | null) => v != null && Number.isInteger(v) && v >= 0 && v <= 101
  if (!ok(d.min) || !ok(d.max) || d.min! > d.max!) return `Task ${n}: a TM match range goes from 0 to 101 %, the first number not above the second.`
  return null
}

/** Why the dialog's tasks cannot be saved, or null: 1 to MAX_VIEW_FILTERS
 *  valid filters, each holding a segment once the preview says so. */
export function draftProblem(drafts: readonly DraftViewTask[], preview?: FilteredViewPreview): string | null {
  if (drafts.length === 0) return 'Add a task with a filter.'
  if (drafts.length > MAX_VIEW_FILTERS) return `A view creates at most ${MAX_VIEW_FILTERS} filtered tasks.`
  for (let i = 0; i < drafts.length; i++) {
    const p = filterProblem(drafts[i], i + 1)
    if (p) return p
  }
  const empty = preview?.tasks.findIndex(c => c.segments === 0) ?? -1
  if (empty !== -1) return `Task ${empty + 1} has no segments: an earlier task or no segment matches its filter.`
  return null
}

/** Why the user may not write a row whose holding task is `viewTaskId`
 *  (the editor index's view task; absent for a row outside a ready view),
 *  or null when it is one of their own open tasks of the view. */
export function viewLockReason(view: FilteredView, userId: number, viewTaskId: number | undefined): string | null {
  if (view.state !== 'ready') return NOT_READY_REASON[view.state]
  if (viewTaskId == null) return null
  const t = view.tasks.find(x => x.id === viewTaskId)
  if (t?.assigned_to !== userId) return OUTSIDE_VIEW_TASK_REASON
  return t.status === 'open' ? null : 'You completed your task. A manager can reopen it.'
}

/** Why no row of a view that is not ready takes edits. */
const NOT_READY_REASON: Record<Exclude<FilteredViewState, 'ready'>, string> = {
  creating: 'The view is being created. Its rows take edits once it is ready.',
  cancelling: 'The view is being cancelled. Its rows take edits once it is gone.',
  failed: 'The view could not be created. A manager can cancel it.',
}

/** Rows of another task give no detail, as on a split task: a linguist does
 *  not see who holds the rest. */
const OUTSIDE_VIEW_TASK_REASON = "This segment isn't in your task of the view."

/** A step's filtered views numbered in the order they were made (ids grow):
 *  the Tasks groups and the Views list name a view by it. */
export function viewNumbers(viewIds: Iterable<number>): Map<number, number> {
  return new Map([...new Set(viewIds)].sort((a, b) => a - b).map((id, i) => [id, i + 1]))
}

/** While a view is being created or cancelled the background works on it:
 *  it is read again every few seconds, and it offers no action. */
export const viewBusy = (state: string | null | undefined) => state === 'creating' || state === 'cancelling'

/** Why a done view offers no Cancel view, as the server refuses it. */
export const VIEW_DONE_REASON = 'The view is done: its files have moved on to their next step, so it can no longer be cancelled.'

/** A ready view whose tasks are all completed while a joined task is still
 *  in progress at its step: the background moves its files on. This holds
 *  again after a send back reopened the tasks and they are completed again,
 *  so it reads the joined tasks, not done_at. */
export const viewMovingOn = (v: Pick<FilteredView, 'state' | 'tasks' | 'members'>) =>
  v.state === 'ready' && v.tasks.length > 0 && v.tasks.every(t => t.status === 'completed')
  && v.members.some(m => m.status === 'in_progress')

/** What a page polls for one view: it is being created or cancelled
 *  (`busy`), or moving its files on. */
export interface ViewPoll { id: number; busy: boolean; movingOn: boolean }

/** A view the background works on: being created, cancelled, or moving its
 *  files on. The pages read it again until it is not. */
export const viewWorking = (v: Pick<FilteredView, 'state' | 'tasks' | 'members'>) => viewBusy(v.state) || viewMovingOn(v)

/** The view's ViewPoll, or null when it does not work. */
export const viewPoll = (v: FilteredView): ViewPoll | null =>
  viewWorking(v) ? { id: v.id, busy: viewBusy(v.state), movingOn: viewMovingOn(v) } : null

/** The ViewPoll of a row of the Tasks tab's task list: a joined task's row
 *  works while its view is busy, or while every task the view created is
 *  completed and the row's own task is still in progress (its file is
 *  moving on). Null for a row that does not work. */
export const taskRowViewPoll = (t: Pick<ProjectTask, 'task_view_id' | 'task_view_state' | 'task_view_done' | 'task_view_assignee_names' | 'status'>): ViewPoll | null => {
  if (!t.task_view_id) return null
  const busy = viewBusy(t.task_view_state)
  const total = t.task_view_assignee_names?.length ?? 0
  const movingOn = t.task_view_state === 'ready' && total > 0 && t.task_view_done === total && t.status === 'in_progress'
  return busy || movingOn ? { id: t.task_view_id, busy, movingOn } : null
}

/** How often a page reads a working view again: every 3 s for its first
 *  two minutes, then every 30 s, so a view whose background work failed for
 *  good is not read every 3 s for ever. `since` is when it began working
 *  (ms), `now` the time now. */
export const VIEW_POLL_FAST_MS = 2 * 60_000
export function viewPollInterval(since: number, now: number): number {
  return now - since < VIEW_POLL_FAST_MS ? 3000 : 30_000
}

/** How a busy view says so: "creating…" or "cancelling…". */
export const viewBusyLabel = (state: FilteredViewState) => (state === 'cancelling' ? 'cancelling…' : 'creating…')
