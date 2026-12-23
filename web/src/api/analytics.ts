import { request } from './request';
import { chunk } from '../lib/utils';
import { downloadJobExport } from './download';
// `ExportFormat` is defined once in api/projects.ts (the file-level export
// path) and re-used here by the job-level path so both surfaces share
// one enum and one mental model. See ExportFormat docstring there.
import type { ExportFormat } from './projects';
import type { StepType } from './workflows';
import type { TMEntryStatus } from './tms';
import type { AIRunSummary } from '../lib/ai-run-summary';
import type { SearchScope } from '../lib/text-search';
import type { ListProjectPartWordsRow } from '../types/generated';
import type { Setup as AnalysisBandsSetup } from '../types/analysisbands';

/** Where a task sent to a vendor organization stands: waiting for its
 *  answer, proposed (it asks for another deadline, the client approves or
 *  rejects it), accepted, or declined (back with the client). */
export type VendorAnswer = 'waiting' | 'proposed' | 'accepted' | 'declined'

/** A task's vendor answer; all absent on a task never sent to a vendor. */
export interface VendorAnswerFields {
  vendor_answer?: VendorAnswer | '' | null;
  /** When the task was sent to the vendor. */
  vendor_sent_at?: string | null;
  /** The deadline the vendor proposes, while vendor_answer is proposed. */
  vendor_proposed_deadline?: string | null;
  /** The vendor that declined the task, and why (client's views only). */
  declined_by_vendor_name?: string | null;
  vendor_decline_reason?: string | null;
}

// Jobs
export interface JobWorkflowStep extends VendorAnswerFields {
  // id is the active step ASSIGNMENT id — the target for deadline edits
  // (PATCH /api/jobs/{jobId}/workflow/steps/{id}/deadline).
  id: number;
  step_name: string;
  // step_order lets row-level views (project page) gate first-step-only
  // actions (Apply TM / MT / Predict). The CAT editor doesn't need this
  // field — it loads the full steps list — but every consumer of `Job`
  // benefits from it being present.
  step_order: number;
  assigned_to?: number;
  assignee_name?: string;
  /** The vendor organization the step is with; its people are not shown. */
  vendor_org_id?: number;
  vendor_org_name?: string;
  status: string;
  is_last_step: boolean;
  /** The job's first step: the first of the project's steps that runs for
   *  its language. Apply TM / MT are offered only in it. */
  is_first_step: boolean;
  // True when the active step carries a QE+APE AI engine — gates the
  // manager "Re-run AI step" button in JobPipelineActions.
  is_ai_step: boolean;
  // human / hybrid / ai / pretranslate. Optional only for fixtures that
  // predate the field; the API always sends it.
  step_type?: StepType;
  // Deadline lives on the active assignment. ISO 8601 or null.
  deadline: string | null;
  /** The filtered view the task is joined in: the view's tasks hold its
   *  segments, so it opens read-only for a linguist. */
  task_view_id?: number;
}

export type FailedPhase = 'ai_step' | 'pretranslation';

export interface JobResources {
  tm: boolean;
  term_base: boolean;
  mt: boolean;
  qa_profile: boolean;
}

