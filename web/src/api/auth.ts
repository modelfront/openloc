import type { AssigneeLimits } from './assign-limits';
import type { LanguagePair } from './userpairs'
import { ApiError, request, setToken, BASE } from './request';
import type { PasswordSignInResult, SignInRequirement } from './two-step';
import { tickOf, type Paper } from './storeTerms';
import type { JoinRequest } from '../types/joinrequest';
export type { JoinRequest } from '../types/joinrequest';

// tenants.kind. A vendor org belongs to one client org.
export type TenantKind = 'customer' | 'demo' | 'vendor';

// An org the current identity can enter. Shape mirrors the backend's
// ListMembershipsWithTenant rows. client_org_name names a vendor org's client.
export interface Org {
  tenant_id: number;
  tenant_name: string;
  tenant_slug: string;
  role: string;
  tenant_kind: TenantKind;
  client_org_name: string | null;
  /** Set when the org disabled this membership; disabled_reason says why. */
  disabled_at: string | null;
  disabled_reason: MemberDisabledReason | null;
}

// Result of authenticating (dev-login) OR selecting an org — anything that may
// mint a token. `needs_org_selection` true means no org token was issued yet;
// the client must route to the org picker.
export interface AuthResult {
  token: string;
  needs_org_selection?: boolean;
  orgs?: Org[];
  user: { id: number; email: string; name: string; tenant_id?: number; role?: string };
}

export function saveLoginResult(result: { token: string }) {
  setToken(result.token);
}

// Auth config (which auth methods are available)
export interface AuthConfig {
  google_enabled: boolean;
  microsoft_enabled?: boolean;
  dev_login_enabled: boolean;
  // Email+password login. Always true today; kept as a flag so the
  // login form stays server-driven like the SSO buttons.
  password_enabled?: boolean;
  /** Sign-up with a work email, a password and an emailed code: a server we
   *  host and share, with an email sender. */
  password_signup_enabled?: boolean;
  /** On a server we host and share: the papers that creating an
   *  organization ticks, for the whole organization; empty elsewhere. */
  papers?: Paper[];
  /** No organization exists yet: the visitor sets up the server on /setup. */
  setup_needed?: boolean;
  /** The Store Terms, the paper the tick of a new organization shows where `papers` is empty; its name links to the Store's page. */
  store_terms?: Paper;
  /** While setup is needed: what the setup page needs to offer Google and Microsoft. */
  setup_providers?: SetupProviders;
  /** The region code of this hosted instance ("eu"); empty on any other server. */
  hosting_region?: string;
  /** The other hosted instances, to switch to. */
  hosting_instances?: HostingInstance[];
  /** This address is the Portal's own host: only the Portal is shown here. */
  portal_host?: boolean;
  /** The origin of the Portal's own host, on both hosts; absent on a server with one. */
  portal_url?: string;
}

/** A server we host in another region. */
export interface HostingInstance { region: string; url: string }

export type SetupProvider = 'google' | 'microsoft';

/** A provider's keys as the setup page sees them: the secret never leaves the server. */
export interface SetupProviderKeys {
  /** The keys came from the server's environment and cannot be changed here. */
  preset: boolean;
  redirect_url: string;
  /** The saved client ID, or "". */
  client_id: string;
  secret_saved: boolean;
}

export interface SetupProviders {
  /** Why the server cannot save provider keys; "" when it can. */
  save_problem: '' | 'no_env_file' | 'not_writable';
  google: SetupProviderKeys;
  microsoft: SetupProviderKeys;
  /** A provider setup this browser started and has not finished. */
  pending?: { org_name: string; provider: SetupProvider };
}

/** What an auth call throws: the server's message, plus its error code and HTTP status. */
export type AuthRequestError = Error & { code?: string; status?: number };

