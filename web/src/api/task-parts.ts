// A task (one workflow step of a job) split into parts, so several linguists
// work on one file at once. A part is a range of the job's segment
// positions: it starts at start_position and ends where the next part starts.
import { request } from './request'

export interface TaskPart {
  id: number
  start_position: number
  /** Where the next part starts; null for the last part. */
  end_position: number | null
  assigned_to: number | null
  assignee_name: string | null
  deadline: string | null
  status: 'open' | 'completed'
  completed_at: string | null
  /** Filled only when the list is asked with progress (`?progress=1`). */
  segments: number
  words: number
  /** Segments approved, by a person or by quality prediction. */
  confirmed: number
}

/** One segment position of the job and its words. */
export interface PositionWords {
  position: number
  words: number
}

export interface PartsLayout {
  positions: PositionWords[]
}

/** A part as the split dialog sends it: an existing one keeps its id. */
export interface TaskPartInput {
  id?: number
  start_position: number
  assigned_to: number | null
  deadline: string | null
}

const partsPath = (jobId: number, taskId: number) => `/jobs/${jobId}/workflow/steps/${taskId}/parts`

/** The parts of a task, empty when it is not split; with progress, each
 *  part's segments, words and confirmed segments too. */
export const listTaskParts = (jobId: number, taskId: number, progress = false) =>
  request<{ data: TaskPart[] }>(`${partsPath(jobId, taskId)}${progress ? '?progress=1' : ''}`).then(r => r.data)

/** The job's words per segment position. Managers. */
export const getPartsLayout = (jobId: number, taskId: number) =>
  request<{ data: PartsLayout }>(`${partsPath(jobId, taskId)}/layout`).then(r => r.data)

/** Replaces the parts of a task; an empty list takes the split away. Managers. */
export const setTaskParts = (jobId: number, taskId: number, parts: TaskPartInput[]) =>
  request<{ data: TaskPart[] }>(partsPath(jobId, taskId), {
    method: 'PUT',
    body: JSON.stringify({ parts }),
  }).then(r => r.data)

/** Completes a part: its linguist or a manager. The last open part completes the step. */
export const completeTaskPart = (jobId: number, taskId: number, partId: number) =>
  request<{ data: { step_advanced: boolean; workflow_completed: boolean } }>(`${partsPath(jobId, taskId)}/${partId}/complete`, {
    method: 'POST',
  }).then(r => r.data)

/** Reopens a completed part. Managers. */
export const reopenTaskPart = (jobId: number, taskId: number, partId: number) =>
  request<{ data: { reopened: boolean } }>(`${partsPath(jobId, taskId)}/${partId}/reopen`, {
    method: 'POST',
  }).then(r => r.data)
