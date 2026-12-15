import { request } from './request';
import type { Entry } from '@/types/llmdebug';

// ─── Dev-only LLM/extension debug feed ───
//
// GET /api/debug/llm/calls streams every outbound provider call (OpenAI/Claude
// MT + QE+APE, extension calls) captured by the in-memory ring on
// the backend. The route only exists when the server runs with
// DEV_AUTO_LOGIN=true — production answers 404 (ApiError.status === 404).

export type LLMDebugEntry = Entry;

export interface LLMDebugCallsResponse {
  entries: LLMDebugEntry[];
  last_seq: number;
}

/** Cursor poll: returns entries with seq > after, ascending. */
export const listLLMDebugCalls = (after: number) =>
  request<{ data: LLMDebugCallsResponse }>(`/debug/llm/calls?after=${after}`).then(r => r.data);

// ─── The org's own calls (AI and MT "Logs" tabs) ───
//
// GET /api/llm-calls: the caller's org's calls, newest first, paged. A call
// belongs to the org it was made for. Managers and up; 404 when the server
// keeps no log.

export interface OrgLLMCallFilter {
  /** Kinds to show; empty or missing = every kind. */
  kinds?: readonly string[]
  jobId?: number
  fileId?: number
}

export interface OrgLLMCallsPage {
  data: LLMDebugEntry[]
  cursor: number
  has_more: boolean
  /** The oldest call the log still holds, whatever the filters. */
  oldest?: string
  /** The log could not be read in full in time. */
  partial: boolean
}

export function listOrgLLMCalls(filter: OrgLLMCallFilter, cursor = 0): Promise<OrgLLMCallsPage> {
  const p = new URLSearchParams()
  if (filter.kinds?.length) p.set('kind', filter.kinds.join(','))
  if (filter.jobId) p.set('job_id', String(filter.jobId))
  if (filter.fileId) p.set('file_id', String(filter.fileId))
  if (cursor) p.set('cursor', String(cursor))
  const qs = p.toString()
  return request<OrgLLMCallsPage>(`/llm-calls${qs ? `?${qs}` : ''}`)
}

/** One of the org's calls by its id, for a call link. 404 once the log no
 *  longer keeps it, or when it is another org's. */
export const getOrgLLMCall = (id: string) =>
  request<{ data: LLMDebugEntry }>(`/llm-calls/${encodeURIComponent(id)}`).then(r => r.data)