// Shared unauthenticated POST for the password-auth endpoints: the
// caller has no token yet, so this goes through fetch (not request()) exactly
// like devLogin, and returns the same AuthResult the SPA already handles.
export const authPost = <T = AuthResult>(path: string, body: unknown) =>
  fetch(`${BASE}${path}`, {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  }).then(async res => {
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: { message: res.statusText } }));
      const e: AuthRequestError = new Error(err.error?.message || res.statusText);
      e.code = err.error?.code;
      e.status = res.status;
      throw e;
    }
    return res.json() as Promise<T>;
  });

// Email+password login. All failures surface the same message — the
// backend deliberately doesn't reveal whether the account exists.
export const passwordLogin = (email: string, password: string) =>
  authPost<PasswordSignInResult>('/auth/login', { email, password });

// What the accept page needs to render an invite. 404 = the link is
// invalid/expired/revoked (indistinguishable by design).
export interface InviteLookup {
  email: string;
  org_name: string;
  role: string;
  kind: InviteKind;
  // Present on a vendor-org invite: the org that accepting creates.
  vendor_org_name?: string;
  user_exists: boolean;
  has_password: boolean;
}

export const lookupInvite = (token: string) =>
  fetch(`${BASE}/invites/lookup/${token}`).then(async res => {
    if (!res.ok) throw new Error('invalid_invite');
    const body = await res.json();
    return body.data as InviteLookup;
  });

// Create a NEW password account from an invite. 409 account_exists
// means the email already has an account — sign in normally instead (any
// sign-in materializes the invite).
export const acceptInvite = (token: string, password: string, name: string) =>
  authPost<PasswordSignInResult>('/auth/accept-invite', { token, password, name });

// Start a sign-up: the server emails a code to the address and answers the
// token that only this browser holds, which the verify step needs. Resolves
// the same whether or not the address has an account.
export const requestSignupCode = (email: string, password: string, name: string) =>
  authPost<{ ok: boolean; signup_token: string }>('/auth/signup', { email, password, name });

// Finish a sign-up with the emailed code: creates the account and signs in.
export const verifySignupCode = (email: string, code: string, signupToken: string) =>
  authPost<PasswordSignInResult>('/auth/signup/verify', { email, code, signup_token: signupToken });

// Request a password-reset link. Always resolves — the backend never reveals
// whether the account exists.
export const forgotPassword = (email: string) =>
  authPost<{ ok: boolean }>('/auth/forgot-password', { email });

// Redeem a reset link: sets the password and logs in.
export const resetPassword = (token: string, password: string) =>
  authPost<PasswordSignInResult>('/auth/reset-password', { token, password });

// First-run setup of a server with no organization: creates the first
// organization and its owner, and signs the owner in.
export const setUpFirstOrg = (body: { org_name: string; name: string; email: string; password: string; accept_store_terms: boolean }) =>
  authPost<PasswordSignInResult>('/auth/setup', body);

// First-run setup with Google or Microsoft: saves the keys and answers where
// to go to sign in with the provider.
export const setUpWithProvider = (body: { org_name: string; provider: SetupProvider; client_id: string; client_secret: string; accept_store_terms: boolean }) =>
  authPost<{ redirect: string }>('/auth/setup/provider', body);

export const getAuthConfig = () =>
  fetch(`${BASE}/auth/config`).then(async res => {
    if (!res.ok) throw new ApiError(res.status, 'Failed to load auth config');
    return res.json() as Promise<AuthConfig>;
  });

// Dev-only login. With no argument, logs in as the default seed identity
// (the seed owner). Pass an email to log in as any identity (created on
// the fly if it doesn't exist) — handy for exercising multi-org / signup flows
// locally. `as: 'vendor'` logs in as the seed vendor org's admin. The backend
// 404s this in production.
export const devLogin = (who?: { email?: string; as?: 'vendor' }) =>
  fetch(`${BASE}/auth/dev-login`, {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(who?.as ? { identity: who.as } : who?.email ? { email: who.email } : {}),
  }).then(async res => {
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: { message: res.statusText } }));
      throw new Error(err.error?.message || res.statusText);
    }
    return res.json() as Promise<AuthResult>;
  });

