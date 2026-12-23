import type { ChipColor } from '@/components/ui/chip'
import { STATUS_COLORS, STATUS_LABELS } from '@/lib/project-status'
import { isManagerRole, isCustomerRole } from '@/lib/roles'
import { translateOnly } from '@/lib/portal-host'
import { ApiError, type Job, type PortalFileResult, type PortalRequest, type PortalRequestStatus, type PortalSetup, type PortalSetupLanguages } from '@/api'
import { jobReadiness } from '@/lib/file-readiness'

/** A portal request's state as a chip. Draft, running and done take the
 * project status names and colours, so a request reads the same on the Portal
 * and on Projects; editing is yellow, failed red. */
export const PORTAL_STATUS_COLORS: Record<PortalRequestStatus, ChipColor> = {
  draft: STATUS_COLORS.draft,
  running: STATUS_COLORS.in_progress,
  done: STATUS_COLORS.completed,
  editing: 'yellow',
  failed: 'red',
}

export const PORTAL_STATUS_LABELS: Record<PortalRequestStatus, string> = {
  draft: STATUS_LABELS.draft,
  running: STATUS_LABELS.in_progress,
  done: STATUS_LABELS.completed,
  editing: 'Editing',
  failed: 'Failed',
}

/** The step label of a job whose completed task an edit reopened
 *  (pipeline.ReopenedStepLabel on the server). */
const REOPENED_STEP = 'Task reopen complete'

/**
 * Whether a job of a portal request opens in the editor: its machine
 * translation is done, or an edit reopened it. The project page's twin of
 * portalDownloadable (the server's done or editing).
 */
export function portalJobOpens(job: Job): boolean {
  if (job.pipeline_status === 'in_progress' && job.current_step === REOPENED_STEP) return true
  return jobReadiness(job) === 'ready'
}

/** A language that downloads: finished, or reopened in the editor. */
export function portalDownloadable(status: string): boolean {
  return status === 'done' || status === 'editing'
}

/** Why a translation in this state does not download or open yet; none
 *  when it does. */
export function downloadBlocked(status: string): string | undefined {
  if (portalDownloadable(status)) return undefined
  return status === 'failed' ? 'This translation failed.' : 'Wait until this translation is finished.'
}

/**
 * Whether the role opens its own file requests in the CAT editor: a customer
 * or a manager, the roles that use the portal; on the Portal's own host a
 * customer alone. False while the account loads.
 */
export function portalMayEdit(role: string | undefined | null): boolean {
  return isCustomerRole(role) || (isManagerRole(role) && !translateOnly(role))
}

/** The CAT editor on one language of a file request. */
export function portalEditorPath(requestId: number, jobId: number): string {
  return `/projects/${requestId}/jobs/${jobId}/edit`
}

export function portalStatusChip(status: string): { color: ChipColor; label: string } {
  const s = status as PortalRequestStatus
  return { color: PORTAL_STATUS_COLORS[s] ?? 'grey', label: PORTAL_STATUS_LABELS[s] ?? 'Unknown' }
}

/**
 * The setup the form starts on: the user's last choice while it is still
 * offered, else the org's default, else the first one. Null when there is none.
 */
export function preselectSetupId(setups: readonly PortalSetup[], lastSetupId: number | null | undefined): number | null {
  if (lastSetupId != null && setups.some(s => s.id === lastSetupId)) return lastSetupId
  const fallback = setups.find(s => s.is_default) ?? setups[0]
  return fallback?.id ?? null
}

/**
 * The languages a setup offers: its template's own, else every language in
 * `all`.
 */
export function setupLanguageCodes(setup: Partial<PortalSetupLanguages> | undefined, all: readonly string[]) {
  return {
    sources: setup?.source_language ? [setup.source_language] : [...all],
    targets: setup?.target_languages?.length ? [...setup.target_languages] : [...all],
  }
}

/** The words to translate: each file's words once per target language. */
export function requestTotalWords(req: Pick<PortalRequest, 'files'>): number {
  return req.files.reduce((n, f) => n + f.word_count * f.languages.length, 0)
}

/** Whether every language of a file is finished. */
export function fileDone(file: Pick<PortalFileResult, 'languages'>): boolean {
  return file.languages.length > 0 && file.languages.every(l => l.status === 'done')
}

/** "1 word", "1,234 words". */
export function wordCount(n: number): string {
  return `${n.toLocaleString()} ${n === 1 ? 'word' : 'words'}`
}

/** How many target languages a setup takes; null when it takes any. */
export function setupLanguageCount(setup: Pick<PortalSetupLanguages, 'target_languages'>): number | null {
  return setup.target_languages.length > 0 ? setup.target_languages.length : null
}

/** Whether two language lists hold the same languages, in any order. */
export function sameLanguages(a: readonly string[], b: readonly string[]): boolean {
  return a.length === b.length && a.every(x => b.includes(x))
}

/** Attention keys of the MCP settings page's connect steps, one per AI app,
 * and of the MCP address any other app pastes. */
export const AI_APP_KEYS = {
  chatgpt: 'connect-chatgpt',
  claude: 'connect-claude',
  copilot: 'connect-copilot-studio',
  other: 'connect-any',
} as const

export const PORTAL_NOT_SET_UP_MESSAGE = 'The translation portal is not set up yet. Ask your admin.'

/** What an owner or admin reads instead: they can set it up themselves. */
export const PORTAL_NOT_SET_UP_ADMIN_MESSAGE = 'The translation portal is not set up yet. Add a portal setup to start translating.'

/** The Portal page's tabs, one route each. Settings is owner/admin only. */
export const PORTAL_PATH = '/portal'
export const PORTAL_SETTINGS_PATH = '/portal/settings'

/** The help page on the portal: what it is for and what it can do. */
export const PORTAL_DOCS_PATH = '/docs/guides/translation-portal'

const ERROR_MESSAGES: Record<string, string> = {
  portal_not_set_up: PORTAL_NOT_SET_UP_MESSAGE,
  rate_limited: 'Too many requests at once. Wait a moment and try again.',
}

/** The error code the server put in its error body, if any. */
export function apiErrorCode(err: unknown): string | undefined {
  if (!(err instanceof ApiError)) return undefined
  const body = err.body as { error?: { code?: string } } | undefined
  return body?.error?.code
}

/** A friendly message for the portal's known error codes, else the server's own. */
export function portalErrorText(err: unknown, fallback: string): string {
  const code = apiErrorCode(err)
  if (code && ERROR_MESSAGES[code]) return ERROR_MESSAGES[code]
  return err instanceof Error && err.message ? err.message : fallback
}

/** The API page: every role's personal access keys and a link to the developer docs. */
export const API_PAGE_PATH = '/api'

/** The Projects list holding one user's portal requests. */
export function portalProjectsPath(userId: number | undefined): string {
  const q = new URLSearchParams({ created_via: 'portal' })
  if (userId != null) q.set('created_by', String(userId))
  return `/projects?${q}`
}
