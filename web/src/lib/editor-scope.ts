// The CAT editor shows a scope: one job, or jobs of one project in one target
// language opened together (internal/editor/scope.go). Its caches and its
// server routes are keyed by an editor id: the job id for one job, a
// "<project>:<job>,<job>…" string for several. A job's own cache helpers
// (query-invalidation) also reach every open scope that holds the job, so a
// segment row patches the grid it sits in whichever kind it is.

import type { QueryClient } from '@tanstack/react-query'
import { MaxScopeJobs } from '@/types/editor'

/** Files one multi-file request works on (Complete step, a QA run): a large
 *  editor goes in several requests, each short enough to answer in time. */
export const SCOPE_JOBS_PER_REQUEST = 25

/** A job id, or a multi-file scope's "<project>:<job>,<job>…", with
 *  "~<view task>" when it lists one filtered view task's rows only. */
export type EditorId = number | string

/** The editor id of these jobs of a project: the job itself when only one.
 *  A filtered view task always takes the project's routes, which narrow the
 *  rows to that task. */
export function scopeEditorId(projectId: number, jobIds: readonly number[], viewTaskId?: number | null): EditorId {
  if (viewTaskId != null) return `${projectId}:${jobIds.join(',')}~${viewTaskId}`
  return jobIds.length === 1 ? jobIds[0] : `${projectId}:${jobIds.join(',')}`
}

/** A multi-file editor id's parts. */
function scopeParts(id: string): { projectId: string; jobs: string; viewTask: string | null } {
  const [head, viewTask] = id.split('~')
  const [projectId, jobs] = head.split(':')
  return { projectId, jobs, viewTask: viewTask ?? null }
}

/** The project form of an editor id, also for one job: for the routes that
 *  exist only on a project, such as completing the step. */
export function projectScopeId(projectId: number, jobIds: readonly number[]): EditorId {
  return `${projectId}:${jobIds.join(',')}`
}

/** The jobs an editor id stands for. */
export function editorJobIds(id: EditorId): number[] {
  if (typeof id === 'number') return [id]
  return scopeParts(id).jobs.split(',').map(Number)
}

/**
 * The API path of an editor route for this editor id: the job's own
 * `/jobs/{id}/editor/…`, or the project's `/projects/{id}/editor/…?jobs=`
 * (and `&view_task=` for a filtered view task).
 * `query` is added as more parameters.
 */
export function editorApiPath(id: EditorId, route: string, query?: URLSearchParams | string): string {
  const extra = query ? String(query) : ''
  if (typeof id === 'number') return `/jobs/${id}/editor/${route}${extra ? `?${extra}` : ''}`
  const { projectId, jobs, viewTask } = scopeParts(id)
  const params = [`jobs=${jobs}`, ...(viewTask ? [`view_task=${viewTask}`] : []), ...(extra ? [extra] : [])]
  return `/projects/${projectId}/editor/${route}?${params.join('&')}`
}

/** The editor caches open on this job: its own and every scope holding it. */
export function editorIdsHolding(queryClient: QueryClient, jobId: number): EditorId[] {
  const ids = new Set<EditorId>([jobId])
  for (const q of queryClient.getQueryCache().findAll({ queryKey: ['job-translations'] })) {
    const id = q.queryKey[1]
    if (typeof id === 'string' && editorJobIds(id).includes(jobId)) ids.add(id)
  }
  return [...ids]
}

/** A translation's job, and whether the caller may edit its file now. */
export interface TranslationJob {
  jobId: number
  canEdit: boolean
}

/**
 * The translations by job, in the order given, leaving out unknown ids and
 * those of files the caller may not edit, which are counted. Each job's own
 * endpoint then takes its part.
 */
export function groupByJob(ids: readonly number[], jobOf: (translationId: number) => TranslationJob | undefined) {
  const byJob = new Map<number, number[]>()
  let readOnly = 0
  for (const id of ids) {
    const file = jobOf(id)
    if (!file) continue
    if (!file.canEdit) {
      readOnly++
      continue
    }
    const list = byJob.get(file.jobId)
    if (list) list.push(id)
    else byJob.set(file.jobId, [id])
  }
  return { byJob, readOnly }
}

export interface ScopeCandidate {
  project_id: number
  target_language: string
}

/**
 * Why these jobs cannot open in one editor, or null when they can. The server
 * checks the same rule; this only decides whether "Open in editor" is offered.
 */
export function openTogetherBlock(jobs: readonly ScopeCandidate[]): string | null {
  if (jobs.length === 0) return 'Select the files to open'
  if (jobs.length > MaxScopeJobs) return `Open at most ${MaxScopeJobs} files together`
  if (new Set(jobs.map(j => j.project_id)).size > 1) return 'Select files of one project'
  if (new Set(jobs.map(j => j.target_language)).size > 1) return 'Select files of one target language'
  return null
}

/** Every file of a scope with a step in progress was handed in by the
 *  viewer's vendor linguist, so a manager's Complete step only delivers. */
export function scopeHandedIn(files: readonly { step_id?: number; step_handed_in: boolean }[]): boolean {
  const open = files.filter(f => f.step_id != null)
  return open.length > 0 && open.every(f => f.step_handed_in)
}