export interface Job {
  id: number;
  file_id: number;
  target_language: string;
  word_count: number;
  // Project context rides along with the job so the CAT editor works for
  // linguists too — they're barred from GET /api/projects (RequireManager).
  project_id: number;
  project_name: string;
  // The project is archived: every task of it is read-only.
  project_archived?: boolean;
  source_language: string;
  file_name: string;
  file_format: string;
  // False when the file's strings are plain text ("Strings contain HTML" off).
  file_inline_html?: boolean;
  // The file configuration the file was read with, as named at upload; null
  // for a file read before there were any.
  file_configuration?: string | null;
  // An Excel file with a column per target language: the Files tab downloads
  // its languages as one workbook.
  file_multilingual?: boolean;
  file_created_at: string;
  segment_count: number;
  status: string;
  pipeline_status: string;
  current_step?: string;
  error_message?: string;
  // Which automation a failed job stopped in, and so what Re-run runs again.
  // Present only while pipeline_status is 'failed'.
  failed_phase?: FailedPhase;
  // Why the last pre-translation asked for MT and got none: the MT router has
  // no engine for this language, or an AI engine that can't translate it.
  mt_skip_reason?: 'no_route' | 'no_provider';
  // Set while a cooperative stop is pending on a running pipeline (ISO
  // timestamp). Cleared once the run lands on pipeline_status 'stopped'.
  stop_requested_at?: string | null;
  translated_count?: number;
  total_count?: number;
  workflow_step?: JobWorkflowStep;
  // Order of the workflow's first human or hybrid step (0 without one):
  // Clear is offered while the current task's step_order is at or before it.
  last_clear_step_order: number;
  // Which resources the project sets up for the job's language pair. The
  // Resources panel names a missing one instead of saying "No matches".
  resources?: JobResources;
  counts: {
    total: number;
    untranslated: number;
    pre_translated: number;
    auto_approved: number;
    needs_review: number;
    approved: number;
    // Exact clear counts (locked + empty rows excluded) — used by the
    // Clear-translations dialog to show the real number, not "up to N".
    clearable_non_confirmed: number;
    clearable_all: number;
  };
  created_at: string;
  updated_at: string;
}

// The server takes at most 500 ids per request.
const LIST_JOB_IDS_MAX = 500

// listJobs: every job of the project, or with `ids` only those jobs.
export async function listJobs(projectId: number, opts: { ids?: number[] } = {}): Promise<Job[]> {
  if (!opts.ids) return request<{ data: Job[] }>(`/projects/${projectId}/jobs`).then(r => r.data)
  const pages = await Promise.all(chunk(opts.ids, LIST_JOB_IDS_MAX).map(ids =>
    request<{ data: Job[] }>(`/projects/${projectId}/jobs?ids=${ids.join(',')}`).then(r => r.data)))
  return pages.flat()
}

export const getJob = (jobId: number) =>
  request<{ data: Job }>(`/jobs/${jobId}`).then(r => r.data);

// Wire literal must match pipeline.PhaseSkipNoSegments in
// internal/pipeline/translate.go.
export interface ApplyPhaseResponse {
  message: string;
  job_id: number;
  skip_reason?: 'no_segments';
  // True when the run was stopped mid-way (POST /jobs/{id}/stop); the
  // segments translated so far are kept.
  stopped?: boolean;
  // True when the run used up today's allowance of the plan: what it filled
  // is kept and the rest runs by itself the next day (UTC).
  waiting?: boolean;
  // See `TaskReopenedFlag` in api/projects.ts.
  task_reopened?: boolean;
  // Segments skipped because someone else has them open.
  held?: number;
  // An AI step run's segments sent and left out.
  summary?: AIRunSummary;
}

const applyPhase = (jobId: number, phase: 'tm' | 'mt', translationIds?: number[]) =>
  request<ApplyPhaseResponse>(`/jobs/${jobId}/${phase}-apply`, {
    method: 'POST',
    ...(translationIds ? { body: JSON.stringify({ translation_ids: translationIds }) } : {}),
  });

/** Apply TM on the whole job, or on the given rows (at most SEGMENT_BULK_MAX). */
export const applyJobTM = (jobId: number, translationIds?: number[]) => applyPhase(jobId, 'tm', translationIds);

/** Apply MT on the whole job, or on the given rows (at most SEGMENT_BULK_MAX). */
export const applyJobMT = (jobId: number, translationIds?: number[]) => applyPhase(jobId, 'mt', translationIds);

/** One answer for a run sent in chunks: stopped, waiting or reopened if any
 *  chunk was, "nothing to do" only if every chunk had nothing to do, held
 *  added up. */
