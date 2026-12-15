import { request } from './request'
import type { Segment, Translation } from './projects'
import type { Edits, FuzzyMatch, Index, Ref, SearchResult, WordCandidate } from '../types/editor'
import type { JobResult } from '../types/scopecomplete'
import type { Placeable } from '../types/placeable'
import { editorApiPath, type EditorId } from '../lib/editor-scope'

export type { Editor as EditorEditor, Index as EditorIndex, Ref as EditorRef, WordCandidate, FuzzyMatch, ScopeFile, EditBlock } from '../types/editor'
export type { JobResult as ScopeCompleteResult } from '../types/scopecomplete'

/** One segment with its translation in the job's language, if any. */
export interface EditorRow {
  segment: Segment
  translation: Translation | null
  /** The text the translation held when its last finished workflow step
   *  round ended: the track-changes baseline. Null when there is none. */
  previous_step_text: string | null
  /** The source's placeables, in text order, for the editor to mark and
   *  offer for insertion. */
  placeables: Placeable[]
}

/** Rows one request may ask for. Mirrors editor.MaxRows. */
export const EDITOR_MAX_ROWS = 500

export const getEditorIndex = (id: EditorId) =>
  request<{ data: Index }>(editorApiPath(id, 'index')).then(r => r.data)

/** These segments with their translations, in scope order. */
export const getEditorRows = (id: EditorId, segmentIds: readonly number[]) =>
  request<{ data: EditorRow[] }>(editorApiPath(id, 'rows', `segment_ids=${segmentIds.join(',')}`)).then(r => r.data)

/** The text a document preview shows in each segment's place. */
export type PreviewSide = 'target' | 'source'

/** File formats with a document preview. Mirrors preview.Supports. */
export const PREVIEW_FORMATS: readonly string[] = ['html', 'markdown', 'mdx', 'txt', 'docx', 'xlsx', 'pptx', 'idml', 'svg']

/** What the preview pane says for a file format without a preview. */
export const PREVIEW_NOT_SUPPORTED = 'Preview is not supported for this file type.'

/**
 * A job's file rendered for the editor's preview pane. `html` and the Word
 * file in `docx` carry each segment's text between marks (lib/preview-marks);
 * a workbook's cells carry `data-seg` instead.
 */
export interface DocumentPreview {
  kind: 'html' | 'docx' | 'unavailable'
  /** Why an unavailable preview is unavailable, when it is not the file type. */
  reason?: string
  html?: string
  /** The marked Word file, base64. */
  docx?: string
  /** A workbook's visible sheets, and the one rendered. */
  sheets?: string[]
  sheet?: string
  /** The sheet has more rows or columns than the preview shows. */
  truncated?: boolean
}

export const getDocumentPreview = (jobId: number, side: PreviewSide, sheet: string, signal?: AbortSignal) => {
  const params = new URLSearchParams({ side })
  if (sheet) params.set('sheet', sheet)
  return request<{ data: DocumentPreview }>(`/jobs/${jobId}/preview?${params}`, { signal }).then(r => r.data)
}

export interface EditorSearch {
  text: string
  source: boolean
  target: boolean
  caseSensitive: boolean
  regex: boolean
}

/** Segment ids whose text matches, in scope order. */
export const searchEditor = (id: EditorId, s: EditorSearch, signal?: AbortSignal) => {
  const params = new URLSearchParams({
    q: s.text,
    source: s.source ? '1' : '0',
    target: s.target ? '1' : '0',
    case: s.caseSensitive ? '1' : '0',
    regex: s.regex ? '1' : '0',
  })
  return request<{ data: SearchResult }>(editorApiPath(id, 'search', params), { signal })
    .then(r => r.data.segment_ids)
}

/** Who last edited each row by hand, and when; only rows a person edited. */
export const getEditorEdits = (id: EditorId) =>
  request<{ data: Edits }>(editorApiPath(id, 'edits')).then(r => r.data)

export const getEditorRefs = (id: EditorId) =>
  request<{ data: Ref[] }>(editorApiPath(id, 'refs')).then(r => r.data)

/** Translations whose target contains `word` anywhere; the caller narrows to whole words. */
export const getWordCandidates = (id: EditorId, word: string) =>
  request<{ data: WordCandidate[] }>(editorApiPath(id, 'word', `word=${encodeURIComponent(word)}`)).then(r => r.data)

/** Confirmed segments of the editor's files whose source is like this segment's, best first. */
export const getEditorFuzzy = (id: EditorId, segmentId: number) =>
  request<{ data: FuzzyMatch[] }>(editorApiPath(id, 'fuzzy', `segment_id=${segmentId}`)).then(r => r.data)

/** Open comments per translation of the editor's files; none: left out. */
export const getEditorCommentCounts = (id: EditorId) =>
  request<{ data: { translation_id: number; comment_count: number }[] }>(editorApiPath(id, 'comment-counts')).then(r => r.data)

/**
 * Complete the caller's step on each file of a multi-file editor (all of
 * them, or `job_ids`), one by one: a result per file, in editor order.
 * `steps` names the step in progress the caller saw per job (the index's
 * `step_id`); a job whose step moved on since is left alone, so sending the
 * request again never advances a job twice.
 */
export const completeEditorScope = (id: EditorId, body: {
  comment: string
  /** The comment for the next assignee of single jobs (job id → comment),
   *  each instead of `comment`; an empty one passes nothing on. */
  comments?: Record<number, string>
  approve_all: boolean
  job_ids?: number[]
  steps?: Record<number, number>
  /** A vendor's admin or project manager hands the steps in, ready to
   *  deliver, instead of delivering them. A vendor's linguist always does. */
  hand_in?: boolean
  /** A vendor's delivery shares its open internal comment threads of each
   *  job with the client. */
  share_comments?: boolean
}) =>
  request<{ data: JobResult[] }>(editorApiPath(id, 'complete'), { method: 'POST', body: JSON.stringify(body) }).then(r => r.data)
