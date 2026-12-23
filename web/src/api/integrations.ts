import { request } from './request';
import type { Extension } from './ai';

// ─── Content connectors ───
//
// A connector is an installed extension with the `cms_connector` capability.
// A connection is one configured use of it: a token, the connector's own
// config, the template and languages projects are made with, and a sync
// schedule. Managers read everything and may start a sync; owners and admins
// create, edit and remove connections.

/** One connection. `available` is false when its connector is not installed. */
export interface Connection {
  id: number;
  ext_id: string;
  name: string;
  has_token: boolean;
  key_last4: string;
  /** A license key is saved; the key itself is write-only. */
  has_license_key: boolean;
  base_url: string;
  config: Record<string, string>;
  template_id: number | null;
  source_language: string;
  target_languages: string[];
  /** 0 = only on request. */
  sync_interval_minutes: number;
  next_sync_at: string | null;
  last_sync_at: string | null;
  last_error: string;
  /** Made with a pasted secret, or by signing in to the content system. */
  auth_kind: 'key' | 'sign_in';
  /** The content system no longer accepts the sign-in: it must be made again. */
  sign_in_lost: boolean;
  available: boolean;
  created_at: string;
  updated_at: string;
}

/** The whole connection on create and update. An empty `token` on update keeps the saved one. */
export interface ConnectionInput {
  ext_id: string;
  name: string;
  token: string;
  /** Only when the connector asks for one. Absent keeps the saved one on update; "" clears it. */
  license_key?: string;
  base_url: string;
  config: Record<string, string>;
  template_id: number;
  source_language: string;
  target_languages: string[];
  /** 0 (only on request) or 15 to 10080 minutes. */
  sync_interval_minutes: number;
}

/** A file the connection took in, at the version last synced. */
export interface ConnectionItem {
  id: number;
  path: string;
  version: string;
  file_id: number | null;
  synced_at: string;
}

export type ConnectionRunKind = 'sync' | 'deliver';
export type ConnectionRunStatus = 'running' | 'succeeded' | 'no_changes' | 'failed';

/** One sync or delivery of a connection. */
export interface ConnectionRun {
  id: number;
  kind: ConnectionRunKind;
  status: ConnectionRunStatus;
  items_seen: number;
  items_changed: number;
  skipped: { path: string; reason: string }[];
  project_id: number | null;
  target_language: string;
  external_url: string;
  error: string;
  started_at: string;
  finished_at: string | null;
}

/** One page of a cursor-paged connection list. */
export interface ConnectionPage<T> {
  data: T[];
  cursor: number;
  has_more: boolean;
}

const base = '/integrations/connections';

function pageQuery(cursor: number, limit: number): string {
  const qs = new URLSearchParams({ limit: String(limit) });
  if (cursor) qs.set('cursor', String(cursor));
  return qs.toString();
}

/** An installed connector, as the connection form needs it. */
export interface Connector extends Extension {
  /** A key connection must set the address. */
  needs_base_url?: boolean;
  /** Absent when this server offers no sign-in for the connector. */
  sign_in?: ConnectorSignIn;
}

export interface ConnectorSignIn {
  /** Where to sign in, such as production or sandbox. */
  logins: { label: string; url: string }[];
  /** The config field only a key connection fills in; "" for none. */
  key_field: string;
}

/** A new connection (`login` and `draft`), or a saved one to sign in again. */
export type SignInStart =
  | { ext_id: string; login: string; draft: ConnectionInput }
  | { connection_id: number };

/** Returns the content system's sign-in address for the browser. */
export const startSignIn = (input: SignInStart) =>
  request<{ data: { url: string } }>('/integrations/sign-in', { method: 'POST', body: JSON.stringify(input) }).then(r => r.data);

/** Makes the connection from what the content system sent back. */
export const finishSignIn = (input: { state: string; code: string }) =>
  request<{ data: Connection }>('/integrations/sign-in/finish', { method: 'POST', body: JSON.stringify(input) }).then(r => r.data);

/** Installed connectors, with the config each connection fills in. */
export const listConnectors = () =>
  request<{ data: Connector[] }>('/integrations/connectors').then(r => r.data);

export const listConnections = () =>
  request<{ data: Connection[] }>(base).then(r => r.data);

export const getConnection = (id: number) =>
  request<{ data: Connection }>(`${base}/${id}`).then(r => r.data);

/** Rejects with a field error (`error.field`) when an input is wrong. */
export const createConnection = (input: ConnectionInput) =>
  request<{ data: Connection }>(base, { method: 'POST', body: JSON.stringify(input) }).then(r => r.data);

export const updateConnection = (id: number, input: ConnectionInput) =>
  request<{ data: Connection }>(`${base}/${id}`, { method: 'PATCH', body: JSON.stringify(input) }).then(r => r.data);

export const deleteConnection = (id: number) =>
  request<void>(`${base}/${id}`, { method: 'DELETE' });

/**
 * Queues a sync. `all` takes in every file again, also the ones taken in
 * before. Rejects with 409 while one is running.
 */
export const syncConnection = (id: number, { all }: { all: boolean }) =>
  request<{ data: { status: 'queued' } }>(`${base}/${id}/sync`, { method: 'POST', body: JSON.stringify({ all }) }).then(r => r.data);

export const listConnectionItems = (id: number, cursor: number, limit: number) =>
  request<ConnectionPage<ConnectionItem>>(`${base}/${id}/items?${pageQuery(cursor, limit)}`);

/** Newest first. */
export const listConnectionRuns = (id: number, cursor: number, limit: number) =>
  request<ConnectionPage<ConnectionRun>>(`${base}/${id}/runs?${pageQuery(cursor, limit)}`);