export function mergeApplyResponses(parts: readonly ApplyPhaseResponse[]): ApplyPhaseResponse {
  return {
    message: parts[parts.length - 1]?.message ?? '',
    job_id: parts[0]?.job_id ?? 0,
    stopped: parts.some(p => p.stopped) || undefined,
    waiting: parts.some(p => p.waiting) || undefined,
    task_reopened: parts.some(p => p.task_reopened) || undefined,
    skip_reason: parts.length > 0 && parts.every(p => p.skip_reason === 'no_segments') ? 'no_segments' : undefined,
    held: parts.reduce((n, p) => n + (p.held ?? 0), 0),
  };
}

// Re-run the job's active QE+APE workflow step.
// Manager-gated.
export const runJobAIStep = (jobId: number) =>
  request<ApplyPhaseResponse>(`/jobs/${jobId}/ai-step`, { method: 'POST' });

// MT preview for a single source segment. When translationId is passed and
// the pipeline already MT'd that segment, the backend returns the stored
// output (stored=true) instead of live-calling the engine — with AI-as-MT
// a live call is a paid LLM round trip per segment click. Segments without
// stored MT are fetched live on demand and not persisted. Cached client-side via React Query staleTime.
export const getMTPreview = (jobId: number, sourceText: string, translationId?: number | null) =>
  request<{ text: string; rich_text?: string; engine: string; stored?: boolean; insert_token?: string }>(
    `/jobs/${jobId}/mt-preview?source_text=${encodeURIComponent(sourceText)}${translationId ? `&translation_id=${translationId}` : ''}`,
  );

export const exportJob = (jobId: number, format: ExportFormat = 'source') =>
  downloadJobExport(jobId, format);

export const deleteJob = (jobId: number) =>
  request<void>(`/jobs/${jobId}`, { method: 'DELETE' });

// Runs a failed job's automation again — the AI step or pre-translation, per
// `failed_phase`. 202 once queued; 409 when the job is not failed or already
// running; 403 for a non-manager on an AI-step error.
export const rerunJob = (jobId: number) =>
  request<{ status: 'queued'; phase: FailedPhase }>(`/jobs/${jobId}/rerun`, { method: 'POST' });

// Accepts a failed AI run on a hybrid step: the error is cleared and the step
// stays in progress without the AI pass. 204; 403 for a non-manager; 409 when
// the job has no AI-step error or its step is not hybrid.
export const skipJobAIStep = (jobId: number) =>
  request<void>(`/jobs/${jobId}/skip-ai-step`, { method: 'POST' });

// Cooperative stop of the running pipeline: lands at the next chunk boundary.
// 202 while the stop is pending; 409 when nothing is running or a stop is
// already pending. Same access as Apply TM/MT (managers + assigned linguist).
export const stopJob = (jobId: number) =>
  request<{ status: 'stopping'; job_id: number }>(`/jobs/${jobId}/stop`, { method: 'POST' });

// --- Productivity ---

export interface ProductivityEntry {
  /** null for a vendor organization's row: its work, never its people. */
  user_id: number | null;
  user_name: string;
  target_language?: string;
  segments_edited: number;
  words_edited: number;
  total_editing_time_ms: number;
  words_per_hour: number;
  avg_edit_distance: number;
  avg_ter?: number;
}

export const getProjectProductivity = (projectId: number) =>
  request<{ data: ProductivityEntry[] }>(`/projects/${projectId}/productivity`).then(r => r.data);

// Per-workflow-step productivity. Same metrics as
// ProductivityEntry plus the step identity, read from translation_history so
// every step's contribution is visible (not just the last editor).
export interface StepProductivityEntry extends ProductivityEntry {
  step_assignment_id: number;
  step_name: string;
  step_order: number;
}

export const getProjectStepProductivity = (projectId: number) =>
  request<{ data: StepProductivityEntry[] }>(`/projects/${projectId}/productivity/by-step`).then(r => r.data);

// ─── Workflows ───

