import { request } from './request';
import { downloadFrom } from './download';

// The translation portal: quick machine translation of a text (on the spot,
// nothing stored) or files (the files sent together are one request), for owners, admins, project
// managers and customers, never linguists. Customers use nothing else.
// Owner/admin configure it.

export interface PortalConfig {
  /** False until an admin has published a setup. */
  ready: boolean;
  max_text_chars: number;
  max_file_bytes: number;
  max_targets: number;
  /** The most files one request holds, sent together or added later. */
  max_files: number;
  /** The most bytes all the files of one request may hold together. */
  max_send_bytes: number;
  last_setup_id: number | null;
  /** The org's extra file endings (`.arb`), taken as well as OpenLoc's own. */
  file_endings: string[];
}

/** The languages a setup takes, from its template: empty means any. */
export interface PortalSetupLanguages {
  source_language: string;
  target_languages: string[];
}

/** An engine a setup may use: `provider` is a `ProviderIcon` key. */
export interface PortalEngine {
  provider: string;
  name: string;
}

/** An AI portal setup finishes on its own; a human one has a step a person works. */
export type PortalSetupKind = 'ai' | 'human';

/** A setup the user may pick: one the org offers. */
export interface PortalSetup extends PortalSetupLanguages {
  id: number;
  name: string;
  is_default: boolean;
  kind: PortalSetupKind;
  /** A step runs on its own (AI or MT); a human setup with one is AI and human. */
  automated: boolean;
  /** It also translates pasted text (a Pre-translation-only workflow). */
  text: boolean;
  /** One per provider. */
  engines: PortalEngine[];
}

/** `draft`: files stored, nothing runs until it is sent. `editing`:
 * finished, then reopened by the customer who sent it in the CAT editor. */
export type PortalRequestStatus = 'draft' | 'running' | 'done' | 'editing' | 'failed';

export interface PortalLanguageResult {
  language: string;
  status: PortalRequestStatus;
  error?: string;
  /** Opens the file in this language in the CAT editor. */
  job_id: number;
}

/** One file of a request, with its target languages. */
export interface PortalFileResult {
  id: number;
  name: string;
  word_count: number;
  /** Words filled from the TM, over every target language. */
  tm_words: number;
  /** tm_words as a share of all the words to translate, 0 to 100. */
  tm_percent: number;
  languages: PortalLanguageResult[];
}

/** A file the server left out of a request, with why. */
export interface PortalNotSent {
  name: string;
  error: string;
}

/** The files sent together, as one request. */
export interface PortalRequest {
  id: number;
  /** The files' names, as many as fit in about 60 characters, then how many more; the user may rename it. */
  name: string;
  /** True once the user gave it a name of their own; false while the name lists its files. */
  renamed: boolean;
  created_at: string;
  setup_id: number | null;
  source_language: string;
  target_languages: string[];
  status: PortalRequestStatus;
  progress: number;
  word_count: number;
  /** Words filled from the TM, over every target language. */
  tm_words: number;
  /** tm_words as a share of all the words to translate, 0 to 100. */
  tm_percent: number;
  /** In the order they were sent. */
  files: PortalFileResult[];
  /** Only on the answer to a send or to added files. */
  not_sent?: PortalNotSent[];
}

/** A request of files. No targets makes a draft. */
export interface PortalRequestInput {
  source: string;
  targets: string[];
  setup_id?: number;
  files: File[];
}

/** The languages a draft is sent with. */
export interface PortalSendInput {
  source: string;
  targets: string[];
  setup_id?: number;
}

/** A text to translate on the spot. */
export interface PortalTextInput {
  source: string;
  targets: string[];
  setup_id?: number;
  text: string;
}

export interface PortalTextTranslation {
  language: string;
  status: 'done' | 'failed';
  text?: string;
  error?: string;
}

/** A text's translations, one per target language, as asked. */
export interface PortalText {
  source_language: string;
  setup_id: number;
  word_count: number;
  translations: PortalTextTranslation[];
}