// List the orgs the current identity can enter (the workspace picker).
export const listOrgs = () =>
  request<{ data: Org[] }>('/auth/orgs').then(r => r.data);

export interface SelectOrgResponse {
  token: string;
  user: { id: number; email: string; name: string; tenant_id: number; role: string };
  tenant: { id: number; name: string; slug: string };
}

// Enter an org: exchanges the identity token for a tenant-scoped token.
export const selectOrg = (tenantId: number) =>
  request<SelectOrgResponse>(`/auth/orgs/${tenantId}/select`, { method: 'POST' })
    .then(r => { setToken(r.token); return r; });

// Accept an invite as the person signed in now and enter its org. 409
// email_mismatch: the invite is for another address; 404: the link is used,
// expired or revoked.
export const joinInvite = (token: string) =>
  request<SelectOrgResponse>(`/auth/invites/${encodeURIComponent(token)}/join`, { method: 'POST' })
    .then(r => { setToken(r.token); return r; });

// Join the translation portal of the org of the person's email domain and
// enter it, or enter the org they already have. needs_org_selection: they
// have several to pick from. 409 portal_off, org_inactive, free_email_domain
// or no_org: there is no way in. Calling it again only enters.
export const joinPortal = () =>
  request<SelectOrgResponse | { needs_org_selection: true }>('/auth/portal/join', { method: 'POST' })
    .then(r => { if ('token' in r) setToken(r.token); return r; });

// Enter the test organization of an org, made on first use.
export const selectTestOrg = (tenantId: number) =>
  request<SelectOrgResponse>(`/auth/orgs/${tenantId}/test/select`, { method: 'POST' })
    .then(r => { setToken(r.token); return r; });

export interface UserProfile {
  id: number;
  email: string;
  name: string;
  needs_org_selection: boolean;
  // Only with no org selected: the person's email domain already has an org,
  // so they can't create one. domain_pending: that org waits for approval;
  // domain_trial_waiting: for its owner to start the trial;
  // domain_inactive: it is turned off.
  signup_blocked?: 'domain_taken' | 'domain_pending' | 'domain_trial_waiting' | 'domain_inactive';
  // With signup_blocked: when the person asked to join that org, if they did.
  join_requested_at?: string;
  // The same for a request to use that org's translation portal.
  portal_requested_at?: string;
  // True for platform operators (PLATFORM_ADMIN_EMAILS) — unlocks the
  // pending-signup approvals surface.
  is_platform_admin?: boolean;
  // May manage this server's Store connection: a platform admin, or an
  // org owner when the server has no platform admins.
  is_instance_admin?: boolean;
  // Present only once an org is selected (tenant-scoped token).
  tenant_id?: number;
  tenant_name?: string;
  tenant_slug?: string;
  tenant_kind?: TenantKind;
  // Present in a test organization: the id of its organization, whose name
  // tenant_name is.
  test_of?: number;
  // Present in a test organization: a Store plan counts its organization's
  // usage. False on a server that needs no license.
  usage_counted?: boolean;
  // Present in a vendor org: its client org's name, the AI channels that
  // client allows it, whether the client keeps its work online only, and
  // whether the client lets its linguists write comments the client reads.
  client_org_name?: string;
  vendor_ai_access?: VendorAIAccess;
  vendor_online_only?: boolean;
  vendor_linguist_comments?: boolean;
  role?: string;
  // True when the selected org is not approved, or is a vendor org whose
  // client org is not approved ('client_inactive') or turned it off
  // ('vendor_disabled'). The SPA routes to the blocked screen instead of the
  // app. tenant_status tailors the copy.
  org_pending?: boolean;
  tenant_status?: OrgStatus | 'client_inactive' | 'vendor_disabled';
  // True with org_pending when the new org waits for its owner or admin to
  // start the trial (a server we host and share).
  trial_waiting?: boolean;
  // True when a vendor org disabled this membership, for disuse or by hand;
  // the SPA shows the blocked screen until an admin enables it.
  membership_disabled?: boolean;
  // True when a platform operator is "logged in as" this org. The SPA
  // hides the operator surface and shows an impersonation banner.
  impersonating?: boolean;
  // True when the operator is logged in as one member: the profile is then
  // that member's, with their role.
  impersonating_user?: boolean;
  // True inside the shared, read-only demo organization.
  // The profile is then the demo guide's; demo_return_org_name is the org
  // that leaving the demo returns to.
  demo?: boolean;
  demo_return_org_name?: string;
  // Whether this person has two-step sign-in on.
  two_step_enabled?: boolean;
  // The org's sign-in rules refuse this session: what it lacks. The SPA
  // shows the sign-in-required screen.
  sign_in_required?: SignInRequirement;
  // On a server we host and share: the Store's trial of the org (a vendor
  // org's client's). Missing on any other server.
  shared_access?: SharedAccess;
}