export interface JobStepAssignment extends VendorAnswerFields {
  id: number;
  job_id: number;
  workflow_step_id: number;
  assigned_to: number | null;
  status: string;     // pending, in_progress, completed, rejected
  started_at: string | null;
  completed_at: string | null;
  created_at: string;
  step_name: string;
  step_order: number;
  role_required: string;
  step_type: StepType;
  /** The hybrid or AI step's AI router; null on other steps. */
  ai_router_id: number | null;
  /** What the step's last AI run sent and left out; null before its first run. */
  ai_last_run?: AIRunSummary | null;
  assignee_name: string | null;
  assignee_email: string | null;
  /** The vendor organization the step is with; assigned_to is then the
   *  viewer's own id or null, since the vendor's people stay private. */
  vendor_tenant_id?: number | null;
  vendor_org_name?: string;
  /** When the vendor's linguist handed the step in; only the viewer acting
   *  for that vendor sees it, anyone else gets null. */
  vendor_ready_at?: string | null;
  /** The comment it was handed in with, for that same viewer only. */
  vendor_ready_note?: string | null;
  /** When a later step sent the job back to this vendor's task, and the
   *  comment for whoever has it; only the viewer acting for that vendor. */
  vendor_returned_at?: string | null;
  vendor_return_note?: string | null;
  rejection_reason: string;
  /** The comment written when the step before was completed, for whoever
   *  works this step; null when that hand-off came without one. */
  handoff_note: string | null;
  /** When this step is due for this job, ISO 8601 (the deadline lives
   *  on the assignment, resolved for the job's target language). A
   *  vendor's member other than its admins and project managers gets the
   *  date they work to. */
  deadline: string | null;
  /** The vendor's own due date; only the vendor's admins and project
   *  managers get it. */
  vendor_deadline?: string | null;
}

/** The client approves or rejects the deadlines its vendors proposed for up
 *  to 200 tasks (job_step_assignments ids). All or none. */
export const answerVendorDeadlines = (taskIds: number[], approve: boolean) =>
  request<{ data: { answered: number; approved: boolean } }>('/vendor-deadlines', {
    method: 'POST',
    body: JSON.stringify({ task_ids: taskIds, approve }),
  }).then(r => r.data);

export const listJobSteps = (jobId: number) =>
  request<{ data: JobStepAssignment[] }>(`/jobs/${jobId}/workflow/steps`).then(r => r.data);

/** One job's assignment for one workflow step — a cell of the project task matrix. */
export interface ProjectTask extends VendorAnswerFields {
  /** job_step_assignments.id — the target for assign / deadline edits. */
  id: number;
  job_id: number;
  workflow_step_id: number;
  status: 'pending' | 'in_progress' | 'completed' | 'rejected';
  deadline: string | null;
  assigned_to: number | null;
  assignee_name: string | null;
  /** The vendor organization the task is with; its people stay private. */
  vendor_org_id?: number | null;
  vendor_org_name?: string | null;
  /** When the vendor's linguist handed the task in; only the vendor's own
   *  project page has it. */
  vendor_ready_at?: string | null;
  /** The vendor's own due date; only the vendor's own project page has it. */
  vendor_deadline?: string | null;
  /** A later step sent the job back to the task: when, who had it, why, and
   *  the comment passed on; only the vendor's own project page has them. */
  vendor_returned_at?: string | null;
  vendor_returned_from?: number | null;
  vendor_return_reason?: string | null;
  /** The comment the task's member reads about it. */
  vendor_return_note?: string | null;
  completed_at: string | null;
  rejection_reason: string;
  /** The comment this task was handed by the step before; null when none. */
  handoff_note: string | null;
  step_name: string;
  step_order: number;
  step_type: StepType;
  /** A task split into parts: each part's linguist, in file order (0 and ''
   *  for a part with nobody on it). Empty when the task is not split. */
  part_assignee_ids?: number[];
  part_assignee_names?: string[];
  /** Each part's start position, 'open' or 'completed', and due date
   *  (RFC 3339, '' for none), in the same order. */
  part_starts?: number[];
  part_statuses?: string[];
  part_deadlines?: string[];
  /** The filtered view the task is joined in (0 for none), and the
   *  linguists of the tasks it created, in task order ('' for nobody). */
  task_view_id?: number;
  task_view_assignee_names?: string[];
  /** How many of the tasks it created are completed. */
  task_view_done?: number;
  /** The view's state (creating, ready, failed, cancelling) and why it failed. */
  task_view_state?: string;
  task_view_failure?: string;
  /** Its files have begun to move on: the view is done. */
  task_view_moved_on?: boolean;
  /** Each part's words, in the same order: not sent with the task list, but
   *  filled in from listProjectPartWords (withPartWords). */
  part_words?: number[];
}

