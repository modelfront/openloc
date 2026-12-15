// A filtered view joins the segments of several tasks (one workflow step of
// several files of one project and target language) and shares them out as
// new tasks by filter: repetitions, a TM match range, and the rest.
import { downloadFrom } from './download'
import { request } from './request'

export type FilteredViewKind = 'repetitions' | 'tm_match' | 'rest'

/** The filter of one created task. `min_match`/`max_match` only for tm_match. */
export interface FilteredViewFilter {
  kind: Exclude<FilteredViewKind, 'rest'>
  min_match: number | null
  max_match: number | null
}

/** One task the dialog asks for: its filter, linguist and due date. */
export interface FilteredViewTaskInput extends FilteredViewFilter {
  assigned_to: number | null
  deadline: string | null
}

export interface FilteredViewHolderInput {
  assigned_to: number | null
  deadline: string | null
}

export interface FilteredViewCount {
  segments: number
  words: number
}

/** The selected tasks' segments and words at one TM match percent (null: no match). */
export interface FilteredViewMatchCount extends FilteredViewCount {
  match: number | null
}

/** What each filter takes, in order, and what is left for the rest task. */
export interface FilteredViewPreview {
  tasks: FilteredViewCount[]
  rest: FilteredViewCount
}

/** The selected tasks, whatever the filters take: their repeated segments,
 *  and the others at each TM match percent, highest first, no match last. */
export interface FilteredViewMatchSpread {
  repetitions: FilteredViewCount
  matches: FilteredViewMatchCount[]
}

/** A task the view joins, with its job and file. */
export interface FilteredViewMember {
  task_id: number
  job_id: number
  file_id: number
  file_name: string
  status: string
}

/** A task the view created. The counts come only with progress (and on
 *  create): counting reads every segment of the view. */
export interface FilteredViewTask {
  id: number
  order: number
  kind: FilteredViewKind
  min_match: number | null
  max_match: number | null
  assigned_to: number | null
  assignee_name: string | null
  deadline: string | null
  status: 'open' | 'completed'
  completed_at: string | null
  segments?: number
  words?: number
  confirmed?: number
}

/** creating: the segments are being matched in the background; ready: the
 *  tasks can be worked; failed: `failure_reason` says why; cancelling: the
 *  segments are being put back in the background, then the view is gone. */
export type FilteredViewState = 'creating' | 'ready' | 'failed' | 'cancelling'

export interface FilteredView {
  id: number
  project_id: number
  target_language: string
  workflow_step_id: number
  step_name: string
  state: FilteredViewState
  failure_reason: string | null
  /** When its files began to move on, every task completed: a done view is
   *  never cancelled. */
  done_at: string | null
  created_at: string
  members: FilteredViewMember[]
  tasks: FilteredViewTask[]
}

const viewPath = (viewId: number) => `/views/${viewId}`

/** What each filter would take from the tasks. Managers. */
export const previewFilteredView = (projectId: number, taskIds: number[], filters: FilteredViewFilter[]) =>
  request<{ data: FilteredViewPreview }>(`/projects/${projectId}/views/preview`, {
    method: 'POST',
    body: JSON.stringify({ task_ids: taskIds, filters }),
  }).then(r => r.data)

/** The words bar of the Create view dialog: depends on the tasks only. Managers. */
export const fetchFilteredViewMatchSpread = (projectId: number, taskIds: number[]) =>
  request<{ data: FilteredViewMatchSpread }>(`/projects/${projectId}/views/match-spread`, {
    method: 'POST',
    body: JSON.stringify({ task_ids: taskIds }),
  }).then(r => r.data)

/** Joins the tasks and creates the view's tasks. Managers. */
export const createFilteredView = (projectId: number, taskIds: number[], tasks: FilteredViewTaskInput[], rest: FilteredViewHolderInput) =>
  request<{ data: FilteredView }>(`/projects/${projectId}/views`, {
    method: 'POST',
    body: JSON.stringify({ task_ids: taskIds, tasks, rest }),
  }).then(r => r.data)

/** A project's views, newest first. `progress` adds the tasks' counts, read
 *  from stored numbers. Managers. */
export const listFilteredViews = (projectId: number, opts: { progress?: boolean } = {}) =>
  request<{ data: FilteredView[] }>(`/projects/${projectId}/views${opts.progress ? '?progress=1' : ''}`).then(r => r.data)

/** One view: a manager, or a linguist with a task of it or on one of its
 *  jobs. `progress` adds the tasks' counts. */
export const getFilteredView = (viewId: number, opts: { progress?: boolean } = {}) =>
  request<{ data: FilteredView }>(`${viewPath(viewId)}${opts.progress ? '?progress=1' : ''}`).then(r => r.data)

/** Starts cancelling the view: it answers the view, now `cancelling`; in
 *  the background the segments go back as they were, the joined tasks are
 *  normal again with nobody on them, and the view is gone. Managers. */
export const cancelFilteredView = (viewId: number) =>
  // `/rollback` is the API's name for the route.
  request<{ data: FilteredView }>(`${viewPath(viewId)}/rollback`, { method: 'POST' }).then(r => r.data)

/** Gives a created task another linguist or due date. Managers. */
export const updateFilteredViewTask = (viewId: number, taskId: number, holder: FilteredViewHolderInput) =>
  request<{ data: FilteredView }>(`${viewPath(viewId)}/tasks/${taskId}`, {
    method: 'PATCH',
    body: JSON.stringify(holder),
  }).then(r => r.data)

/** Completes a created task: its linguist or a manager. The joined files
 *  whose segments are then all done move on (and close, after their last
 *  step) in the background. */
export const completeFilteredViewTask = (viewId: number, taskId: number) =>
  request<{ data: { completed: boolean } }>(`${viewPath(viewId)}/tasks/${taskId}/complete`, {
    method: 'POST',
  }).then(r => r.data)

/** Reopens a completed created task. Managers. */
export const reopenFilteredViewTask = (viewId: number, taskId: number) =>
  request<{ data: { reopened: boolean } }>(`${viewPath(viewId)}/tasks/${taskId}/reopen`, { method: 'POST' }).then(r => r.data)

/** Saves a created task's segments in one of the bilingual formats: one file
 *  per joined file it holds segments of, a ZIP when several. Managers. */
export const downloadFilteredViewTask = (viewId: number, taskId: number, format: 'xliff' | 'sdlxliff' | 'review_docx' | 'review_xlsx' = 'xliff') =>
  downloadFrom(`${viewPath(viewId)}/tasks/${taskId}/export?format=${format}`, 'task.zip')