/** On a server we host and share, the Store's state of an org. */
export interface SharedAccess {
  /** trial, active, expired, revoked; trial_refused: the company had its trial, the org waits for approval. */
  state: string;
  /** The Store's text for the org's people (why a trial was refused). */
  reason?: string;
  access_ends_at?: string;
  /** Of a running trial, counted by the server: this computer's clock may be wrong. */
  days_left?: number;
  /** The whole length of a running trial: the Store can make one longer. */
  trial_days?: number;
  /** The trial ended with nothing bought: the org's data goes then. */
  delete_at?: string;
}

export const getMe = () =>
  request<{ data: UserProfile }>('/auth/me').then(r => r.data);

// Self-serve org signup: create an org from the caller's email
// domain and become its owner. The org then waits for its owner to start the
// trial (trial_waiting), or for operator approval. Stores the returned
// tenant token. On failure the ApiError body carries a `code` the caller can
// branch on ("free_email", "domain_taken").
export interface CreateOrgResponse {
  token: string;
  status: string;
  trial_waiting: boolean;
  tenant: { id: number; name: string; slug: string; domain: string };
}

/** Owner/admin of a new org: starts its trial. A refused one leaves the org waiting for approval; /me then says why. */
export const startSignupTrial = () =>
  request<{ data: { status: OrgStatus; trial_refused: string } }>('/auth/start-trial', { method: 'POST' }).then(r => r.data);

/**
 * The creator's tick: on a server we host and share, `papers`, the list they
 * ticked, sent back with each version; anywhere else `acceptStoreTerms`.
 */
export const createOrg = (name?: string, tick: { papers?: Paper[]; acceptStoreTerms?: boolean } = {}) =>
  request<CreateOrgResponse>('/auth/orgs', {
    method: 'POST',
    body: JSON.stringify({
      ...(name ? { name } : {}),
      ...(tick.papers?.length ? { accept_papers: tickOf(tick.papers) } : {}),
      ...(tick.acceptStoreTerms ? { accept_store_terms: true } : {}),
    }),
  }).then(r => { setToken(r.token); return r; });

// Platform operator surface: every org with its lifecycle status.
export type OrgStatus = 'pending' | 'approved' | 'rejected' | 'suspended';

export interface PlatformOrg {
  tenant_id: number;
  name: string;
  slug: string;
  domain: string | null;
  status: OrgStatus;
  // A pending org whose owner has not started its trial yet.
  trial_waiting: boolean;
  kind: TenantKind;
  created_at: string;
  owner_email: string | null;
  owner_name: string | null;
  // A vendor org's client; null for any other kind.
  client_org_name: string | null;
  // True when the current operator is a member of this org — the UI hides the
  // Open/Disable actions for it (you can't disable or impersonate your own org).
  is_self: boolean;
}