/** Every step assignment of every job in the project. Manager-only. */
export const listProjectTasks = (projectId: number) =>
  request<{ data: ProjectTask[] }>(`/projects/${projectId}/tasks`).then(r => r.data);

/** The words of each part of every split task in the project, one row per
 *  part. A sum over each split file, so it is fetched apart from the task
 *  list, which refetches while a pipeline runs. Manager-only. */
export const listProjectPartWords = (projectId: number) =>
  request<{ data: ListProjectPartWordsRow[] }>(`/projects/${projectId}/tasks/part-words`).then(r => r.data);

/** The server refuses a hand-off comment or a rejection reason longer than this. */
export const MAX_NOTE_LENGTH = 4000;

/** Completes the job's current step. `comment` is the hand-off note shown to
 *  whoever works the next step. */
export const advanceJobStep = (jobId: number, comment?: string) =>
  request<{ data: { status: string; message?: string; next_step_id?: number } }>(`/jobs/${jobId}/workflow/advance`, {
    method: 'POST',
    body: JSON.stringify({ comment: comment ?? '' }),
  }).then(r => r.data);

export interface RejectStepInput {
  reason?: string;
  /** The step assignment to reopen; omitted = the nearest earlier human or
   *  hybrid step. */
  toStepId?: number;
  /** Run the reopened hybrid step's AI again (managers). An AI step always
   *  runs again. */
  rerunAI?: boolean;
}

/** Sends the job back to an earlier step. */
export const rejectJobStep = (jobId: number, input: RejectStepInput = {}) =>
  request<{ data: { status: string; reopened_step_id?: number; rerun_ai?: boolean } }>(`/jobs/${jobId}/workflow/reject`, {
    method: 'POST',
    body: JSON.stringify({ reason: input.reason ?? '', to_step_id: input.toStepId, rerun_ai: input.rerunAI ?? false }),
  }).then(r => r.data);

/** Who a task goes to: a member of the org, or a vendor organization's queue. */
export type AssignTarget = { user_id: number } | { vendor_org_id: number };

/** Most tasks one bulk assignment takes; a larger selection goes in several. */
export const MAX_ASSIGN_TASKS = 1000;

/** Gives tasks of one project to a member or a vendor's queue, all or
 *  nothing; the person hears about them once. `changed` is how many changed hands. */
export const assignProjectTasks = (projectId: number, taskIds: number[], to: AssignTarget) =>
  request<{ data: { assigned: boolean; changed: number } }>(`/projects/${projectId}/tasks/assign`, {
    method: 'POST',
    body: JSON.stringify({ task_ids: taskIds, ...to }),
  }).then(r => r.data);

// ─── Notifications ───

export interface Notification {
  id: number;
  tenant_id: number;
  user_id: number;
  event_type: string;
  subject: string;
  body_preview: string;
  reference_type: string;
  reference_id: number;
  read: boolean;
  emailed: boolean;
  created_at: string;
  /** Where the notice opens in the app, when it points inside a page (a
   *  comment in the editor); otherwise reference_type decides. */
  link_path?: string | null;
}

export interface NotificationPreferences {
  email_assignment: boolean;
  email_rejection: boolean;
  email_completion: boolean;
  email_deadline: boolean;
  email_issue_updates: boolean;
  email_comments: boolean;
}

export const listNotifications = (opts?: { unread?: boolean; cursor?: number; limit?: number }) => {
  const params = new URLSearchParams();
  if (opts?.unread) params.set('unread', 'true');
  if (opts?.cursor) params.set('cursor', String(opts.cursor));
  if (opts?.limit) params.set('limit', String(opts.limit));
  const qs = params.toString();
  return request<{ data: Notification[]; cursor: number; has_more: boolean }>(`/notifications${qs ? '?' + qs : ''}`).then(r => r);
};

