import type { ReviewFormat } from './download'
import { ApiError, getToken } from './request'

const BASE = '/api'

/** One segment an import changes, for the preview. Texts are chip text: inline tags as `<1>`, `{2}`. */
export interface ReimportChange {
  key: string
  /** The segment's number, as the editor shows it ("5", "5.1"). */
  number: string
  source: string
  old_text: string
  new_text: string
  old_status: string
  new_status: string
}

/** Why a row of a review file is not imported. */
export type RejectReason = 'tags' | 'source_changed' | 'unknown_row' | 'duplicate'

export interface RejectedRow {
  /** Empty when the row matched no segment. */
  key?: string
  /** The row's segment number; empty when the file's # cell is not one. */
  number: string
  reason: RejectReason
}

/**
 * Conflict report returned by `POST /api/files/{fileID}/reimport`.
 * Mirrors `internal/file/reimport.go::ReimportResult` 1:1 so refactors on
 * the Go side surface here as TS errors immediately.
 */
export interface ReimportResult {
  /** The kind of file read. */
  format: 'xliff' | ReviewFormat
  /** Segments with a new text. */
  updated: number
  /** Segments whose text is unchanged but whose status (or lock) the file changed. */
  status_changed: number
  /** Segments the import locks. */
  locked: number
  /** Locked segments the file unlocks. */
  unlocked: number
  /** Locks in the file left out because only managers can lock. */
  locks_not_applied: number
  skipped_locked: number
  /** Segments someone else has open in the editor; never written. */
  skipped_held: number
  skipped_approved: number
  /** Locked segments the file would unlock; they wait for force, like an overwrite. */
  skipped_unlock: number
  /** Approved segments a forced import changed (a new text or a lower status). */
  approved_overwritten: number
  untouched_no_change: number
  extra_in_upload: number
  missing_from_upload: number
  /** Rows of a review file not imported (a broken tag, a row that matches no segment). */
  rejected: number
  /** Reviewer comments added (a dry run: would add). */
  comments: number
  force_required: boolean
  applied: boolean
  /** The rows' approvals and locks as the run saw them; pass it back as `ifSnapshot`. */
  snapshot?: string
  /** The apply wrote nothing: an approval or a lock changed since the preview. */
  stale?: boolean
  /** The changed segments; at most 1,000, the counts stay complete. */
  changes: ReimportChange[]
  changes_truncated?: boolean
  rejected_rows?: RejectedRow[]
  rejected_truncated?: boolean
  /** Who saved a review file last, to offer as the reviewer's name. */
  suggested_reviewer?: string

  locks_not_applied_keys?: string[]
  skipped_locked_keys?: string[]
  skipped_held_keys?: string[]
  skipped_approved_keys?: string[]
  skipped_unlock_keys?: string[]
  extra_in_upload_keys?: string[]
  missing_from_upload_keys?: string[]

  locks_not_applied_truncated?: boolean
  skipped_locked_truncated?: boolean
  skipped_held_truncated?: boolean
  skipped_approved_truncated?: boolean
  skipped_unlock_truncated?: boolean
  extra_in_upload_truncated?: boolean
  missing_from_upload_truncated?: boolean
}

export interface ReimportOptions {
  /** Target language code; required by the server. Sent normalized server-side. */
  lang: string
  /** When true, the server also changes approved segments (a new text or a lower status) and unlocks the locked segments the file unlocks. A locked segment the file keeps locked never changes. */
  force?: boolean
  /** When true, the locked segments the file unlocks stay locked and unchanged, and the rest applies; they then need no `force`. */
  keepLocks?: boolean
  /** Compute the report without changing anything. */
  dryRun?: boolean
  /** Confirm the changed segments the file gives no status for (every segment of a review file) instead of sending them back to review. */
  confirmChanged?: boolean
  /** The person outside OpenLoc who edited the file. */
  reviewer?: string
  /** The preview's `snapshot`: the apply writes nothing if an approval or a lock changed since. */
  ifSnapshot?: string
}

/**
 * POST `/api/files/{fileID}/reimport` with an XLIFF or a review file (.docx or .xlsx);
 * the server reads the kind from the file name.
 *
 * Uses XHR like the other multipart uploads (`uploadFile`, `importTMFile`).
 * Status-code branching is explicit so callers can distinguish:
 *   - 200 → conflict report, may have `force_required=true`
 *   - 400 → user-fixable input error (parse fail, dup keys, oversized lang param)
 *   - 409 → the task cannot take edits now (in error, or its AI step is running)
 *   - 413 → too many segments, body carries the cap message
 *   - 5xx → server fault
 */
export const reimportFile = (
  fileId: number,
  file: File,
  opts: ReimportOptions,
): Promise<ReimportResult> => postReimport(`files/${fileId}/reimport`, file, opts)

/**
 * POST `/api/views/{viewID}/tasks/{taskID}/reimport` with a bilingual
 * XLIFF from the task's download: the server finds the file by the XLIFF's
 * name and changes only the task's segments. Same report as `reimportFile`.
 */
export const reimportViewTask = (
  viewId: number,
  taskId: number,
  file: File,
  opts: Omit<ReimportOptions, 'lang'>,
): Promise<ReimportResult> => postReimport(`views/${viewId}/tasks/${taskId}/reimport`, file, opts)

function postReimport(path: string, file: File, opts: Partial<ReimportOptions>): Promise<ReimportResult> {
  return new Promise<ReimportResult>((resolve, reject) => {
    const params = new URLSearchParams()
    if (opts.lang) params.set('lang', opts.lang)
    if (opts.force) params.set('force', 'true')
    if (opts.keepLocks) params.set('keep_locks', 'true')
    if (opts.dryRun) params.set('dry_run', 'true')
    if (opts.confirmChanged) params.set('confirm_changed', 'true')

    const xhr = new XMLHttpRequest()
    const form = new FormData()
    form.append('file', file)
    // A person's name: in the body, not in the URL access logs keep.
    if (opts.reviewer?.trim()) form.append('reviewer', opts.reviewer.trim())
    if (opts.ifSnapshot) form.append('if_snapshot', opts.ifSnapshot)
    xhr.open('POST', `${BASE}/${path}?${params.toString()}`)
    const token = getToken()
    if (token && token !== '__cookie_auth__') {
      xhr.setRequestHeader('Authorization', `Bearer ${token}`)
    }
    xhr.withCredentials = true

    xhr.onload = () => {
      // Try to parse the body once — both success and error responses use JSON.
      let body: unknown
      try {
        body = xhr.responseText ? JSON.parse(xhr.responseText) : undefined
      } catch {
        reject(new ApiError(xhr.status, 'Invalid response from server'))
        return
      }
      if (xhr.status >= 200 && xhr.status < 300) {
        const data = (body as { data?: ReimportResult } | undefined)?.data
        if (!data) {
          reject(new ApiError(xhr.status, 'Malformed response: missing data'))
          return
        }
        resolve(data)
        return
      }
      // Error path. Carry the full body for the caller.
      const errMsg =
        (body as { error?: { message?: string } | string } | undefined)?.error
      const message =
        typeof errMsg === 'string'
          ? errMsg
          : errMsg?.message || xhr.statusText || 'Import failed'
      reject(new ApiError(xhr.status, message, body))
    }
    xhr.onerror = () => reject(new ApiError(0, 'Network error during import'))
    xhr.onabort = () => reject(new ApiError(0, 'Import cancelled'))
    xhr.send(form)
  })
}