export const listPlatformOrgs = () =>
  request<{ data: PlatformOrg[] }>('/platform/orgs').then(r => r.data);

// Set an org's status: approve/re-enable ('approved'), decline ('rejected'),
// or disable ('suspended'). 'pending' is not settable.
export const setOrgStatus = (tenantId: number, status: Exclude<OrgStatus, 'pending'>) =>
  request<{ data: { tenant_id: number; status: OrgStatus } }>(`/platform/orgs/${tenantId}/status`, {
    method: 'POST',
    body: JSON.stringify({ status }),
  }).then(r => r.data);

// Delete a disabled or rejected customer org, with its test and vendor orgs
// and the accounts of their people who belong to no other org. The server
// answers 202, with how many people go, and deletes the data in the
// background.
export const deletePlatformOrg = (tenantId: number) =>
  request<{ data: { tenant_id: number; status: 'deleting'; people: number } }>(
    `/platform/orgs/${tenantId}`, { method: 'DELETE' },
  ).then(r => r.data);

// The owner deletes their own org, with its test and vendor orgs. The server
// answers 202: the org is closed for every member at once and its data is
// deleted in the background.
export const deleteCurrentOrg = () =>
  request<void>('/tenants/current', { method: 'DELETE' });

/** The warning before an org is deleted, by its owner or by an operator. */
export const deleteOrgWarning = (org: string) =>
  `${org} and everything in it is deleted: projects, files, translation memories, term bases and people's access. Its test organization and its vendor organizations are deleted with it. People who belong to no other organization lose their accounts too. You cannot undo this.`;

// Operator impersonation: enter an org as its owner to inspect/support
// it. Swaps the current token for a tenant-scoped one on the target org.
// Approved orgs only. Return to your own org via the org switcher.
export const loginAsOrg = (tenantId: number) =>
  request<{ token: string; tenant: { id: number; name: string; slug: string } }>(`/platform/orgs/${tenantId}/login`, {
    method: 'POST',
  }).then(r => { setToken(r.token); return r; });

/** A member of an org, as the platform console lists it. */
export interface PlatformMember {
  id: number;
  email: string;
  name: string;
  role: string;
  disabled: boolean;
  two_step_enabled: boolean;
}

/** An org's members whose name or email matches q: the most powerful role first. Operators only. */
export const listPlatformOrgMembers = (tenantId: number, q: string, limit = 20) => {
  const qs = new URLSearchParams({ limit: String(limit) });
  if (q) qs.set('q', q);
  return request<{ data: PlatformMember[] }>(`/platform/orgs/${tenantId}/members?${qs.toString()}`).then(r => r.data);
};

// Operator impersonation of one member: the session becomes that member's,
// with their role and access, inside that org only. Exit with exitImpersonation.
export const loginAsUser = (tenantId: number, userId: number) =>
  request<{ data: { token: string } }>(`/platform/orgs/${tenantId}/users/${userId}/login`, {
    method: 'POST',
  }).then(r => { setToken(r.data.token); return r.data; });

/** Turns off two-step sign-in of an org's member who lost their codes. Operators only. */
export const platformResetTwoStep = (tenantId: number, userId: number) =>
  request<void>(`/platform/orgs/${tenantId}/users/${userId}/two-step/reset`, { method: 'POST' });

// Ends a "log in as" session (an org or a member): back to the operator's own
// identity, at the org picker.
export const exitImpersonation = () =>
  request<{ data: { token: string } }>('/auth/impersonation/exit', { method: 'POST' })
    .then(r => { setToken(r.data.token); return r.data; });

// The email is not editable: the server refuses any change to it.
export const updateMe = (data: { name: string }) =>
  request<{ data: UserProfile }>('/auth/me', {
    method: 'PATCH',
    body: JSON.stringify(data),
  }).then(r => r.data);