export const getUnreadCount = () =>
  request<{ count: number }>('/notifications/count').then(r => r.count);

export const markNotificationRead = (id: number) =>
  request(`/notifications/${id}/read`, { method: 'PATCH' });

export const markAllNotificationsRead = () =>
  request('/notifications/read-all', { method: 'POST' });

export const getNotificationPreferences = () =>
  request<{ data: NotificationPreferences }>('/notification-preferences').then(r => r.data);

export const updateNotificationPreferences = (prefs: NotificationPreferences) =>
  request<{ data: NotificationPreferences }>('/notification-preferences', {
    method: 'PUT',
    body: JSON.stringify(prefs),
  }).then(r => r.data);

// ─── Org notification rules ───

export interface OrgNotificationRules {
  notify_assignment: boolean;
  notify_rejection: boolean;
  notify_completion: boolean;
  notify_deadline: boolean;
}

export const getOrgNotificationRules = () =>
  request<{ data: OrgNotificationRules }>('/org/notification-rules').then(r => r.data);

export const updateOrgNotificationRules = (rules: OrgNotificationRules) =>
  request<{ data: OrgNotificationRules }>('/org/notification-rules', {
    method: 'PUT',
    body: JSON.stringify(rules),
  }).then(r => r.data);

// ─── Org Settings ───

export interface OrgSettings {
  /** Everyone with an address on `domain` can join on the Portal's sign-in page, as a customer. */
  open_registration: boolean;
  domain: string | null;
  /** What those who join through the email domain (as customers) may use in
   * the portal: workflows with a human step too, or without one only. */
  domain_portal_human: boolean;
  /** A standalone number counts as one word in files uploaded from now on. */
  count_numbers_as_words: boolean;
  /** The bands of a saved analysis with their weights; every project and
   * template without fuzzy bands of its own follows them. */
  analysis_bands: AnalysisBandsSetup;
}

export const getOrgSettings = () =>
  request<OrgSettings>('/org/settings');

export const updateOrgSettings = (settings: Partial<OrgSettings>) =>
  request<OrgSettings>('/org/settings', {
    method: 'PUT',
    body: JSON.stringify(settings),
  });

// ─── Concordance search ───

export interface ConcordanceResult {
  id: number;
  source_text: string;
  target_text: string;
  // Inline-tag-bearing form for display. Null when the TM entry has no
  // XLIFF tags. Frontend's <SegmentText> renders chips when present,
  // falls back to plain text otherwise.
  source_rich_text?: string | null;
  target_rich_text?: string | null;
  source_language: string;
  target_language: string;
  tm_name: string;
  // pending: confirmed in this project but not final yet.
  status?: TMEntryStatus;
  // From a TM used in the reverse language pair, shown in the searched
  // direction.
  reversed?: boolean;
}

export interface TermConcordanceResult {
  id: number;
  source_term: string;
  target_term: string;
  status: string;
  notes: string;
  term_base_name: string;
}

export interface ConcordanceResponse {
  tm_matches: ConcordanceResult[];
  term_matches: TermConcordanceResult[];
}

export interface ConcordanceOptions {
  /** Match the query only as a word of its own ("chin", not "watching"). */
  wholeWord?: boolean;
  /** The side to search, in the TMs and the term bases; both when left out. */
  scope?: SearchScope;
}

export const concordanceSearch = (projectId: number, sourceLang: string, targetLang: string, query: string, opts: ConcordanceOptions = {}) =>
  request<ConcordanceResponse>(`/tms/concordance?project_id=${projectId}&source_language=${sourceLang}&target_language=${targetLang}&q=${encodeURIComponent(query)}${opts.wholeWord ? '&whole_word=true' : ''}${opts.scope && opts.scope !== 'both' ? `&scope=${opts.scope}` : ''}`);
