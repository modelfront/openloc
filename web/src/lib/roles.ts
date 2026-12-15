// Shared role helpers for the five-role model.
//
// Roles in the system:
//   - owner            : full super-admin (everything admin can + owner-only
//                        deletes: customer, vendor)
//   - admin            : full operational power, minus owner-only deletes
//   - project_manager  : admin minus delete-project/TM/TB; own tasks only
//   - linguist         : restricted — Tasks + the CAT editor for jobs assigned to
//                        them.
//   - customer         : the translation portal (its own requests and setups,
//                        those requests as projects and tasks, and the CAT
//                        editor on them), personal settings, docs, issues.
// A vendor is its own org (see isVendorOrg), not a role.
//
// Keep these in sync with the backend (internal/auth/roles.go + api.validRoles).

/** Human labels for the roles. Never render a raw role value in the UI. */
export const ROLE_LABELS: Record<string, string> = {
  owner: 'Owner',
  admin: 'Admin',
  project_manager: 'Project manager',
  linguist: 'Linguist',
  customer: 'Customer',
}

/** One line on what a role may do, for the role pickers. */
export const ROLE_DESCRIPTIONS: Record<string, string> = {
  customer: 'Uses the translation portal and corrects their own files in the editor.',
}

/** The roles, most powerful first. */
export const ROLE_ORDER = ['owner', 'admin', 'project_manager', 'linguist', 'customer'] as const

/**
 * The role as the app compares it: the server still stores and lists a
 * customer as 'requester'.
 */
export function normalizeRole<T extends string | undefined | null>(role: T): T | 'customer' {
  return role === 'requester' ? 'customer' : role
}

/** Polished label for a role value; falls back to the raw value if unknown. */
export function roleLabel(role: string | undefined | null): string {
  const r = normalizeRole(role)
  return (r && ROLE_LABELS[r]) || r || ''
}

/** Rank of a role, higher is more powerful; 0 for an unknown role. */
function roleRank(role: string | undefined | null): number {
  const i = ROLE_ORDER.indexOf(normalizeRole(role) as (typeof ROLE_ORDER)[number])
  return i < 0 ? 0 : ROLE_ORDER.length - i
}

/**
 * Whether `actorRole` may turn `targetRole`'s access to the org off or on: an
 * owner or admin, and only for a role strictly below theirs. In a vendor org
 * (no owner) admins act on anyone up to admin. Mirrors the server's
 * checkAccessRank (internal/auth/member_disable.go), which has the final say.
 */
export function mayChangeAccess(actorRole: string | undefined | null, targetRole: string, vendor: boolean): boolean {
  if (!isAdminRole(actorRole)) return false
  const actor = roleRank(actorRole), target = roleRank(targetRole)
  return target > 0 && (vendor ? actor >= target : actor > target)
}

/**
 * Whether `actorRole` may enable a member disabled for `reason`. After the
 * member's own email change: any owner or admin, but only an owner enables an
 * owner (in a vendor org, admins enable anyone up to admin). Otherwise the
 * rank rule of mayChangeAccess. Mirrors the server's checkEnableRank
 * (internal/auth/email_change.go), which has the final say.
 */
export function mayEnable(actorRole: string | undefined | null, targetRole: string, vendor: boolean, reason: string | null | undefined): boolean {
  if (reason !== 'email_changed') return mayChangeAccess(actorRole, targetRole, vendor)
  if (!isAdminRole(actorRole)) return false
  if (vendor) return roleRank(actorRole) >= roleRank(targetRole)
  return targetRole !== 'owner' || actorRole === 'owner'
}

/** owner or admin — the full-access tier (owner-only deletes gated separately). */
export function isAdminRole(role: string | undefined | null): boolean {
  return role === 'owner' || role === 'admin'
}

/**
 * owner, admin, or project_manager — the roles that may manage projects, TMs,
 * terminology, customers, vendors, templates, engines, and QA profiles.
 */
export function isManagerRole(role: string | undefined | null): boolean {
  return role === 'owner' || role === 'admin' || role === 'project_manager'
}

