// Vendor organizations: the client's side (who may take a task) and
// the vendor's side (its projects, its task queue, assignment to its members).
import { request } from './request'
import { chunk } from '../lib/utils'
import { downloadFrom } from './download'
import type { Analysis, AnalysisExportFormat, CreateAnalysisInput, JobAnalysis } from './analyses'
import type { Job, ProjectTask, VendorAnswer } from './analytics'
import type { AssignRank, LimitVerdict } from './assign-limits'

/** A vendor organization a task may go to, with the pairs its people cover. */
export interface AssignableVendor {
  id: number
  name: string
  language_pairs: { source_lang: string; target_lang: string }[]
}

/** The client's vendor organizations, for the assign pickers. Managers. */
export const listAssignableVendors = () =>
  request<{ data: AssignableVendor[] }>('/assignable-vendors').then(r => r.data)

// ─── The vendor's side ───

/** A client project as its vendor sees it: its name and the languages of
 *  the vendor's own tasks, with the counts of those tasks. */
export interface VendorProject {
  id: number
  name: string
  source_language: string
  target_languages: string[]
  open_tasks: number
  queued_tasks: number
  done_tasks: number
}

export interface VendorProjectsPage {
  data: VendorProject[]
  cursor: string
  has_more: boolean
}

export const listVendorProjects = (cursor = '') =>
  request<VendorProjectsPage>(`/vendor-work/projects${cursor ? `?cursor=${encodeURIComponent(cursor)}` : ''}`)

/** One project's page for its vendor: the vendor's jobs and tasks in the
 *  shape of the client's task matrix. Every person named is the vendor's. */
export interface VendorProjectDetail {
  project: Pick<VendorProject, 'id' | 'name' | 'source_language' | 'target_languages'>
  jobs: Job[]
  tasks: ProjectTask[]
}

export const getVendorProject = (projectId: number) =>
  request<{ data: VendorProjectDetail }>(`/vendor-work/projects/${projectId}`).then(r => r.data)

/** A saved analysis on the vendor's project page: the client's or another
 *  vendor's, cut to the vendor's jobs, or the vendor's own. vendor_name names
 *  the vendor org that ran it. */
export type VendorAnalysis = Pick<Analysis, 'id' | 'project_id' | 'name' | 'status' | 'error_message' | 'source_language' | 'job_ids' | 'created_at' | 'completed_at'> & {
  own: boolean
  vendor_name?: string
}

export const listVendorAnalyses = (projectId: number) =>
  request<{ data: VendorAnalysis[] }>(`/vendor-work/projects/${projectId}/analyses`).then(r => r.data)

export const getVendorAnalysis = (analysisId: number) =>
  request<{ data: { analysis: VendorAnalysis; breakdowns: JobAnalysis[] } }>(`/vendor-work/analyses/${analysisId}`).then(r => r.data)

export const createVendorAnalysis = (projectId: number, input: CreateAnalysisInput) =>
  request<{ data: { id: number } }>(`/vendor-work/projects/${projectId}/analyses`, {
    method: 'POST',
    body: JSON.stringify(input),
  }).then(r => r.data)

export const deleteVendorAnalysis = (analysisId: number) =>
  request<void>(`/vendor-work/analyses/${analysisId}`, { method: 'DELETE' })

export const exportVendorAnalysis = (analysisId: number, format: AnalysisExportFormat) =>
  downloadFrom(`/vendor-work/analyses/${analysisId}/export?format=${format}`, `analysis.${format}`)

export type VendorTaskView = 'mine' | 'answer' | 'queued' | 'returned' | 'ready' | 'all'

/** One open task of the vendor, for its Tasks page. */
export interface VendorTask {
  step_assignment_id: number
  step_status: 'pending' | 'in_progress'
  /** The client's deadline for the vendor's admins and project managers;
   *  for its other members, the date they work to. */
  deadline: string | null
  /** The vendor's own due date; only its admins and project managers get it. */
  vendor_deadline?: string | null
  is_current: boolean
  job_id: number
  target_language: string
  word_count: number
  translated_count: number | null
  total_count: number | null
  file_id: number
  file_name: string
  project_id: number
  project_name: string
  source_language: string
  step_name: string
  /** The job's last step: nobody works it next, so its delivery takes no comment. */
  is_last_step: boolean
  assigned_to: number | null
  assignee_name: string
  /** Set while the task is handed in and waits for delivery. */
  vendor_ready_at: string | null
  /** Who handed it in ('' when nobody). */
  ready_by_name: string
  /** Their comment for the vendor's admins and project managers. */
  vendor_ready_note: string | null
  /** Set on a task a later step sent back, until it is delivered again. */
  vendor_returned_at: string | null
  /** Who had the task when it was sent back, and why; only the vendor's
   *  admins and project managers get them ('' and null for everyone else). */
  vendor_returned_from: number | null
  returned_from_name: string
  vendor_return_reason: string | null
  /** The comment passed on with the task to its member; null when none. */
  vendor_return_note: string | null
  /** Waiting for the vendor's answer, proposed (the client decides on
   *  vendor_proposed_deadline) or accepted. */
  vendor_answer: Exclude<VendorAnswer, 'declined'>
  vendor_proposed_deadline: string | null
  /** When the client sent the task. */
  vendor_sent_at: string | null
}

