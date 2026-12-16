import { apiErrorCode, request } from './request'

// The report form's side of the issue tracker, a separate service: a member
// sends a report through this server, and opens the tracker's own issue pages
// with a pass this server asks for. Managers see their org's issues there,
// other members their own.

export type IssueKind = 'bug' | 'enhancement' | 'feature_request' | 'question' | 'feedback'
/** A question or feedback: words for the support team, with no severity, no priority and no title of its own. */
export const isPlainIssueKind = (kind: IssueKind) => kind === 'question' || kind === 'feedback'
/** Bugs only. */
export type IssueSeverity = 'minor' | 'major' | 'critical' | 'blocker'
/** How soon the reporter needs it. A bug, an enhancement and a feature request each have one. */
export type IssuePriority = 'low' | 'medium' | 'high'
export type IssueArea =
  | 'editor' | 'projects' | 'tasks' | 'tm' | 'terminology' | 'mt' | 'chat' | 'qa' | 'workflow' | 'file_filters'
  | 'portals' | 'vendors' | 'labels' | 'organization' | 'general_settings' | 'dashboards' | 'issue_tracker'
  | 'integrations' | 'api' | 'mcp' | 'other'
/** The assistant's check of a report it wrote. The support team's alone. */
export type IssueVerification = 'verified' | 'not_reproduced' | 'unverified'

/** The assistant's check as the report form sends it, with the token that proves it. */
export interface IssueCheck {
  result: IssueVerification
  note: string
  token: string
}

/** What the app attaches to a report. The role is added by the tracker. */
export interface IssueContext {
  path?: string
  project_id?: number
  file_id?: number
  job_id?: number
  segment_id?: number
  browser?: string
  os?: string
  viewport?: string
  app_version?: string
  role?: string
  /** Set by the server when the report did not come from the form: "AI assistant". */
  via?: string
}

/**
 * One event of the action trail a report carries: the last pages, clicks,
 * failed API calls, console errors and notices before it. The support team
 * reads it; no model does.
 */
export type TrailEvent =
  | { at: string; kind: 'page'; path: string }
  | { at: string; kind: 'click'; target: string }
  /** body: the start of a failed call's response, in a recording only. */
  | { at: string; kind: 'api'; method: string; path: string; status: number; body?: string }
  | { at: string; kind: 'console'; message: string }
  | { at: string; kind: 'toast'; level: string; message: string }

/** One event of a watch-mode recording: the trail's events, and what the user typed in a field. */
export type RecordingEvent = TrailEvent | { at: string; kind: 'input'; target: string; value: string }

/**
 * The steps the user repeated while the browser recorded them, for the
 * support team. No model reads it.
 */
export interface IssueRecording {
  started_at: string
  ended_at: string
  events: RecordingEvent[]
}

/** The issue a report filed, as the tracker answers. */
export interface ReportedIssue {
  id: number
  title: string
  status: string
}

export interface NewIssue {
  kind: IssueKind
  /** Bugs only. */
  severity?: IssueSeverity
  /** Not for a question or feedback. */
  priority?: IssuePriority
  /** None is Other. */
  areas: IssueArea[]
  /** A question or feedback sent without one is titled by the server, from its first words. */
  title?: string
  description: string
  context: IssueContext
  files?: File[]
  /** A report the assistant wrote: its check, which only the support team sees. */
  verification?: IssueCheck
  /** The action trail, for the support team. */
  trail?: TrailEvent[]
  /** The recording of the steps, for the support team. */
  recording?: IssueRecording
}

export function createIssue(input: NewIssue): Promise<ReportedIssue> {
  const form = new FormData()
  form.append('kind', input.kind)
  if (input.kind === 'bug' && input.severity) form.append('severity', input.severity)
  if (input.priority) form.append('reported_priority', input.priority)
  for (const a of input.areas) form.append('areas', a)
  if (input.title) form.append('title', input.title)
  form.append('description', input.description)
  form.append('context', JSON.stringify(input.context))
  if (input.verification) {
    form.append('verification', input.verification.result)
    form.append('verification_note', input.verification.note)
    form.append('verification_token', input.verification.token)
  }
  if (input.trail?.length) form.append('trail', JSON.stringify(input.trail))
  if (input.recording) form.append('recording', JSON.stringify(input.recording))
  for (const f of input.files ?? []) form.append('files', f)
  return request<{ data: ReportedIssue }>('/issues', { method: 'POST', body: form }).then(r => r.data)
}

/** The tracker's issue pages for the signed-in member: an address that opens once, within two minutes. */
export interface EmbedPass {
  url: string
  expires_at: string
}

export interface EmbedPassRequest {
  /** Opens this issue instead of the list. */
  issue_id?: number
  theme: 'light' | 'dark'
  /** A built-in palette id. */
  palette?: string
}

const embedPass = (path: string, input: EmbedPassRequest): Promise<EmbedPass> =>
  request<{ data: EmbedPass }>(path, { method: 'POST', body: JSON.stringify(input) }).then(r => r.data)

export const createEmbedPass = (input: EmbedPassRequest) => embedPass('/issues/embed-pass', input)

/** The same for the support team's view, every org's issues: platform admins only, on a server that offers it. */
export const createTeamEmbedPass = (input: EmbedPassRequest) => embedPass('/platform/issues/embed-pass', input)

/** The tracker gives the team's view to neither this server nor this user (`createTeamEmbedPass`). */
export const isTeamViewRefused = (error: unknown) => apiErrorCode(error) === 'team_refused'
