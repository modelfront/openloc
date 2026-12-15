// The client's side of its vendor organizations: the Vendors list on the
// People page, enabling a vendor's idle admins, the AI switches, and each
// vendor's status. Owner/admin.
import { request } from './request'
import type { AssigneeLimits } from './assign-limits'
import { filterQuery, type ListFacets, type VendorAIAccess, type VendorStatus, type VendorStatusChange, type VendorStatusValue } from './auth'

export interface VendorOrgAdmin {
  user_id: number;
  email: string;
  disabled: boolean;
  /** Disabled by the vendor itself: only the vendor enables them again. */
  offboarded: boolean;
  /** Archived by the vendor: only the vendor enables them again. */
  archived: boolean;
  /** Disabled after their own email change: only the vendor enables them again. */
  email_changed: boolean;
}

// A vendor org this org invited: the People tab's Vendors list. Owner/admin.
export interface VendorOrg {
  id: number;
  name: string;
  created_at: string;
  /** Set while this org has the vendor turned off (Disabled or Archived). */
  disabled_at: string | null;
  /** Its status, which this org sets. */
  status: VendorStatus;
  /** Its admins, by email; disabled: the vendor disabled them. */
  admins: VendorOrgAdmin[];
  /** The pairs its active people cover, each once. */
  language_pairs: { source_lang: string; target_lang: string }[];
  /** What this org lets the vendor do with AI channels. */
  ai_access: VendorAIAccess;
  /** The vendor works this org's tasks in the CAT editor only, with no download. */
  online_only: boolean;
  /** The vendor's linguists may write comments this org reads; off, only its admins and project managers may. */
  linguist_comments: boolean;
  /** The steps and domains this org lets the vendor take; empty lists mean any. */
  limits: AssigneeLimits;
}

export interface VendorOrgsPage {
  data: VendorOrg[];
  cursor: number;
  has_more: boolean;
  /** Every vendor org that matches the filters; left out on a page past the end. */
  total?: number;
}

/**
 * The Vendors list's filters: q is the vendor's name or an admin's email;
 * status is one status or 'all' (without it, every vendor but the archived).
 */
export interface VendorOrgFilters {
  q?: string;
  source?: string;
  target?: string;
  status?: VendorStatusValue | 'all';
}

/** One page of the vendor orgs this org invited, by name. Owner/admin. */
export const listVendorOrgs = (filters: VendorOrgFilters, cursor = 0, limit = 10) => {
  const qs = new URLSearchParams({ cursor: String(cursor), limit: String(limit) });
  for (const key of ['q', 'source', 'target', 'status'] as const) {
    const value = filters[key];
    if (value) qs.set(key, value);
  }
  return request<VendorOrgsPage>(`/vendor-orgs?${qs.toString()}`);
};

/** One vendor org this org invited, as a row of the Vendors list shows it. Owner/admin. */
export const getVendorOrg = (vendorId: number) =>
  request<{ data: VendorOrg }>(`/vendor-orgs/${vendorId}`).then(r => r.data);

/** The Vendors filters' values, given the search and the other side. Owner/admin. */
export const getVendorOrgFacets = (filters: VendorOrgFilters) =>
  request<{ data: ListFacets }>(`/vendor-orgs/facets?${filterQuery(filters)}`).then(r => r.data);

/** Sets what one of this org's vendor orgs may do with AI channels. Owner/admin. */
export const setVendorAIAccess = (vendorId: number, access: VendorAIAccess) =>
  request<{ data: VendorAIAccess }>(`/vendor-orgs/${vendorId}/ai-access`, { method: 'PUT', body: JSON.stringify(access) }).then(r => r.data);

export const setVendorOnlineOnly = (vendorId: number, onlineOnly: boolean) =>
  request<{ data: { online_only: boolean } }>(`/vendor-orgs/${vendorId}/online-only`, { method: 'PUT', body: JSON.stringify({ online_only: onlineOnly }) })
    .then(r => r.data.online_only);

/** Sets whether the linguists of one of this org's vendor orgs may write comments this org reads. Owner/admin. */
export const setVendorLinguistComments = (vendorId: number, allowed: boolean) =>
  request<{ data: { allowed: boolean } }>(`/vendor-orgs/${vendorId}/linguist-comments`, { method: 'PUT', body: JSON.stringify({ allowed }) })
    .then(r => r.data.allowed);

/** Enables an admin one of this org's vendor orgs disabled for disuse. Owner/admin. */
export const enableVendorAdmin = (vendorId: number, userId: number) =>
  request<{ status: string }>(`/vendor-orgs/${vendorId}/admins/${userId}/enable`, { method: 'POST' });

/** What setting a vendor's status did. */
export interface VendorStatusChanged {
  /** Open tasks that came back to this org with nobody on them. */
  returned_tasks: number;
  /** Workflow steps that no longer default to the vendor (Disabled, Archived). */
  cleared_defaults: number;
}

/**
 * Sets the status of one of this org's vendor orgs. Disabled and Archived end
 * its access and bring its open tasks back; On hold keeps its access and
 * tasks but gives it no new work, and with on_hold_until disables it then.
 * Nothing is deleted. Owner/admin.
 */
export const setVendorStatus = (vendorId: number, change: VendorStatusChange) =>
  request<{ data: VendorStatusChanged }>(`/vendor-orgs/${vendorId}/status`, { method: 'PUT', body: JSON.stringify(change) }).then(r => r.data);
