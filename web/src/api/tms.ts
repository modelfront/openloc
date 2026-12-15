import { request, getToken, BASE } from './request';
import { downloadFrom } from './download';
import type { TextSearchOptions } from '@/lib/text-search';
import type { SheetMapping, SheetPreviewSheet } from './sheet-import';

export interface TMCollection {
  id: number;
  name: string;
  created_at: string;
  updated_at: string;
  entry_count?: number;
  // Pending entries (confirmed in projects that are not finished); not part
  // of entry_count. Only populated by the list endpoint.
  pending_count?: number;
  // Captured at creation. source_language + target_languages are
  // required for new TMs; legacy TMs created before this feature have them null.
  source_language?: string | null;
  target_languages?: string[] | null;
  customer_id?: number | null;
  // Only populated by the list endpoint (LEFT JOIN customers); null when the
  // TM has no customer.
  customer_name?: string | null;
  // Creator attribution. created_by is the user id (null for TMs created
  // before attribution existed); created_by_name is the resolved display name
  // (LEFT JOIN users, list endpoint only) and is '' when unknown.
  created_by?: number | null;
  created_by_name?: string;
}

export interface CreateTMInput {
  name: string;
  source_language: string;
  target_languages: string[];
  customer_id?: number | null;
}

// confirmed: offered to every project. pending: confirmed in a project that
// is not finished; only that project is offered it until its job completes.
export type TMEntryStatus = 'confirmed' | 'pending';

export interface TMEntry {
  id: number;
  tm_id: number;
  source_language: string;
  target_language: string;
  source_text: string;
  target_text: string;
  // Inline-tag-bearing form for display. Null when the entry has no XLIFF
  // tags (older imports, plain text segments). Frontend's <SegmentText>
  // component prefers rich_text when non-null and falls back to plain text.
  source_rich_text?: string | null;
  target_rich_text?: string | null;
  created_at: string;
  updated_at?: string;
  created_by?: string;
  updated_by?: string;
  tu_id?: string;
  usage_count?: number;
  status: TMEntryStatus;
  // The project that wrote the entry last; null for imported entries, and
  // the name is null once that project is deleted.
  project_id?: number | null;
  project_name?: string | null;
}

// TM Collections
export const listTMCollections = () =>
  request<{ data: TMCollection[] }>('/tms').then(r => r.data);

export const createTMCollection = (input: CreateTMInput) =>
  request<{ data: TMCollection }>('/tms', { method: 'POST', body: JSON.stringify(input) }).then(r => r.data);

export const renameTMCollection = (id: number, name: string) =>
  request<{ data: TMCollection }>(`/tms/${id}`, {
    method: 'PATCH',
    body: JSON.stringify({ name }),
  }).then(r => r.data);

export const deleteTMCollection = (id: number) =>
  request<void>(`/tms/${id}`, { method: 'DELETE' });

// TM Entries
export interface TMLanguagePair {
  source_language: string;
  target_language: string;
}

export const listTMLanguagePairs = (tmId: number) =>
  request<{ data: TMLanguagePair[] }>(`/tms/${tmId}/language-pairs`).then(r => r.data);

/** The labels a TM's entries were last edited under, for the "Edited by" filter. */
export const listTMEditors = (tmId: number) =>
  request<{ data: string[] }>(`/tms/${tmId}/editors`).then(r => r.data);

export interface TMEntriesPage {
  data: TMEntry[];
  cursor: number;
  has_more: boolean;
  /** Left out by a search on later pages, and when counting ran too long. */
  total?: number;
}

export const listTMEntries = (tmId: number, opts?: { limit?: number; cursor?: number; sourceLang?: string; targetLang?: string; updatedBy?: string; status?: TMEntryStatus; search?: string; searchOptions?: TextSearchOptions }): Promise<TMEntriesPage> => {
  const params = new URLSearchParams()
  if (opts?.limit) params.set('limit', String(opts.limit))
  if (opts?.status) params.set('status', opts.status)
  if (opts?.cursor) params.set('cursor', String(opts.cursor))
  if (opts?.sourceLang) params.set('source_language', opts.sourceLang)
  if (opts?.targetLang) params.set('target_language', opts.targetLang)
  if (opts?.updatedBy) params.set('updated_by', opts.updatedBy)
  if (opts?.search) params.set('q', opts.search)
  const so = opts?.searchOptions
  if (opts?.search && so) {
    if (so.searchSource !== so.searchTarget) params.set('scope', so.searchSource ? 'source' : 'target')
    if (so.exactMatch) params.set('exact', 'true')
    if (so.wholeWord) params.set('whole_word', 'true')
    if (so.caseSensitive) params.set('case_sensitive', 'true')
    if (so.useRegex) params.set('regex', 'true')
  }
  const qs = params.toString()
  return request<TMEntriesPage>(`/tms/${tmId}/entries${qs ? `?${qs}` : ''}`)
}