export interface VendorTasksPage {
  data: VendorTask[]
  cursor: string
  has_more: boolean
}

export const listVendorTasks = (view: VendorTaskView, cursor = '', limit = 50) => {
  const qs = new URLSearchParams({ view, limit: String(limit) })
  if (cursor) qs.set('cursor', cursor)
  return request<VendorTasksPage>(`/vendor-work/tasks?${qs.toString()}`)
}

/** A vendor member the assign dialog offers: whether they may take every
 *  task and why not, and how well they fit the tasks. */
export interface AssignCandidate extends LimitVerdict, AssignRank {
  id: number
  name: string
  email: string
  role: string
}

/** The vendor's enabled members, best match first, each with a verdict on
 *  every one of the tasks. */
export const listAssignCandidates = (taskIds: number[]) =>
  request<{ data: AssignCandidate[] }>(`/vendor-work/candidates?task_ids=${taskIds.join(',')}`).then(r => r.data)

/** Gives the vendor's tasks to one member, or back to the queue with null.
 *  dueDate sets the vendor's own due date in the same write (null clears
 *  it); leave it out to keep the tasks' dates. note is the comment passed on
 *  with the tasks that were sent back ('' for none), all their member reads
 *  about why; leave it out to keep what they have. */
export const assignVendorTasks = (taskIds: number[], userId: number | null, dueDate?: string | null, note?: string) =>
  request<{ data: { assigned: number; user_id: number | null } }>('/vendor-work/tasks/assign', {
    method: 'POST',
    body: JSON.stringify({
      task_ids: taskIds, user_id: userId,
      ...(dueDate !== undefined && { due_date: dueDate }),
      ...(note !== undefined && { note }),
    }),
  }).then(r => r.data)

/** Sets the vendor's own due date on its tasks, or clears it with null. All or none. */
export const setVendorTaskDueDate = (taskIds: number[], dueDate: string | null) =>
  request<{ data: { updated: number; due_date: string | null } }>('/vendor-work/tasks/due-date', {
    method: 'POST',
    body: JSON.stringify({ task_ids: taskIds, due_date: dueDate }),
  }).then(r => r.data)

/** How many tasks a later step sent back wait for an admin or project
 *  manager to pass them on. Admins and project managers. */
export const getVendorReturnedCount = () =>
  request<{ data: { count: number } }>('/vendor-work/tasks/returned-count').then(r => r.data.count)

/** How many of the vendor's tasks wait for delivery. Admins and project managers. */
export const getVendorReadyCount = () =>
  request<{ data: { count: number } }>('/vendor-work/tasks/ready-count').then(r => r.data.count)

/** The most jobs one internal-thread count request names, as the server checks. */
const INTERNAL_THREAD_JOBS_PER_REQUEST = 200

/** How many open internal comment threads the vendor has on each job: what a
 *  delivery with `share_comments` shares with the client. A job with none is
 *  left out. Admins and project managers. */
export const getVendorInternalThreads = (jobIds: number[]) =>
  Promise.all(chunk(jobIds, INTERNAL_THREAD_JOBS_PER_REQUEST).map(part =>
    request<{ data: { job_id: number; open_threads: number }[] }>(`/vendor-work/internal-comments?job_ids=${part.join(',')}`).then(r => r.data),
  )).then(parts => parts.flat())

/** Sends handed-in tasks back to whoever has them, to work again. All or none. */
export const sendBackVendorTasks = (taskIds: number[]) =>
  request<{ data: { sent_back: number } }>('/vendor-work/tasks/send-back', {
    method: 'POST',
    body: JSON.stringify({ task_ids: taskIds }),
  }).then(r => r.data)

/** How many of the vendor's tasks wait for its answer. Admins and project managers. */
export const getVendorAnswerCount = () =>
  request<{ data: { count: number } }>('/vendor-work/tasks/answer-count').then(r => r.data.count)

const answerTasks = (path: string, body: Record<string, unknown>) =>
  request<{ data: { answered: number } }>(`/vendor-work/tasks/${path}`, {
    method: 'POST',
    body: JSON.stringify(body),
  }).then(r => r.data)

/** Accepts tasks that wait for the vendor's answer. All or none. */
export const acceptVendorTasks = (taskIds: number[]) => answerTasks('accept', { task_ids: taskIds })

/** Declines tasks with a reason: they go back to the client. All or none. */
export const declineVendorTasks = (taskIds: number[], reason: string) =>
  answerTasks('decline', { task_ids: taskIds, reason })

/** Proposes another deadline (UTC ISO) for the client to approve. All or none. */
export const proposeVendorDeadline = (taskIds: number[], deadline: string) =>
  answerTasks('propose-deadline', { task_ids: taskIds, deadline })