/**
 * The restricted linguist role: sees only the Tasks tab + the CAT editor for
 * jobs assigned to them. Everything else is hidden (nav) and blocked (routes +
 * backend). See internal/auth/roles.go for the server-side enforcement.
 */
export function isLinguistRole(role: string | undefined | null): boolean {
  return role === 'linguist'
}

/**
 * The customer role: the translation portal, their own file requests as
 * projects and tasks, and the CAT editor on them. The server refuses every
 * other route; the app renders the portal's own shell (PortalRoutes).
 */
export function isCustomerRole(role: string | undefined | null): boolean {
  return normalizeRole(role) === 'customer'
}

/**
 * A vendor org: its own org, linked to one client org. Its admins manage
 * members, its project managers see Projects and Tasks, its linguists see
 * Tasks only; nobody creates projects or resources. The server enforces the
 * same limits; this only shapes the UI.
 */
export function isVendorOrg(me: { tenant_kind?: string } | undefined | null): boolean {
  return me?.tenant_kind === 'vendor'
}

/**
 * Whether the assistant runs for this member: never for a customer, and not
 * in a vendor org whose client switched its assistant off.
 */
export function assistantAllowed(me: { role?: string; tenant_kind?: string; vendor_ai_access?: { assistant: boolean } } | undefined | null): boolean {
  if (isCustomerRole(me?.role)) return false
  return !isVendorOrg(me) || me?.vendor_ai_access?.assistant !== false
}

/**
 * Whether files of the client's jobs stay in the app: a vendor org whose
 * client keeps its work online only gets no download and no XLIFF import.
 * The server refuses them either way.
 */
export function downloadsAllowed(me: { tenant_kind?: string; vendor_online_only?: boolean } | undefined | null): boolean {
  return !isVendorOrg(me) || me?.vendor_online_only !== true
}

/**
 * Whether what this member writes in a comment may reach the client: always
 * outside a vendor org; in one, its admins and project managers, and its
 * linguists when the client allows them. The server enforces the same rule.
 */
export function commentsReachClient(me: { role?: string; tenant_kind?: string; vendor_linguist_comments?: boolean } | undefined | null): boolean {
  return !isVendorOrg(me) || isManagerRole(me?.role) || me?.vendor_linguist_comments === true
}

/**
 * The role the CAT editor works with. A vendor org's member works their
 * client's job as a linguist of the client, whatever their role in the
 * vendor org, so the editor shows them a linguist's controls.
 */
export function editorRole(me: { role?: string; tenant_kind?: string } | undefined | null): string | undefined {
  return isVendorOrg(me) ? 'linguist' : me?.role
}

/** The roles a member can be given. A vendor org has no owner and no portal. */
export function memberRoles(vendorOrg: boolean): string[] {
  return ROLE_ORDER.filter(r => !vendorOrg || (r !== 'owner' && r !== 'customer'))
}

/**
 * The roles Add member offers. In a vendor org an admin is made by
 * promoting a member, so invites bring project managers and linguists.
 */
export function inviteRoles(vendorOrg: boolean): [string, ...string[]] {
  return vendorOrg ? ['project_manager', 'linguist'] : ['admin', 'project_manager', 'linguist', 'customer']
}

/** Why an owner/admin-only control is disabled for a project manager. */
export const ADMIN_ONLY_REASON = 'Only an owner or admin can do this.'

/**
 * Roles that neither translate nor run projects: owner and admin alone, in a
 * client org. Such a member takes no tasks, so the People lists show no
 * languages, steps or domains for them. A vendor org's admins take its tasks,
 * so there every member keeps them.
 */
export function isAdminOnly(roles: readonly string[], vendorOrg = false): boolean {
  return !vendorOrg && roles.length > 0 && roles.every(isAdminRole)
}

/** The roles a team member can be given as their main role: never customer. */
export function teamRoles(vendorOrg: boolean): string[] {
  return memberRoles(vendorOrg).filter(r => !isCustomerRole(r))
}