export const deleteTMEntry = (tmId: number, entryId: number) =>
  request<void>(`/tms/${tmId}/entries/${entryId}`, { method: 'DELETE' });

// One row of TM-entry edit history. Stored BEFORE values — i.e. the row
// captures the entry's state as it was BEFORE the change that produced this
// history record. Read newest-first from the backend (`ORDER BY created_at DESC`).
export interface TMEntryHistory {
  id: number;
  entry_id: number;
  source_text: string;
  target_text: string;
  source_rich_text?: string | null;
  target_rich_text?: string | null;
  changed_by_user_id?: number | null;
  changed_by_email?: string | null;
  change_reason: string;
  created_at: string;
}

export const listTMEntryHistory = (tmId: number, entryId: number) =>
  request<{ data: TMEntryHistory[] }>(`/tms/${tmId}/entries/${entryId}/history`).then(r => r.data);

// ─── TM bulk Find & Replace ────────────────────────────────────────────────

export type TMFRScope = 'source' | 'target' | 'both';

export interface TMFRMatch {
  entry_id: number;
  source_text: string;
  target_text: string;
  new_source_text: string;
  new_target_text: string;
  source_match_count: number;
  target_match_count: number;
}

// One page of matches; the totals cover the whole TM. next_cursor is null on
// the last page — pass it back as `cursor` to load the next one.
export interface TMFRFindResult {
  matches: TMFRMatch[];
  total_entries: number;
  total_replacements: number;
  next_cursor: number | null;
}

export interface TMFRReplaceResult {
  entries_updated: number;
  total_replacements: number;
}

interface TMFRBaseOpts {
  find: string;
  replace: string;
  caseSensitive?: boolean;
  scope?: TMFRScope;
  sourceLanguage?: string;
  targetLanguage?: string;
}

// Preview mode — returns one page of matches, never mutates.
export const tmFindReplaceFind = (
  tmId: number,
  opts: TMFRBaseOpts & { cursor?: number; limit?: number },
): Promise<TMFRFindResult> =>
  request<{ data: TMFRFindResult }>(`/tms/${tmId}/find-replace`, {
    method: 'POST',
    body: JSON.stringify({
      find: opts.find,
      replace: opts.replace,
      case_sensitive: opts.caseSensitive ?? false,
      mode: 'find',
      scope: opts.scope ?? 'both',
      source_language: opts.sourceLanguage ?? '',
      target_language: opts.targetLanguage ?? '',
      cursor: opts.cursor ?? 0,
      limit: opts.limit ?? 0,
    }),
  }).then(r => r.data);

// Apply mode — single transaction, every match updated + history row.
export const tmFindReplaceApply = (tmId: number, opts: TMFRBaseOpts): Promise<TMFRReplaceResult> =>
  request<{ data: TMFRReplaceResult }>(`/tms/${tmId}/find-replace`, {
    method: 'POST',
    body: JSON.stringify({
      find: opts.find,
      replace: opts.replace,
      case_sensitive: opts.caseSensitive ?? false,
      mode: 'replace_all',
      scope: opts.scope ?? 'both',
      source_language: opts.sourceLanguage ?? '',
      target_language: opts.targetLanguage ?? '',
    }),
  }).then(r => r.data);

// Inline edit. Mirrors `updateTranslationHuman` for optimistic locking:
// caller passes the `updated_at` last seen; backend rejects with 409 if the row
// has changed since. `expectedUpdatedAt` may be omitted only by scripted callers.
export const updateTMEntry = (
  tmId: number,
  entryId: number,
  payload: {
    sourceText: string;
    targetText: string;
    sourceRichText?: string | null;
    targetRichText?: string | null;
    expectedUpdatedAt?: string | null;
    changeReason?: string;
  },
) =>
  request<{ data: TMEntry }>(`/tms/${tmId}/entries/${entryId}`, {
    method: 'PATCH',
    body: JSON.stringify({
      source_text: payload.sourceText,
      target_text: payload.targetText,
      source_rich_text: payload.sourceRichText ?? '',
      target_rich_text: payload.targetRichText ?? '',
      ...(payload.expectedUpdatedAt ? { expected_updated_at: payload.expectedUpdatedAt } : {}),
      change_reason: payload.changeReason ?? 'edit',
    }),
  }).then(r => r.data);

