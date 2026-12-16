import { request } from './request'
import type { Extension, ExtensionCapability, ExtensionTier } from './ai'

/** A server's or an organization's numbers. A missing number is 0. */
export interface AppStoreUsage {
  words_exact?: number
  words_fuzzy?: number
  words_repetitions?: number
  words_no_match?: number
  new_human_words?: number
  processed_words?: number
  mt_words?: number
  ai_words?: number
  users?: number
  email_domains?: number
  memories?: number
  memory_entries?: number
  projects?: number
  files?: number
  storage_bytes?: number
}

export interface AppStoreReportOrganization {
  /** The organization id as text. */
  id: string
  name: string
  last_day?: AppStoreUsage
  total?: AppStoreUsage
  /** Only while the server counts feature use: successful calls per feature on the usage day. */
  feature_uses?: Record<string, number>
  /** Only while the server counts feature use: people with a counted call on the usage day. */
  active_users?: number
  /** Only while the server counts feature use: the UTC days of the first steps taken. */
  first_steps?: AppStoreFirstSteps
  /** Only while the server counts feature use: step counts on the usage day; absent when all are 0. */
  steps_last_day?: AppStoreStepCounts
  /** Only while the server counts feature use: step counts in total; absent when all are 0. */
  steps_total?: AppStoreStepCounts
}

/** Counted from the day the server started recording them; a key or invite removed after the day it was recorded still counts. A missing count is 0. */
export interface AppStoreStepCounts {
  /** Segments a person confirmed for the first time. */
  confirmed_segments?: number
  /** Keys of a language model provider. */
  ai_keys?: number
  invites?: number
}

/** UTC days, "YYYY-MM-DD"; a step not taken yet is left out. */
export interface AppStoreFirstSteps {
  project?: string
  file?: string
  confirmed_segment?: string
  ai_key?: string
  invite?: string
}

/** What this server sends the Store once a day — nothing more. */
export interface AppStoreReport {
  company: string
  admin_email: string
  version: string
  extensions: { id: string; version: string; tier: string }[]
  /** The UTC day `last_day` counts, "YYYY-MM-DD". */
  usage_day: string
  last_day: AppStoreUsage
  total: AppStoreUsage
  organization_count?: number
  /** The first organizations only; `organization_count` is the real count. */
  organizations?: AppStoreReportOrganization[]
}

/** The store may add plans: an unknown one is shown as its text. */
export type AppStorePlan = string

export interface AppStoreStatus {
  connected: boolean
  /** The credentials come from the deployment: a server OpenLoc hosts. */
  managed: boolean
  store_url: string
  plan?: AppStorePlan
  company?: string
  admin_email?: string
  connected_at?: string
  key_expires_at?: string
  last_report_at?: string
  /** The store's refusal of the last report (revoked, unknown). */
  last_error?: string
  /**
   * trial, active, expired, revoked, key_ran_out, unknown_instance (the store
   * no longer knows this server; `connected` is false), or another state the
   * store names; absent when not connected.
   */
  state?: string
  /** The store's own words on the state, for the admin. */
  reason?: string
  since?: string
  license_ends_at?: string
  access_ends_at?: string
  /** One sentence that says the state, always present. */
  line: string
  /** The license notice, always present. */
  notice: string
  /** The yellow bar must show. */
  warn: boolean
  /** The Store shares this server: it always counts feature use and has no switch. */
  shared: boolean
}

/** The current organization's feature use setting. */
export interface AppStoreFeatureUse {
  /** The server counts the organization's feature use and sends it in the report: shared, or by the organization's switch. */
  send: boolean
  /** The Store shares this server: it always sends feature use and the switch does not show. */
  shared: boolean
}

/** Instance admins: platform admins, or an org owner when none are configured. */
export const getAppStoreStatus = () =>
  request<{ data: AppStoreStatus }>('/platform/app-store').then(r => r.data)

/** Instance admins. The report as it would go now, with the first organizations only. */
export const getAppStoreReport = () =>
  request<{ data: AppStoreReport }>('/platform/app-store/report').then(r => r.data)

/** Owner/admin, for the current organization. */
export const getAppStoreFeatureUse = () =>
  request<{ data: AppStoreFeatureUse }>('/app-store/feature-use').then(r => r.data)

/** Owner/admin, for the current organization, on a server the Store does not share. Off deletes its feature use counted so far. */
export const setAppStoreFeatureUse = (send: boolean) =>
  request<void>('/app-store/feature-use', { method: 'PUT', body: JSON.stringify({ send }) })

/** Where Connect goes: the store page, or `coming_soon` while the store does not answer. */
export type AppStoreConnectStart = { redirect_url?: string; coming_soon?: boolean }