// Dev-only: switch the current user's own role (bypasses admin guards) and
// persist a fresh token carrying the new role. The backend 404s this in
// production. Powers the header RoleSwitcher dev tool.
export const devSetRole = (role: string) =>
  request<{ token: string; role: string }>('/auth/dev-role', {
    method: 'POST',
    body: JSON.stringify({ role }),
  }).then(r => { setToken(r.token); return r; });

// Members
export interface Member {
  id: number;
  email: string;
  name: string;
  role: string;
  created_at: string;
  /** The org turned this member's access off: still named on past work, never offered for new work. */
  disabled?: boolean;
}

export const listMembers = () =>
  request<{ data: Member[] }>('/members').then(r => r.data);

/**
 * Why a membership is disabled: 90 days unused, by an admin, archived by a
 * vendor org's admin, or the member changed their email.
 */
export type MemberDisabledReason = 'inactive' | 'offboarded' | 'archived' | 'email_changed';

/**
 * A vendor org's or a vendor member's status. testing and active take new
 * work; on_hold keeps access and the tasks it has but takes no new ones;
 * disabled and archived end access.
 */
export type VendorStatusValue = 'testing' | 'active' | 'on_hold' | 'disabled' | 'archived';

export interface VendorStatus {
  status: VendorStatusValue;
  /** When an On hold ends and the vendor or member is disabled (ISO time); null: never by itself. */
  on_hold_until: string | null;
  /** A note on the current status. */
  note: string | null;
}

/** A status to set, with an optional note; on_hold_until is for on_hold. */
export interface VendorStatusChange {
  status: VendorStatusValue;
  note?: string | null;
  on_hold_until?: string | null;
}

/** One row of the Members tab: the member and their language pairs. */
export interface MemberPageItem extends Member {
  language_pairs: LanguagePair[];
  /** The steps and domains the member may take; empty lists mean any. */
  limits: AssigneeLimits;
  /** Set while the membership is disabled. */
  disabled_at: string | null;
  disabled_reason: MemberDisabledReason | null;
  /** The address the org knew, while disabled for an email change. */
  previous_email: string | null;
  two_step_enabled: boolean;
  /** `role` first, then the extra roles (only linguist, next to a manager role). */
  roles: string[];
  /** A customer's own portal right: workflows with a human step too (true) or
   * without one only (false); null follows the org's domain setting. */
  portal_human: boolean | null;
  /** How they joined: by an invitation or through the org's email domain; null when nobody recorded it. */
  joined_via: 'invite' | 'domain' | null;
  /** The member's status, which only a vendor org sets. */
  status: VendorStatus;
}

/** One active member of the org, as the People lists show them. Owner/admin. */
export const getMember = (userId: number) =>
  request<{ data: MemberPageItem }>(`/members/${userId}`).then(r => r.data);

/** A customer's own portal right; null follows the org's domain setting. Owner/admin. */
export const setMemberPortalRights = (userId: number, human: boolean | null) =>
  request<{ data: { portal_human: boolean | null } }>(`/members/${userId}/portal-rights`, {
    method: 'PUT',
    body: JSON.stringify({ human }),
  }).then(r => r.data);

export interface MembersPage {
  data: MemberPageItem[];
  cursor: number;
  has_more: boolean;
  /** Every member that matches the filters; left out on a page past the end. */
  total?: number;
}

/** The People lists: the team, the customers, the vendors. */
export type PeopleGroup = 'team' | 'customer' | 'vendor';

/** The Members tab's filters, as they sit in the page URL. */
export interface MemberFilters {
  q?: string;
  role?: string;
  source?: string;
  target?: string;
  /** One People list: the team or the customers. */
  group?: Exclude<PeopleGroup, 'vendor'>;
  /** Only the customers who joined this way. */
  joined_via?: 'invite' | 'domain';
}

/** The values a list's filters offer: only those with a hit, given the other filters. */
export interface ListFacets {
  roles?: string[];
  sources: string[];
  targets: string[];
}