// TMX Import/Export
export interface TMImport {
  id: number;
  tm_id: number;
  tenant_id: number;
  file_name: string;
  status: string; // pending, processing, completed, failed
  total_units: number;
  imported: number;
  skipped: number;
  breakdown: TMImportBreakdown;
  /** What a conflict did in this import; `both` for imports from before the
   *  choice. */
  on_conflict: TMImportOnConflict;
  error_message: string | null;
  created_at: string;
  updated_at: string;
}

/** What became of the units of an import: the skip reasons add up to the
 *  import's `skipped`; `overwritten` and `kept_both` are imported units. A
 *  count of zero is left out. */
export interface TMImportBreakdown {
  /** Not skips: imported units that met a conflict. Replaced the target of
   *  the TM's newest entry with their source (`newest`). */
  overwritten?: number;
  /** Added beside an entry with their source and another target (`both`). */
  kept_both?: number;
  /** Conflicts skipped: the entry was kept. */
  kept_existing?: number;
  /** Conflicts held for a person to decide. */
  held_for_review?: number;
  duplicate_in_tm?: number;
  duplicate_in_file?: number;
  not_confirmed?: number;
  /** `not_confirmed` by the status the file gives the unit. */
  not_confirmed_statuses?: Record<string, number>;
  locked?: number;
  no_translation?: number;
  /** Spreadsheet rows with an empty source cell, one per target column. */
  no_source?: number;
  /** CSV rows that could not be read. */
  unreadable?: number;
  failed?: number;
  /** The first failed units, by their id in the file. */
  failed_unit_ids?: string[];
  /** Imported units in a language pair the TM does not declare, by pair
   *  (`source|target`). A warning, not a skip. */
  other_language_pairs?: Record<string, number>;
  /** The downloadable report holds only part of the units left out. */
  report_truncated?: boolean;
}

/** What an import does with a unit whose source an entry of the TM, or an
 *  earlier unit of the file, holds with another target. */
export type TMImportOnConflict = 'newest' | 'existing' | 'both' | 'review'

/** Which units of an XLIFF file an import takes; TMX ignores it. */
export type TMImportUnits = 'confirmed' | 'all'

/** What a column of a spreadsheet imported into a TM holds. */
export type TMSheetField = 'source' | 'target'

/** How to read a spreadsheet into a TM: one entry per filled target cell. */
export type TMSheetMapping = SheetMapping<TMSheetField>

export type TMSheetPreviewSheet = SheetPreviewSheet<TMSheetField>

export interface TMSheetPreview {
  format: 'xlsx' | 'csv'
  sheets: TMSheetPreviewSheet[]
}

/** The choices of an import: `units` and `includeLocked` for XLIFF, `mapping`
 *  for Excel and CSV, `onConflict` for every format. */
export interface TMImportOptions {
  units?: TMImportUnits;
  /** Also take the units the file marks translate="no". */
  includeLocked?: boolean;
  mapping?: TMSheetMapping;
  /** What a conflict does; the server's default, `newest`, when left out. */
  onConflict?: TMImportOnConflict;
}

/** Uploads a TMX, XLIFF, Excel or CSV file into a TM; the import runs in the
 *  background. */
export const importTMFile = (
  tmId: number,
  file: File,
  onUploadProgress?: (pct: number) => void,
  options: TMImportOptions = {},
): { promise: Promise<TMImport>; abort: () => void } => {
  const xhr = new XMLHttpRequest()
  const promise = new Promise<TMImport>((resolve, reject) => {
    const form = new FormData()
    if (options.units) form.append('units', options.units)
    if (options.includeLocked) form.append('include_locked', 'true')
    if (options.mapping) form.append('mapping', JSON.stringify(options.mapping))
    if (options.onConflict) form.append('on_conflict', options.onConflict)
    form.append('file', file)
    xhr.open('POST', `${BASE}/tms/${tmId}/import`)
    const token = getToken()
    if (token && token !== '__cookie_auth__') xhr.setRequestHeader('Authorization', `Bearer ${token}`)
    xhr.withCredentials = true

    if (onUploadProgress) {
      xhr.upload.onprogress = (e) => {
        if (e.lengthComputable) {
          onUploadProgress(Math.round((e.loaded / e.total) * 100))
        }
      }
    }

    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        try {
          const body = JSON.parse(xhr.responseText)
          resolve(body.data)
        } catch {
          reject(new Error('Invalid response'))
        }
      } else {
        try {
          const err = JSON.parse(xhr.responseText)
          reject(new Error(err.error?.message || xhr.statusText))
        } catch {
          reject(new Error(xhr.statusText))
        }
      }
    }
    xhr.onerror = () => reject(new Error('Upload failed'))
    xhr.onabort = () => reject(new Error('Upload cancelled'))
    xhr.send(form)
  })
  return { promise, abort: () => xhr.abort() }
}