/** Returns the store page to open; the server keeps the hand-off in a cookie. */
export const startAppStoreConnect = () =>
  request<{ data: AppStoreConnectStart }>('/platform/app-store/connect', { method: 'POST' }).then(r => r.data)

/** Sync now: the daily report at once; the answer is the new status. */
export const syncAppStore = () =>
  request<{ data: AppStoreStatus }>('/platform/app-store/sync', { method: 'POST' }).then(r => r.data)

/** The answer to a disconnect. `store_told` is false when the Store could not be told: its connect page then still offers to disconnect the old server. */
export interface AppStoreDisconnect {
  store_told: boolean
}

/** Disconnect: tells the Store, then forgets the credentials here, also when the Store cannot be told. */
export const disconnectAppStore = () =>
  request<{ data: AppStoreDisconnect }>('/platform/app-store', { method: 'DELETE' }).then(r => r.data)

/** Why the store tab lists no apps, or `connected` when it does. */
export type AppStoreCatalogState = 'connected' | 'not_connected' | 'refused' | 'unavailable'

/** One app listed in the Store, with what this organization has of it. */
export interface StoreApp {
  id: string
  name: string
  summary: string
  description: string
  /** The publisher's display name. */
  developer: string
  tier: ExtensionTier
  /** The Store's team also read this version's source code and checked that the package is built from it. */
  source_reviewed?: boolean
  capabilities: ExtensionCapability[]
  /** The store's newest approved version. */
  version: string
  /** The developer's own words, e.g. "Free" or where to buy a license. */
  pricing_note?: string
  homepage?: string
  support_email?: string
  source_url?: string
  updated_at: string
  /** The SDK level the store's version needs; absent means 1. */
  sdk_level?: number
  /** The organization's installed version; absent when not installed. */
  installed_version?: string
  /** Installed, and the store has another version this server can run. */
  update_available: boolean
  /** The store's version needs a higher SDK level than this server has. */
  needs_newer_openloc: boolean
  /** Its public page on the Store, with the full description; absent when this server names no store. */
  store_page_url?: string
}

export interface AppStoreCatalog {
  state: AppStoreCatalogState
  /** Why there are no apps, ready to show; absent when connected. */
  message?: string
  /** The store's developer platform, where an integration is published; absent when this server names no store. */
  developer_url?: string
  /** The Store's public list, every integration; absent when this server names no store. */
  store_url?: string
  /** This server's SDK level. */
  sdk_level: number
  apps: StoreApp[]
}

/** Managers and up. Never an error for a missing or refused connection: `state` says so. */
export const getAppStoreCatalog = () =>
  request<{ data: AppStoreCatalog }>('/app-store/catalog').then(r => r.data)

/**
 * Owner/admin. Installs, or updates to, the store's current version.
 * `acceptStoreTerms` carries the yes the organization's first install needs
 * while the Store Terms are not accepted.
 */
export const installStoreApp = (id: string, acceptStoreTerms?: boolean) =>
  request<{ data: Extension }>(`/app-store/apps/${encodeURIComponent(id)}/install`, {
    method: 'POST',
    ...(acceptStoreTerms ? { body: JSON.stringify({ accept_store_terms: true }) } : {}),
  }).then(r => r.data)

/** One UTC month of an organization's usage. */
export interface OrgUsageMonth {
  /** "YYYY-MM". */
  month: string
  new_human_words: number
  processed_words: number
  /** The storage of the month's newest counted day. */
  storage_bytes: number
}

/** The Usage page: the numbers the daily report sends the Store, per month. */
export interface OrgUsage {
  /** Oldest first; a month with no counted day is left out. */
  months: OrgUsageMonth[]
  /** The newest day counted, "YYYY-MM-DD" in UTC; "" before the first. */
  counted_through: string
  /** The Store's plan of the organization or the server; "" when none. */
  plan: string
  /**
   * The plan's numbers per year; a missing or 0 number is no limit. A full
   * storage refuses a new file. Past the processed words, bulk machine work
   * runs on `today`'s allowance. The new human words are only shown.
   */
  limits?: { period: string; processed_words?: number; new_human_words?: number; storage_bytes?: number; processed_words_per_day_over?: number }
  /** What counts against the limits: the words since period_start, the storage now. Missing when no limit is set. */
  used?: { processed_words: number; new_human_words: number; storage_bytes: number }
  /** The first day of the plan year, "YYYY-MM-DD" in UTC. */
  period_start?: string
  /** Whose use counts: the organization's own, or all organizations of the server together. */
  limits_scope?: 'organization' | 'server'
  /**
   * Set once the plan is past its processed words: the bulk machine words
   * that ran today (UTC) and the words a day that run before the rest waits.
   */
  today?: { used: number; allowed: number }
}

/** Owners and admins. */
export const getOrgUsage = () =>
  request<{ data: OrgUsage }>('/org/usage').then(r => r.data)