export function filterQuery(filters: object): string {
  const qs = new URLSearchParams();
  for (const [key, value] of Object.entries(filters)) {
    if (typeof value === 'string' && value) qs.set(key, value);
  }
  return qs.toString();
}

/** The Members filters' values, given the other filters. Owner/admin. */
export const getMemberFacets = (filters: MemberFilters) =>
  request<{ data: ListFacets }>(`/members/facets?${filterQuery(filters)}`).then(r => r.data);

/** One page of the Members tab: the most powerful role first, then name. Owner/admin. */
export const listMembersPage = (filters: MemberFilters, cursor = 0, limit = 50) => {
  const qs = new URLSearchParams({ cursor: String(cursor), limit: String(limit) });
  for (const key of ['q', 'role', 'source', 'target', 'group', 'joined_via'] as const) {
    const value = filters[key];
    if (value) qs.set(key, value);
  }
  return request<MembersPage>(`/members/page?${qs.toString()}`);
};

/** Enables a member this org disabled, for disuse or by hand. Vendor org admins. */
export const enableMember = (userId: number) =>
  request<{ status: string }>(`/members/${userId}/enable`, { method: 'POST' });

/**
 * Turns a member's access off without removing them (offboarding): their open
 * tasks go back to the queue. Vendor org admins.
 */
export const disableMember = (userId: number) =>
  request<{ data: { returned_tasks: number } }>(`/members/${userId}/disable`, { method: 'POST' }).then(r => r.data);

/**
 * Turns off two-step sign-in of a member who lost their codes: one whose role
 * is below yours and who is in no other organization. Owner/admin.
 */
export const resetMemberTwoStep = (userId: number) =>
  request<void>(`/members/${userId}/two-step/reset`, { method: 'POST' });

/**
 * Sets the status of a member of this vendor org: Disabled and Archived turn
 * their access off and send their open tasks back to the queue. Vendor org
 * admins.
 */
export const setMemberStatus = (userId: number, change: VendorStatusChange) =>
  request<{ data: { returned_tasks: number } }>(`/members/${userId}/status`, { method: 'PUT', body: JSON.stringify(change) }).then(r => r.data);

/** Every role the member holds: the highest is the main one; linguist may go next to a manager role. */
export const updateMemberRoles = (userId: number, roles: string[]) =>
  request<{ status: string; role: string; roles: string[] }>(`/members/${userId}/role`, {
    method: 'PUT',
    body: JSON.stringify({ roles }),
  });

// invites.kind: a vendor-org invite creates a vendor org whose admin is the
// invitee.
export type InviteKind = 'member' | 'vendor_org';

// Invites. The token never reaches the browser: only the invite email carries
// it, so a lost link is fixed with resendInvite.
export interface Invite {
  id: number;
  tenant_id: number;
  email: string;
  role: string;
  kind: InviteKind;
  vendor_org_name?: string;
  invited_by: number;
  invited_by_name?: string;
  accepted_at: string | null;
  expires_at: string;
  created_at: string;
}

/**
 * The invites the caller may handle; `status: 'pending'` keeps only those not
 * accepted yet, `group` one People list.
 */
export const listInvites = (opts: { status?: 'pending'; group?: PeopleGroup } = {}) => {
  const qs = new URLSearchParams();
  if (opts.status) qs.set('status', opts.status);
  if (opts.group) qs.set('group', opts.group);
  const query = qs.toString();
  return request<{ data: Invite[] }>(query ? `/invites?${query}` : '/invites').then(r => r.data);
};

export interface InvitesPage {
  data: Invite[];
  cursor: number;
  has_more: boolean;
  /** Every match; left out on a page past the end. */
  total?: number;
}

/** One page of the accepted invites the caller may handle, newest first; q matches the email or vendor name. */
export const listAcceptedInvites = (q: string, cursor = 0, limit = 10, group?: PeopleGroup) => {
  const qs = new URLSearchParams({ cursor: String(cursor), limit: String(limit) });
  if (q) qs.set('q', q);
  if (group) qs.set('group', group);
  return request<InvitesPage>(`/invites/accepted?${qs.toString()}`);
};