export interface PortalOrgSetup extends Partial<PortalSetupLanguages> {
  template_id: number;
  label: string;
  is_default: boolean;
  template_name?: string;
  mt_router_id?: number;
  mt_router_name?: string;
  /** Read only. */
  kind?: PortalSetupKind;
  /** Read only: a step runs on its own, AI or machine translation. A human
   * setup with one is both. */
  automated?: boolean;
  /** Read only: it also translates pasted text. */
  text?: boolean;
  /** Read only: the template's label values, Customer and Domain first. */
  labels?: PortalTemplateLabel[];
  /** Read only, on a saved setup: the engines its MT router and its AI steps' routers may use, one per provider. */
  engines?: PortalEngine[];
}

/** One label value of a setup's template. */
export interface PortalTemplateLabel {
  name: string;
  value: string;
  /** Set on the built-in labels, Customer and Domain. */
  system_key?: 'customer' | 'domain';
}

export interface PortalSettings {
  org_setups: PortalOrgSetup[];
  /** The templates that may be published as setups: every template with a
   * workflow. Read only. */
  candidates?: PortalOrgSetup[];
}

export const getPortalConfig = () =>
  request<{ data: PortalConfig }>('/portal/config').then(r => r.data);

export const listPortalSetups = () =>
  request<{ data: PortalSetup[] }>('/portal/setups').then(r => r.data);

export const deletePortalRequest = (id: number) =>
  request<void>(`/portal/requests/${id}`, { method: 'DELETE' });

export const renamePortalRequest = (id: number, name: string) =>
  request<{ data: PortalRequest }>(`/portal/requests/${id}`, { method: 'PATCH', body: JSON.stringify({ name }) }).then(r => r.data);

function filesForm(files: File[]): FormData {
  const form = new FormData();
  for (const f of files) form.append('file', f);
  return form;
}

/** Sends files as a new request; with no targets they wait as a draft. */
export function createPortalRequest(input: PortalRequestInput): Promise<PortalRequest> {
  const form = filesForm(input.files);
  form.append('source', input.source);
  for (const t of input.targets) form.append('targets', t);
  if (input.targets.length === 0) form.append('draft', 'true');
  if (input.setup_id != null) form.append('setup_id', String(input.setup_id));
  return request<{ data: PortalRequest }>('/portal/requests', { method: 'POST', body: form }).then(r => r.data);
}

/** Adds files to one of the user's requests (or their draft). */
export const addPortalFiles = (id: number, files: File[]) =>
  request<{ data: PortalRequest }>(`/portal/requests/${id}/files`, { method: 'POST', body: filesForm(files) }).then(r => r.data);

/** Starts a draft with its languages. */
export const sendPortalDraft = (id: number, input: PortalSendInput) =>
  request<{ data: PortalRequest }>(`/portal/requests/${id}/send`, { method: 'POST', body: JSON.stringify(input) }).then(r => r.data);

/** The user's latest draft, or null. */
export const getPortalDraft = () =>
  request<{ data: PortalRequest | null }>('/portal/draft').then(r => r.data);

/** Translates a text on the spot; the server keeps no copy of the text. */
export const translatePortalText = (input: PortalTextInput) =>
  request<{ data: PortalText }>('/portal/translate', { method: 'POST', body: JSON.stringify(input) }).then(r => r.data);

export const getPortalRequest = (id: number) =>
  request<{ data: PortalRequest }>(`/portal/requests/${id}`).then(r => r.data);

/** The user's latest requests, newest first. */
export const listPortalRequests = (limit: number) =>
  request<{ data: PortalRequest[] }>(`/portal/requests?limit=${limit}`).then(r => r.data);

/** One file of a request in one language. */
export const downloadPortalResult = (id: number, fileId: number, lang: string) =>
  downloadFrom(`/portal/requests/${id}/download?file=${fileId}&lang=${encodeURIComponent(lang)}`, 'translation');

/** Download all: every finished language of the requests, as one zip. */
export const downloadPortalArchive = (ids: number[]) =>
  downloadFrom(`/portal/requests/archive?ids=${ids.join(',')}`, 'translations.zip');

export const getPortalSettings = () =>
  request<{ data: PortalSettings }>('/portal/settings').then(r => r.data);

export const updatePortalSettings = (settings: PortalSettings) =>
  request<{ data: PortalSettings }>('/portal/settings', { method: 'PUT', body: JSON.stringify(settings) }).then(r => r.data);