export const listTMImports = (tmId: number) =>
  request<{ data: TMImport[] }>(`/tms/${tmId}/imports`).then(r => r.data);

/** What an XLIFF file holds, for the import dialog. */
export interface TMXliffPreview {
  units: number;
  /** Units the file marks translate="no". */
  locked: number;
}

/** Counts the units of an XLIFF file without importing any. */
export const previewTMXliffImport = (tmId: number, file: File) => {
  const form = new FormData()
  form.append('file', file)
  return request<{ data: TMXliffPreview }>(`/tms/${tmId}/import/preview`, { method: 'POST', body: form }).then(r => r.data)
}

/** Reads the start of an .xlsx or .csv for the mapping step. Stores nothing. */
export const previewTMSheetImport = (tmId: number, file: File) => {
  const form = new FormData()
  form.append('file', file)
  return request<{ data: TMSheetPreview }>(`/tms/${tmId}/import/sheet/preview`, { method: 'POST', body: form }).then(r => r.data)
}

/** The file an import's skipped units download as: a CSV table to read, or a
 *  TMX file to correct and import again. */
export type TMImportReportFormat = 'csv' | 'tmx';

/** Downloads the units an import left out. */
export const downloadTMImportReport = (tmId: number, importId: number, format: TMImportReportFormat) =>
  downloadFrom(`/tms/${tmId}/imports/${importId}/report?format=${format}`, `units not imported.${format}`);

/** What a TMX export holds: confirmed entries (the default), pending ones
 *  alone, or both. */
export type TMExportScope = 'confirmed' | 'pending' | 'all';

export const exportTMX = (tmId: number, tmName: string, scope: TMExportScope = 'confirmed') =>
  scope === 'confirmed'
    ? downloadFrom(`/tms/${tmId}/export`, `${tmName}.tmx`)
    : downloadFrom(`/tms/${tmId}/export?status=${scope}`, `${tmName} (${scope}).tmx`);

// ─── TM matches (editor sidebar) ───

/** Why a match was docked: a region or script variant on the source or the
 *  target side, a punctuation/case/spacing-only difference, or the penalty
 *  set on the entry's TM. */
export type TMPenaltyKind = 'source_variant' | 'target_variant' | 'near_exact' | 'tm' | 'reversed'

export interface TMPenalty {
  kind: TMPenaltyKind;
  percent: number;
  // Set on the variant kinds only.
  tm_language?: string;
  project_language?: string;
}

export interface TMMatch {
  score: number;
  source_text: string;
  target_text: string;
  // Inline-tag-bearing form for display + insert. Null when the TM entry has
  // no XLIFF tags (older imports, plain pairs). EditorSidebar prefers this
  // when present so chips render in the side panel AND get inserted as chips
  // into the editor on click.
  source_rich_text?: string | null;
  target_rich_text?: string | null;
  tm_name: string;
  tm_id: number;
  // The match % as the Match column shows it (101 for an in-context exact
  // match, which needs the translation id in the lookup).
  percent: number;
  // The segment's own source with no penalty: the match pre-translation
  // approves. A fuzzy match can read 100% without it.
  exact?: boolean;
  // When the entry was added and last changed (ISO), and who did it: the
  // stored label ("Name <email>" for an editor change, a TMX creationid/changeid
  // for an import), without the email unless the caller is a manager, and
  // empty when no person is recorded (the creator of an entry the editor wrote).
  created_at: string;
  updated_at: string;
  created_by: string;
  updated_by: string;
  // The deductions that took percent below the text similarity; absent when
  // nothing docked the match.
  penalties?: TMPenalty[];
  // Confirmed in this project but not final yet: only this project is offered
  // it until its job completes.
  pending?: boolean;
  // From a TM used in the reverse language pair, shown in the job's
  // direction; never confirmed automatically.
  reversed?: boolean;
  // How many placeables target_text and target_rich_text took from the
  // segment's source; absent when the target is the entry's own.
  placeables_replaced?: number;
  // Signed note of this match; a draft save that inserts it records the
  // match on the segment. Absent when the server issues none.
  insert_token?: string;
}

// translationId names the segment, so an exact match can score 101% in context.
export const getTMMatches = (jobId: number, sourceText: string, translationId?: number | null) =>
  request<{ matches: TMMatch[] }>(
    `/jobs/${jobId}/tm-matches?source_text=${encodeURIComponent(sourceText)}${translationId ? `&translation_id=${translationId}` : ''}`,
  ).then(r => r.matches);