/**
 * What a client lets one of its vendor orgs do with AI channels: use the MCP
 * server, use the in-app assistant, and change the client's jobs through
 * either (off: they only read them). The CAT editor is never limited.
 */
export interface VendorAIAccess {
  mcp: boolean;
  assistant: boolean;
  edits: boolean;
}

/** A customer of the organization asked for a team role is moved, not invited. */
export interface MovedToTeam {
  moved: true
  user_id: number
  role: string
}

// A vendorOrgName makes it a vendor-org invite: accepting it creates that
// vendor org, with the invitee as its admin.
export const createInvite = (email: string, role: string, vendorOrgName?: string) =>
  request<{ data: Invite | MovedToTeam }>('/invites', {
    method: 'POST',
    body: JSON.stringify(vendorOrgName ? { email, role, vendor_org_name: vendorOrgName } : { email, role }),
  }).then(r => r.data);

export const deleteInvite = (id: number) =>
  request<void>(`/invites/${id}`, { method: 'DELETE' });

// The hosted server in another region where the person's email domain has its
// org; null when it is here or nowhere.
export const getOtherRegion = () =>
  request<{ data: { instance: HostingInstance | null } }>('/auth/other-region').then(r => r.data.instance);

// A person with no org asks the owners and admins of their email domain's
// org to invite them.
export const requestToJoin = () =>
  request<void>('/auth/join-request', { method: 'POST' });

// A person whose org's portal is off asks its owners and admins for access.
export const requestPortalAccess = () =>
  request<void>('/auth/portal/request', { method: 'POST' });

export interface JoinRequestsPage {
  data: JoinRequest[];
  cursor: number;
  has_more: boolean;
  /** Every match; left out on a page past the end. */
  total?: number;
}

// One page of the Team list's open join requests, newest first; q matches the
// email or the name (owner/admin).
export const listJoinRequests = (q: string, cursor = 0, limit = 10) => {
  const qs = new URLSearchParams({ cursor: String(cursor), limit: String(limit) });
  if (q) qs.set('q', q);
  return request<JoinRequestsPage>(`/join-requests?${qs.toString()}`);
};

// Dismisses one join request; the person is not told.
export const dismissJoinRequest = (id: number) =>
  request<void>(`/join-requests/${id}`, { method: 'DELETE' });

// Emails the invite again with a new link; the old link stops working.
export const resendInvite = (id: number) =>
  request<{ data: Invite }>(`/invites/${id}/resend`, { method: 'POST' }).then(r => r.data);

// Platform org provisioning: create an approved org and invite its
// owner in one step. The response includes the shareable invite link as a
// fallback if the email doesn't land.
export interface PlatformCreateOrgResponse {
  tenant: { id: number; name: string; slug: string; domain: string | null; status: OrgStatus };
  invite: { email: string; role: string; expires_at: string; link: string };
}

export const platformCreateOrg = (data: { name: string; owner_email: string; domain?: string }) =>
  request<PlatformCreateOrgResponse>('/platform/orgs', {
    method: 'POST',
    body: JSON.stringify(data),
  });

// Accepting an invite: sign in with
// Google/Microsoft via the invite link (`/api/auth/{provider}?invite=TOKEN`),
// or — for a brand-new identity — set a password via acceptInvite() above.
// See AcceptInvite.tsx.

// The shared demo organization. Both store the returned
// token; the caller reloads so every query refetches under it.
export const enterDemo = () =>
  request<{ data: { token: string } }>('/auth/demo/enter', { method: 'POST' })
    .then(r => { setToken(r.data.token); return r.data; });

export const leaveDemo = () =>
  request<{ data: { token: string; needs_org_selection: boolean } }>('/auth/demo/leave', { method: 'POST' })
    .then(r => { setToken(r.data.token); return r.data; });
