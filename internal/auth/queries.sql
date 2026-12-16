-- name: CreateTenant :one
INSERT INTO tenants (name, slug) VALUES ($1, $2) RETURNING *;

-- name: CreatePendingTenant :one
-- Self-serve org signup: create a tenant awaiting operator approval,
-- with its domain bound up-front (drives domain auto-join once approved).
-- A taken slug returns no row instead of an error, so the caller's
-- transaction stays usable for the next slug candidate.
INSERT INTO tenants (name, slug, domain, status)
VALUES ($1, $2, $3, 'pending')
ON CONFLICT (slug) DO NOTHING
RETURNING *;

-- name: CreateApprovedTenant :one
-- Platform-admin org provisioning: an operator creates the org
-- deliberately, so it starts approved — the pending/approval loop only gates
-- self-serve signups.
-- A taken slug returns no row, as in CreatePendingTenant.
INSERT INTO tenants (name, slug, domain, status)
VALUES ($1, $2, $3, 'approved')
ON CONFLICT (slug) DO NOTHING
RETURNING *;

-- name: CreateVendorTenant :one
-- A vendor organization, created when its admin accepts the client's
-- vendor-org invite. The client is already approved, so the vendor org is
-- too. No domain: domain sign-up and auto-join never reach a vendor org.
-- A taken slug returns no row, as in CreatePendingTenant.
INSERT INTO tenants (name, slug, domain, status, kind, client_tenant_id)
VALUES (@name, @slug, NULL, 'approved', 'vendor', sqlc.arg(client_tenant_id)::bigint)
ON CONFLICT (slug) DO NOTHING
RETURNING *;

-- name: GetTenant :one
SELECT * FROM tenants WHERE id = $1;

-- name: GetTenantForShare :one
-- A tenant row, share-locked until the caller's transaction ends: a vendor
-- org checked before a write cannot be turned off before the write commits.
SELECT * FROM tenants WHERE id = $1 FOR SHARE;

-- name: LockMembershipsForUpdate :many
-- Locks the memberships of @user_ids in one org, in user order, for a change
-- whose rule reads more than one of them (disabling a member: the acting
-- admin must still be an enabled admin), or for a decision that must wait for
-- a disable running at the same time (a reject reopening a member's step).
SELECT user_id, role, disabled_at FROM memberships
WHERE tenant_id = @tenant_id AND user_id = ANY(@user_ids::bigint[])
ORDER BY user_id
FOR UPDATE;

-- name: GetTenantBySlug :one
SELECT * FROM tenants WHERE slug = $1;

-- name: UpdateTenantProfile :one
UPDATE tenants SET name = $2, slug = $3, domain = $4 WHERE id = $1 RETURNING *;

-- name: GetTenantByDomainOpenReg :one
-- Domain auto-join. Only APPROVED orgs absorb same-domain colleagues:
-- a pending/rejected signup must not silently pull in the rest of the domain
-- before an operator has approved it.
SELECT * FROM tenants WHERE domain = $1 AND open_registration = true AND status = 'approved';

-- name: GetTenantByDomain :one
-- Any tenant that already owns a domain, regardless of status. Guards self-serve
-- signup: a second person from an already-claimed domain must be invited /
-- wait for approval rather than create a duplicate org.
SELECT * FROM tenants WHERE domain = $1;

-- name: GetTenantStatus :one
-- The org's status and kind. The per-request gate reads GetTenantGate.
SELECT status, kind FROM tenants WHERE id = $1;

-- name: GetTenantGate :one
-- Per-request tenant gate: the org's own status and kind, plus its client
-- and the client's status for a vendor org (NULL otherwise). A vendor org
-- works only while its client does, and uses AI channels only as the client
-- allows (the ai_* switches, meaningful on a vendor org's row), and
-- downloads only when online_only is off. member_role is the caller's live
-- role in the org (NULL when the caller has no membership), and
-- member_disabled_at is set while the org has that membership disabled.
-- vendor_disabled_at: the client turned the vendor org off.
-- sign_in_requirements: what the org's sign-in rules ask of the caller.
-- read_only: on a server we host and share, the org's trial or license ended
-- or the Store refused it
-- (shared_org_access), also when its access ended before the Store's next
-- answer says so; a vendor org follows its client.
-- A test organization (test_of) has the status and the read_only of its
-- organization.
SELECT COALESCE(r.status, t.status)::text AS status, t.kind, t.client_tenant_id, t.test_of, c.status AS client_status, m.role AS member_role,
       m.disabled_at AS member_disabled_at, t.ai_mcp_allowed, t.ai_assistant_allowed, t.ai_edits_allowed, t.vendor_disabled_at, t.online_only,
       sign_in_requirements(t.id, @user_id::bigint)::text[] AS sign_in_requirements,
       EXISTS (
           SELECT 1 FROM shared_org_access a
           WHERE a.tenant_id = COALESCE(t.client_tenant_id, t.test_of, t.id) AND (a.state IN ('expired', 'revoked', 'trial_refused') OR a.access_ends_at <= now())
       ) AS read_only
FROM tenants t
LEFT JOIN tenants c ON c.id = t.client_tenant_id
LEFT JOIN tenants r ON r.id = t.test_of
LEFT JOIN memberships m ON m.tenant_id = t.id AND m.user_id = @user_id
WHERE t.id = @tenant_id;

-- name: GetTenantProfile :one
-- The selected org as /api/auth/me shows it. client_org_name and
-- client_status are a vendor org's client's, NULL for any other kind; the
-- ai_* switches and online_only are what that client allows a vendor org,
-- linguist_comments_allowed is whether its linguists may write comments the
-- client reads,
-- and vendor_disabled_at is set while the client turned it off.
-- member_disabled_at is set while the org has @user_id's membership disabled
-- (NULL too when they have none).
-- shared_*: on a server we host and share, the Store's newest answer for the
-- org (a vendor org's client's, a test organization's organization's), NULL
-- when it has none. A test organization (test_of) shows its organization's
-- name. usage_counted: a Store plan counts the organization's usage, its own or
-- the server's; false with no plan, or on a server that needs no license
-- (own content).
SELECT t.id, COALESCE(r.name, t.name)::text AS name, t.slug, t.test_of, COALESCE(r.status, t.status)::text AS status, t.kind AS tenant_kind, c.name AS client_org_name, c.status AS client_status,
       t.ai_mcp_allowed, t.ai_assistant_allowed, t.ai_edits_allowed, t.vendor_disabled_at, t.online_only,
       t.linguist_comments_allowed, m.disabled_at AS member_disabled_at,
       a.state AS shared_state, a.reason AS shared_reason, a.since AS shared_since, a.access_ends_at AS shared_access_ends_at,
       a.delete_at AS shared_delete_at,
       (a.tenant_id IS NOT NULL OR EXISTS (SELECT 1 FROM app_store_connection s WHERE s.plan <> 'own_content'))::boolean AS usage_counted
FROM tenants t
LEFT JOIN tenants c ON c.id = t.client_tenant_id
LEFT JOIN tenants r ON r.id = t.test_of
LEFT JOIN memberships m ON m.tenant_id = t.id AND m.user_id = @user_id
LEFT JOIN shared_org_access a ON a.tenant_id = COALESCE(t.client_tenant_id, t.test_of, t.id)
WHERE t.id = @tenant_id;

-- name: SetTenantStatus :one
-- An organization being deleted keeps its status: its delete is under way.
UPDATE tenants SET status = $2 WHERE id = $1 AND status <> 'deleting' RETURNING *;

-- name: SetTenantDomain :exec
UPDATE tenants SET domain = $2 WHERE id = $1;

-- name: GetTenantOwner :one
-- The identity that owns a tenant (the signup creator). Used to notify them on
-- approve/reject. Earliest owner if somehow multiple.
SELECT u.id, u.email, u.name
FROM memberships m
JOIN users u ON u.id = m.user_id
WHERE m.tenant_id = $1 AND m.role = 'owner'
ORDER BY m.created_at
LIMIT 1;

-- name: ListTenantsForPlatform :many
-- Operator org list: every organization with its status + owner,
-- pending first (they need action), then newest. trial_waiting: a new org whose
-- owner has not started its trial yet, which needs no action. LEFT JOIN owner so an org
-- without one still appears (owner_email/name are then NULL).
SELECT t.id AS tenant_id, t.name, t.slug, t.domain, t.status, t.kind, t.created_at,
       u.email AS owner_email, u.name AS owner_name, c.name AS client_org_name,
       (t.status = 'pending' AND COALESCE(h.trial_waits, false))::bool AS trial_waiting
FROM tenants t
LEFT JOIN tenants c ON c.id = t.client_tenant_id
LEFT JOIN hosted_papers_acceptances h ON h.tenant_id = t.id
LEFT JOIN LATERAL (
    SELECT m.user_id FROM memberships m
    WHERE m.tenant_id = t.id AND m.role = 'owner'
    ORDER BY m.created_at
    LIMIT 1
) owner ON true
LEFT JOIN users u ON u.id = owner.user_id
-- The demo organization is built and rebuilt by the server, not managed here.
-- A vendor org has no owner and lists with its client's name. A test
-- organization goes with its organization.
WHERE t.kind IN ('customer', 'vendor') AND t.status <> 'deleting' AND t.test_of IS NULL
ORDER BY (t.status = 'pending' AND NOT COALESCE(h.trial_waits, false)) DESC, t.created_at DESC;

-- name: UpdateTenantSettings :exec
-- Org settings: each field changes only when given. analysis_fuzzy_cuts
-- follows the starts of analysis_bands, for a rollback to code that reads it.
UPDATE tenants
SET open_registration = COALESCE(sqlc.narg('open_registration')::boolean, open_registration),
    domain_portal_human = COALESCE(sqlc.narg('domain_portal_human')::boolean, domain_portal_human),
    count_numbers_as_words = COALESCE(sqlc.narg('count_numbers_as_words')::boolean, count_numbers_as_words),
    analysis_bands = COALESCE(sqlc.narg('analysis_bands')::jsonb, analysis_bands),
    analysis_fuzzy_cuts = CASE WHEN sqlc.narg('analysis_bands')::jsonb IS NULL THEN analysis_fuzzy_cuts
        ELSE ARRAY(SELECT (f->>'min')::int FROM jsonb_array_elements(sqlc.narg('analysis_bands')::jsonb->'fuzzy') WITH ORDINALITY AS e(f, ord) ORDER BY ord) END
WHERE id = @id;

-- name: GetTenantCountNumbersAsWords :one
-- Whether the org counts a standalone number as one word.
SELECT count_numbers_as_words FROM tenants WHERE id = $1;

-- name: CreateUser :one
-- Creates a GLOBAL identity. Org membership + role are established
-- separately via CreateMembership. last_tenant_id starts NULL and is set to
-- the org the user most recently entered (SetLastTenant), used only to default
-- the org picker.
INSERT INTO users (email, password_hash, name)
VALUES ($1, $2, $3)
RETURNING *;

-- name: SetLastTenant :exec
-- Records the org a user most recently entered (defaults the org picker).
UPDATE users SET last_tenant_id = $2 WHERE id = $1;

-- name: CreateMembership :exec
-- Idempotent materialize of a (user, tenant, role) membership. Safe to call on
-- every login for invite/domain auto-join paths — ON CONFLICT keeps the
-- existing role rather than overwriting it.
INSERT INTO memberships (user_id, tenant_id, role)
VALUES ($1, $2, $3)
ON CONFLICT (user_id, tenant_id) DO NOTHING;

-- name: CreateMembershipVia :exec
-- CreateMembership for a person who joins by an invitation ('invite') or
-- through the org's email domain ('domain'): a new membership records which,
-- an existing one is left as it is.
INSERT INTO memberships (user_id, tenant_id, role, joined_via)
VALUES (@user_id, @tenant_id, @role, @joined_via)
ON CONFLICT (user_id, tenant_id) DO NOTHING;

-- name: GetMembership :one
-- Resolves a user's role in a specific org. ErrNoRows = not a member (used to
-- 404 the org-select endpoint for a tenant the user can't enter).
SELECT * FROM memberships WHERE user_id = $1 AND tenant_id = $2;

-- name: ListMembershipsWithTenant :many
-- The org picker: every org this identity can enter, with the user's role. An
-- organization being deleted is gone for its members already.
-- client_org_name names a vendor org's client, NULL for any other kind;
-- disabled_at is set when a vendor org disabled the membership for disuse.
-- A test organization is not listed: the account menu shows it for the
-- organization you are in and makes it on first use (HandleSelectTestOrg).
SELECT m.tenant_id, t.name AS tenant_name, t.slug AS tenant_slug, m.role,
       t.kind AS tenant_kind, c.name AS client_org_name, m.disabled_at, m.disabled_reason
FROM memberships m
JOIN tenants t ON t.id = m.tenant_id
LEFT JOIN tenants c ON c.id = t.client_tenant_id
WHERE m.user_id = $1 AND t.status <> 'deleting' AND t.test_of IS NULL
ORDER BY t.name;

-- name: DeleteMembership :exec
-- Remove a user from ONE org (per-org "remove member"), leaving the global
-- identity and any other memberships intact.
DELETE FROM memberships WHERE user_id = $1 AND tenant_id = $2;

-- name: TouchVendorMembership :one
-- The per-request gate of a vendor org: whether the caller's membership is
-- disabled, and, when it is not, records the use at most once a day (which
-- also withdraws a pending inactivity warning). No row: not a member.
WITH cur AS (
  SELECT c.id, c.disabled_at, c.last_active_at FROM memberships c
  WHERE c.tenant_id = @tenant_id AND c.user_id = @user_id
), touched AS (
  UPDATE memberships mt SET last_active_at = now(), inactivity_warned_at = NULL, inactivity_warning_claimed_at = NULL
  FROM cur
  WHERE mt.id = cur.id AND cur.disabled_at IS NULL AND cur.last_active_at < now() - interval '1 day'
  RETURNING mt.id
)
SELECT (cur.disabled_at IS NOT NULL)::bool AS disabled FROM cur;

-- name: EnableMembership :one
-- An admin enables a member their org disabled, for disuse or by hand. The
-- clock starts again from now. ErrNoRows: no such disabled membership in
-- this org.
UPDATE memberships SET disabled_at = NULL, disabled_reason = NULL, previous_email = NULL, status_note = NULL, last_active_at = now(), inactivity_warned_at = NULL, inactivity_warning_claimed_at = NULL
WHERE tenant_id = @tenant_id AND user_id = @user_id AND disabled_at IS NOT NULL
RETURNING *;

-- name: DisableMembership :one
-- An admin turns a member's access off by hand: 'offboarded' (Disabled) or,
-- in a vendor org, 'archived' (the relationship ended), with an optional
-- note. A membership already disabled keeps its date and takes the new
-- reason, so only the org enables it again. A hold ends with it: the status
-- goes back to the one before the hold. ErrNoRows:
-- not a member of this org.
UPDATE memberships
SET disabled_at = COALESCE(disabled_at, now()), disabled_reason = @reason,
    work_status = CASE WHEN work_status = 'on_hold' THEN COALESCE(status_before_hold, 'active') ELSE work_status END,
    status_note = sqlc.narg('note'), on_hold_until = NULL, status_before_hold = NULL,
    inactivity_warned_at = NULL, inactivity_warning_claimed_at = NULL
WHERE tenant_id = @tenant_id AND user_id = @user_id
RETURNING *;

-- name: SetMembershipWorkStatus :one
-- A vendor org's admin sets one of its members to Testing, Active or On hold
-- (the caller enabled the membership first when it was off). Going on hold
-- remembers the status before it (a hold that only changes its end keeps
-- it); any other status forgets the hold, and leaving a hold restarts
-- the 90 days without use. Returns the status before the change. ErrNoRows:
-- not a member of this org.
UPDATE memberships m
SET work_status = @work_status,
    on_hold_until = CASE WHEN @work_status = 'on_hold' THEN sqlc.narg('on_hold_until')::timestamptz END,
    status_before_hold = CASE WHEN @work_status <> 'on_hold' THEN NULL
        WHEN old.work_status = 'on_hold' THEN old.status_before_hold
        ELSE old.work_status END,
    status_note = sqlc.narg('note'),
    last_active_at = CASE WHEN old.work_status = 'on_hold' AND @work_status <> 'on_hold' THEN now() ELSE m.last_active_at END
FROM memberships old
WHERE old.id = m.id AND m.tenant_id = @tenant_id AND m.user_id = @user_id
RETURNING m.user_id, old.work_status AS previous_work_status;

-- name: EnableVendorAdmin :one
-- A client org enables an admin one of its own vendor orgs disabled for
-- disuse. An admin the vendor disabled by hand stays disabled: that is the
-- vendor's call, and so does one who changed their email. Scoped by the
-- client's tenant id through the vendor's link.
-- ErrNoRows: not such an admin of a vendor of this client.
UPDATE memberships m SET disabled_at = NULL, disabled_reason = NULL, status_note = NULL, last_active_at = now(), inactivity_warned_at = NULL, inactivity_warning_claimed_at = NULL
FROM tenants t
WHERE t.id = m.tenant_id AND t.kind = 'vendor' AND t.client_tenant_id = @client_tenant_id
  AND m.tenant_id = @vendor_tenant_id AND m.user_id = @user_id
  AND m.role = 'admin' AND m.disabled_at IS NOT NULL
  AND (m.disabled_reason IS NULL OR m.disabled_reason = 'inactive')
RETURNING m.*;

-- name: UpdateMembershipRole :exec
UPDATE memberships SET role = $3 WHERE user_id = $1 AND tenant_id = $2;

-- name: SetMembershipExtraRoles :exec
-- The roles a member holds besides the main one.
UPDATE memberships SET extra_roles = @extra_roles::text[] WHERE user_id = @user_id AND tenant_id = @tenant_id;

-- name: SetMembershipPortalHuman :execrows
-- A customer's own portal right: true or false, or NULL to follow the org's
-- domain setting. Only a customer membership has one.
UPDATE memberships SET portal_human = sqlc.narg('portal_human')::boolean
WHERE user_id = @user_id AND tenant_id = @tenant_id AND role = 'requester';

-- name: GetMemberProfile :one
-- One active member of the org, as the Members list shows them.
SELECT u.id, u.email, u.name, m.role, m.extra_roles, m.portal_human, m.joined_via, u.created_at, m.disabled_at, m.disabled_reason, m.previous_email,
       m.work_status, m.on_hold_until, m.status_note, (u.totp_enabled_at IS NOT NULL)::bool AS two_step_enabled
FROM memberships m
JOIN users u ON u.id = m.user_id
WHERE m.tenant_id = @tenant_id AND m.user_id = @user_id AND u.is_active = true;

-- name: GetPortalRights :one
-- What a member may use in the portal: their own right when set, else the
-- org's domain setting.
SELECT COALESCE(m.portal_human, t.domain_portal_human)::bool AS human
FROM memberships m
JOIN tenants t ON t.id = m.tenant_id
WHERE m.tenant_id = @tenant_id AND m.user_id = @user_id;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: GetActiveUser :one
-- Used by auth middleware: a deactivated user's JWT must instantly 401.
-- Returns ErrNoRows if the
-- user doesn't exist OR has been deactivated.
SELECT * FROM users WHERE id = $1 AND is_active = true;

-- name: DeactivateUser :exec
-- Soft-delete: keeps identity and group memberships, so `edited_by`
-- references on translations stay valid.
UPDATE users SET is_active = false, deactivated_at = now() WHERE id = $1;

-- name: ReactivateUser :one
UPDATE users SET is_active = true, deactivated_at = NULL WHERE id = $1 RETURNING *;

-- name: UpdateUserProfile :one
-- The email is not a profile field: nothing may change it.
UPDATE users SET name = $2 WHERE id = $1 RETURNING *;

-- name: ListTenantAdminIDs :many
-- The org's active owners and admins with an enabled membership: who hears
-- that one of its vendor orgs has a new admin, and of a vendor's answer to a
-- task when neither its sender nor the project's creator can.
SELECT m.user_id FROM memberships m
JOIN users u ON u.id = m.user_id
WHERE m.tenant_id = @tenant_id AND u.is_active = true AND m.role IN ('admin', 'owner')
  AND m.disabled_at IS NULL
ORDER BY m.user_id;

-- name: CountAdminsInTenant :one
-- Counts the org's active admins/owners with an enabled membership. The
-- last-admin guard counts neither deactivated users nor disabled members:
-- either would let the last admin who can act be demoted or removed.
SELECT count(*) FROM memberships m
JOIN users u ON u.id = m.user_id
WHERE m.tenant_id = $1 AND u.is_active = true AND m.role IN ('admin', 'owner')
  AND m.disabled_at IS NULL;

-- name: LockMembersAndAdminsForUpdate :many
-- Locks, in user order, the memberships of @user_ids in one org and every
-- enabled admin or owner there, for a member change whose rules read them:
-- the actor must still be an enabled admin, and the org must keep one. Two
-- changes at the same moment take these locks in the same order, so the
-- second waits and then reads what the first did. active_user: the account
-- can sign in.
SELECT m.user_id, m.role, m.disabled_at, m.disabled_reason, u.is_active AS active_user
FROM memberships m
JOIN users u ON u.id = m.user_id
WHERE m.tenant_id = @tenant_id
  AND (m.user_id = ANY(@user_ids::bigint[]) OR (m.role IN ('admin', 'owner') AND m.disabled_at IS NULL))
ORDER BY m.user_id
FOR UPDATE OF m;

-- name: ListMembersByTenant :many
-- Members of an org (membership-based). Role comes from the membership,
-- not the user row. Default: active users only; pass include_inactive=true to
-- also return deactivated users (admin "deactivated members" view).
-- disabled: the org turned this member's access off; they stay listed so
-- their past work keeps its name, and the pickers leave them out.
SELECT u.id, m.tenant_id, u.email, u.name, m.role, u.created_at, u.is_active, u.deactivated_at,
       (m.disabled_at IS NOT NULL)::bool AS disabled
FROM users u
JOIN memberships m ON m.user_id = u.id
WHERE m.tenant_id = $1
  AND (sqlc.arg(include_inactive)::bool OR u.is_active = true)
ORDER BY u.created_at;

-- name: ListMembersPage :many
-- The Members tab, one page of the org's active members: the most powerful
-- role first, then name, then id. q matches name or email as plain text (no
-- wildcards); role is one role; source and target together match one pair.
-- total counts every match, for the page heading. disabled_at marks a member
-- whose access is off, disabled_reason says why ('inactive', 'offboarded',
-- 'archived' or 'email_changed', with previous_email); they stay listed so an
-- admin can enable them. A role also matches a member who holds it as an
-- extra role. member_group keeps the page to the team ('team': every role but
-- the stored customer role) or to the customers ('customer'); NULL is
-- everyone. work_status, on_hold_until and status_note are a vendor org
-- member's status.
SELECT u.id, u.email, u.name, m.role, m.extra_roles, m.portal_human, m.joined_via, u.created_at, m.disabled_at, m.disabled_reason, m.previous_email,
       m.work_status, m.on_hold_until, m.status_note, (u.totp_enabled_at IS NOT NULL)::bool AS two_step_enabled,
       count(*) OVER () AS total
FROM memberships m
JOIN users u ON u.id = m.user_id
WHERE m.tenant_id = @tenant_id
  AND u.is_active = true
  AND (sqlc.narg('q')::text IS NULL
       OR strpos(lower(u.name), lower(sqlc.narg('q')::text)) > 0
       OR strpos(lower(u.email), lower(sqlc.narg('q')::text)) > 0)
  AND (sqlc.narg('role')::text IS NULL OR m.role = sqlc.narg('role')::text OR sqlc.narg('role')::text = ANY(m.extra_roles))
  AND (sqlc.narg('member_group')::text IS NULL
       OR (sqlc.narg('member_group')::text = 'customer') = (m.role = 'requester'))
  AND (sqlc.narg('joined_via')::text IS NULL OR m.joined_via = sqlc.narg('joined_via')::text)
  AND (sqlc.narg('source_lang')::text IS NULL AND sqlc.narg('target_lang')::text IS NULL
       OR EXISTS (SELECT 1 FROM user_language_pairs p
                  WHERE p.user_id = u.id AND p.tenant_id = m.tenant_id
                    AND (sqlc.narg('source_lang')::text IS NULL OR p.source_lang = sqlc.narg('source_lang')::text)
                    AND (sqlc.narg('target_lang')::text IS NULL OR p.target_lang = sqlc.narg('target_lang')::text)))
ORDER BY CASE m.role WHEN 'owner' THEN 1 WHEN 'admin' THEN 2 WHEN 'project_manager' THEN 3 WHEN 'linguist' THEN 4 WHEN 'requester' THEN 5 ELSE 6 END,
         lower(u.name), u.id
LIMIT @lim OFFSET @off;

-- name: DeleteTenant :exec
-- Hard delete — the last step of an organization's delete (tenantdelete).
-- Cascades through every FK with ON DELETE CASCADE.
DELETE FROM tenants WHERE id = $1;

-- name: MarkTenantDeleting :execrows
-- Close the organization (tenantdelete.Closer, which lists its people in the
-- same transaction): from now on no member can use it, and tenantdelete
-- removes its data in the background. Its domain is freed at once, so a new
-- organization for it can be created meanwhile.
UPDATE tenants SET status = 'deleting', domain = NULL WHERE id = $1;

-- name: MarkDisabledTenantDeleting :execrows
-- A platform operator deletes a customer organization
-- (tenantdelete.Closer), only once it is disabled or rejected; 0 rows means
-- it is not (or is no customer org).
UPDATE tenants SET status = 'deleting', domain = NULL
WHERE id = $1 AND status IN ('suspended', 'rejected') AND kind = 'customer' AND test_of IS NULL;

-- name: ListDeletingTenants :many
-- Internal: the tenant-delete sweep.
SELECT id FROM tenants WHERE status = 'deleting' ORDER BY id;

-- name: SetVendorAIAccess :one
-- The client's switches for one of its vendor orgs. Scoped by the client:
-- no row for another client's vendor.
UPDATE tenants
SET ai_mcp_allowed = @mcp_allowed, ai_assistant_allowed = @assistant_allowed, ai_edits_allowed = @edits_allowed
WHERE id = @vendor_tenant_id AND client_tenant_id = @client_tenant_id AND kind = 'vendor'
RETURNING id, ai_mcp_allowed, ai_assistant_allowed, ai_edits_allowed;

-- name: SetVendorOnlineOnly :one
-- The client's online-only switch for one of its vendor orgs. Scoped by the
-- client: no row for another client's vendor.
UPDATE tenants
SET online_only = @online_only
WHERE id = @vendor_tenant_id AND client_tenant_id = @client_tenant_id AND kind = 'vendor'
RETURNING online_only;

-- name: SetVendorLinguistComments :one
-- The client's switch for one of its vendor orgs: whether the vendor's
-- linguists may write comments the client reads. Scoped by the client: no
-- row for another client's vendor.
UPDATE tenants
SET linguist_comments_allowed = @allowed
WHERE id = @vendor_tenant_id AND client_tenant_id = @client_tenant_id AND kind = 'vendor'
RETURNING linguist_comments_allowed;

-- name: ListVendorOrgsForClient :many
-- One page of the vendor orgs a client org invited, for its Members tab:
-- the admins of active accounts, each with whether the vendor disabled their
-- membership and whether by hand ('offboarded'), archived ('archived') or
-- after their own email change ('email_changed'): the client may enable
-- none of these; and when the client turned the vendor org off, with its
-- status. status narrows the list to one
-- status ('testing', 'active', 'on_hold', 'disabled', 'archived') or 'all';
-- without it, every vendor but the archived ones. q matches the
-- vendor's name or an admin's email as plain text; source and target match a
-- pair one of its active people has (together, one pair); vendor_id keeps one
-- vendor org (its page). total counts every match. Scoped by the client's
-- tenant id.
SELECT t.id, t.name, t.created_at, t.ai_mcp_allowed, t.ai_assistant_allowed, t.ai_edits_allowed, t.vendor_disabled_at, t.online_only,
  t.vendor_disabled_kind, t.vendor_work_status, t.vendor_on_hold_until, t.vendor_status_note,
  t.linguist_comments_allowed,
  COALESCE((SELECT jsonb_agg(jsonb_build_object('user_id', u.id, 'email', u.email, 'disabled', m.disabled_at IS NOT NULL,
                                                'offboarded', m.disabled_at IS NOT NULL AND m.disabled_reason = 'offboarded',
                                                'email_changed', m.disabled_at IS NOT NULL AND m.disabled_reason = 'email_changed',
                                                'archived', m.disabled_at IS NOT NULL AND m.disabled_reason = 'archived')
                            ORDER BY u.email)
    FROM memberships m JOIN users u ON u.id = m.user_id
    WHERE m.tenant_id = t.id AND m.role = 'admin' AND u.is_active), '[]')::jsonb AS admins,
  count(*) OVER () AS total
FROM tenants t
WHERE t.client_tenant_id = @client_tenant_id AND t.kind = 'vendor' AND t.status = 'approved'
  AND (sqlc.narg('vendor_id')::bigint IS NULL OR t.id = sqlc.narg('vendor_id')::bigint)
  -- One vendor org (its page) opens whatever its status; the list filters.
  AND (sqlc.narg('vendor_id')::bigint IS NOT NULL OR CASE COALESCE(sqlc.narg('status')::text, 'not_archived')
        WHEN 'all' THEN true
        WHEN 'not_archived' THEN t.vendor_disabled_kind IS DISTINCT FROM 'archived' OR t.vendor_disabled_at IS NULL
        ELSE sqlc.narg('status')::text = CASE WHEN t.vendor_disabled_at IS NOT NULL
                                             THEN COALESCE(t.vendor_disabled_kind, 'disabled')
                                             ELSE t.vendor_work_status END
      END)
  AND (sqlc.narg('q')::text IS NULL
       OR strpos(lower(t.name), lower(sqlc.narg('q')::text)) > 0
       OR EXISTS (SELECT 1 FROM memberships m JOIN users u ON u.id = m.user_id
                  WHERE m.tenant_id = t.id AND m.role = 'admin' AND u.is_active
                    AND strpos(lower(u.email), lower(sqlc.narg('q')::text)) > 0))
  AND (sqlc.narg('source_lang')::text IS NULL AND sqlc.narg('target_lang')::text IS NULL
       OR EXISTS (SELECT 1 FROM memberships m
                  JOIN users u ON u.id = m.user_id AND u.is_active
                  JOIN user_language_pairs p ON p.user_id = m.user_id AND p.tenant_id = m.tenant_id
                  WHERE m.tenant_id = t.id
                    AND (sqlc.narg('source_lang')::text IS NULL OR p.source_lang = sqlc.narg('source_lang')::text)
                    AND (sqlc.narg('target_lang')::text IS NULL OR p.target_lang = sqlc.narg('target_lang')::text)))
ORDER BY lower(t.name), t.id
LIMIT @lim OFFSET @off;

-- name: ListMemberFacetRoles :many
-- The roles of the org's active members that match q and the language pair
-- (the Members list's filters but its own): the Role filter offers only these.
-- A role held as an extra role counts too.
SELECT DISTINCT r.role::text AS role
FROM memberships m
JOIN users u ON u.id = m.user_id
CROSS JOIN LATERAL unnest(array_append(m.extra_roles, m.role)) AS r(role)
WHERE m.tenant_id = @tenant_id
  AND u.is_active = true
  AND (sqlc.narg('q')::text IS NULL
       OR strpos(lower(u.name), lower(sqlc.narg('q')::text)) > 0
       OR strpos(lower(u.email), lower(sqlc.narg('q')::text)) > 0)
  AND (sqlc.narg('source_lang')::text IS NULL AND sqlc.narg('target_lang')::text IS NULL
       OR EXISTS (SELECT 1 FROM user_language_pairs p
                  WHERE p.user_id = u.id AND p.tenant_id = m.tenant_id
                    AND (sqlc.narg('source_lang')::text IS NULL OR p.source_lang = sqlc.narg('source_lang')::text)
                    AND (sqlc.narg('target_lang')::text IS NULL OR p.target_lang = sqlc.narg('target_lang')::text)));

-- name: ListMemberFacetPairs :many
-- The distinct pairs of the org's active members that match q and role: the
-- Source and Target filters offer languages from these.
SELECT DISTINCT p.source_lang, p.target_lang
FROM memberships m
JOIN users u ON u.id = m.user_id AND u.is_active = true
JOIN user_language_pairs p ON p.user_id = m.user_id AND p.tenant_id = m.tenant_id
WHERE m.tenant_id = @tenant_id
  AND (sqlc.narg('q')::text IS NULL
       OR strpos(lower(u.name), lower(sqlc.narg('q')::text)) > 0
       OR strpos(lower(u.email), lower(sqlc.narg('q')::text)) > 0)
  AND (sqlc.narg('role')::text IS NULL OR m.role = sqlc.narg('role')::text)
ORDER BY p.source_lang, p.target_lang;

-- name: ListVendorOrgFacetPairs :many
-- The distinct pairs the active people of a client's vendor orgs cover, among
-- the vendor orgs that match q (name or admin email): the Vendors list's
-- Source and Target filters offer languages from these.
SELECT DISTINCT p.source_lang, p.target_lang
FROM tenants t
JOIN memberships m ON m.tenant_id = t.id
JOIN users u ON u.id = m.user_id AND u.is_active = true
JOIN user_language_pairs p ON p.user_id = m.user_id AND p.tenant_id = m.tenant_id
WHERE t.client_tenant_id = @client_tenant_id AND t.kind = 'vendor' AND t.status = 'approved'
  AND (sqlc.narg('q')::text IS NULL
       OR strpos(lower(t.name), lower(sqlc.narg('q')::text)) > 0
       OR EXISTS (SELECT 1 FROM memberships am JOIN users au ON au.id = am.user_id
                  WHERE am.tenant_id = t.id AND am.role = 'admin' AND au.is_active
                    AND strpos(lower(au.email), lower(sqlc.narg('q')::text)) > 0))
ORDER BY p.source_lang, p.target_lang;

-- name: ListLinguistsWithoutPairs :many
-- The first @lim of the org's active linguists with no language pair, by
-- name, and how many there are: they can't take tasks, which the Members tab
-- says in a banner.
SELECT u.id, COALESCE(NULLIF(u.name, ''), u.email)::text AS name, count(*) OVER () AS total
FROM memberships m
JOIN users u ON u.id = m.user_id AND u.is_active
WHERE m.tenant_id = @tenant_id AND (m.role = 'linguist' OR 'linguist' = ANY(m.extra_roles)) AND m.disabled_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM user_language_pairs ulp WHERE ulp.tenant_id = m.tenant_id AND ulp.user_id = m.user_id)
ORDER BY name, u.id
LIMIT @lim;

-- name: ListVendorOrgLanguagePairs :many
-- The distinct pairs the active people of several vendor orgs cover, for the
-- client's Vendors list. Only vendor orgs of @client_tenant_id count.
SELECT DISTINCT m.tenant_id, ulp.source_lang, ulp.target_lang
FROM memberships m
JOIN tenants t ON t.id = m.tenant_id AND t.client_tenant_id = @client_tenant_id
JOIN users u ON u.id = m.user_id AND u.is_active
JOIN user_language_pairs ulp ON ulp.user_id = m.user_id AND ulp.tenant_id = m.tenant_id
WHERE m.tenant_id = ANY(@vendor_ids::bigint[])
ORDER BY m.tenant_id, ulp.source_lang, ulp.target_lang;

-- name: ListVendorTenantIDs :many
-- Internal: tenantdelete. The vendor orgs of a client org, deleted before it.
SELECT id FROM tenants WHERE client_tenant_id = @client_tenant_id ORDER BY id;

-- name: ListTenantProjectIDsPage :many
-- Internal: tenantdelete. A page of the tenant's project ids after @after_id.
SELECT id FROM projects
WHERE tenant_id = @tenant_id AND id > @after_id
ORDER BY id
LIMIT @lim;

-- name: DeleteProjectFileBatch :execrows
-- Internal: tenantdelete. One file of the project, with its segments,
-- translations and their history by cascade. The caller took the project
-- from ListTenantProjectIDsPage of the tenant being deleted.
DELETE FROM files
WHERE id = (SELECT f.id FROM files f WHERE f.project_id = sqlc.arg(project_id)::bigint LIMIT 1);

-- name: DeleteTenantTMEntryBatch :execrows
-- Internal: tenantdelete. Up to 5000 translation memory entries of the tenant.
-- The walk starts from the tenant's TMs and reads each one's entries through
-- the TM index, so a step reads the tenant's rows only. Concepts walk the
-- same way.
DELETE FROM translation_memory
WHERE id = ANY(ARRAY(
    SELECT e.id FROM tm_collections c
    CROSS JOIN LATERAL (SELECT id FROM translation_memory WHERE tm_id = c.id LIMIT 5000) e
    WHERE c.tenant_id = @tenant_id
    LIMIT 5000
));

-- name: DeleteTenantTermConceptBatch :execrows
-- Internal: tenantdelete. Up to 5000 term concepts of the tenant, live or
-- soft-deleted, with their terms by cascade.
DELETE FROM term_concept
WHERE id = ANY(ARRAY(
    SELECT c.id FROM term_bases b
    CROSS JOIN LATERAL (SELECT id FROM term_concept WHERE term_base_id = b.id LIMIT 5000) c
    WHERE b.tenant_id = @tenant_id
    LIMIT 5000
));

-- name: SetUserPassword :exec
-- Sets (or replaces) the bcrypt hash for password login. Reached only
-- via the password-reset flow — never from an invite token: accept-invite
-- creates new accounts only, so a forwarded invite link can't set a password
-- on an existing account. password_changed_at ends the sessions issued
-- before it (auth.Middleware compares it with the token's issue time).
UPDATE users SET password_hash = @password_hash, password_changed_at = @password_changed_at WHERE id = @id;

-- name: CreatePasswordResetToken :one
-- token_hash = SHA-256 hex of the raw token (PAT pattern); plaintext is emailed
-- once and never stored.
INSERT INTO password_reset_tokens (user_id, token_hash, expires_at)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetValidPasswordResetToken :one
-- Resolves a presented reset token iff it's unused, unexpired, and the user is
-- still active. ErrNoRows = flat 400 to the client (no state leakage).
SELECT prt.id, prt.user_id, u.email
FROM password_reset_tokens prt
JOIN users u ON u.id = prt.user_id
WHERE prt.token_hash = $1
  AND prt.used_at IS NULL
  AND prt.expires_at > now()
  AND u.is_active = true;

-- name: MarkPasswordResetTokenUsed :exec
UPDATE password_reset_tokens SET used_at = now() WHERE id = $1 AND used_at IS NULL;

-- name: DeletePasswordResetTokensForUser :exec
-- A new forgot-password request invalidates any earlier links and bounds row
-- growth to one live token per user.
DELETE FROM password_reset_tokens WHERE user_id = $1;

-- name: CreateAPIToken :one
-- Personal access token for machine clients. token_hash is
-- SHA-256(raw); the plaintext is returned to the caller once and never stored.
INSERT INTO api_tokens (tenant_id, user_id, name, token_hash, prefix, capability, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetAPITokenAuth :one
-- Hot path: resolve a presented PAT to everything auth.Middleware needs, in one
-- round trip. Joins memberships so `role` is resolved PER REQUEST rather than
-- frozen into the token row — a demotion or org-removal takes effect instantly
-- (the JOIN yields no row once the membership is gone).
--
-- Also filters revoked / expired tokens and deactivated users, so a match here
-- means "this credential is good right now". Callers must treat ErrNoRows as a
-- flat 401 and MUST NOT fall through to JWT validation.
SELECT
    t.id            AS token_id,
    t.tenant_id     AS tenant_id,
    t.user_id       AS user_id,
    t.capability    AS capability,
    t.last_used_at  AS last_used_at,
    m.role          AS role,
    -- Notice-only identity enrichment: user_email in Honeybadger notices for
    -- PAT-authenticated requests (the users JOIN is already here).
    u.email         AS user_email
FROM api_tokens t
JOIN memberships m ON m.user_id = t.user_id AND m.tenant_id = t.tenant_id
JOIN users u ON u.id = t.user_id
WHERE t.token_hash = $1
  AND t.revoked_at IS NULL
  AND t.expires_at > now()
  AND u.is_active = true;

-- name: TouchAPIToken :exec
-- Coarsened last_used_at write: only updates when the stored value is older than
-- the given cutoff, so a busy agent doesn't cause a row write per request.
UPDATE api_tokens
SET last_used_at = now()
WHERE id = $1
  AND (last_used_at IS NULL OR last_used_at < sqlc.arg(cutoff)::timestamptz);

-- name: ListAPITokensByUser :many
-- The caller's own tokens in the current org. Never selects token_hash.
SELECT id, tenant_id, user_id, name, prefix, capability, last_used_at, expires_at, revoked_at, created_at
FROM api_tokens
WHERE user_id = $1 AND tenant_id = $2
ORDER BY created_at DESC;

-- name: ListAPITokensByTenant :many
-- Manager view: every token in the org, so a manager can revoke a departing
-- teammate's agent access. Never selects token_hash.
SELECT t.id, t.tenant_id, t.user_id, t.name, t.prefix, t.capability,
       t.last_used_at, t.expires_at, t.revoked_at, t.created_at,
       u.email AS user_email, u.name AS user_name
FROM api_tokens t
JOIN users u ON u.id = t.user_id
WHERE t.tenant_id = $1
ORDER BY t.created_at DESC;

-- name: GetAPIToken :one
-- Tenant-scoped fetch for the revoke path. Never selects token_hash.
SELECT id, tenant_id, user_id, name, prefix, capability, last_used_at, expires_at, revoked_at, created_at
FROM api_tokens
WHERE id = $1 AND tenant_id = $2;

-- name: RevokeAPIToken :exec
-- Idempotent: re-revoking is a no-op rather than an error. Tenant-scoped so a
-- token ID from another org can never be touched.
UPDATE api_tokens
SET revoked_at = now()
WHERE id = $1 AND tenant_id = $2 AND revoked_at IS NULL;

-- name: TryLockTenantDelete :one
-- Internal: tenantdelete. The tenant's delete lock, held by the connection
-- for the whole run, so two deletes of one tenant never run together.
SELECT pg_try_advisory_lock(hashtextextended('tenant-delete:' || @tenant_id::bigint, 0))::bool AS locked;

-- name: UnlockTenantDelete :one
-- Internal: tenantdelete. Releases TryLockTenantDelete on the same connection.
SELECT pg_advisory_unlock(hashtextextended('tenant-delete:' || @tenant_id::bigint, 0))::bool AS unlocked;

-- name: ReturnVendorTasksToQueue :execrows
-- A vendor member leaves the vendor org or loses access to it: the open tasks
-- the vendor gave them go back to its queue. Done tasks keep who did them,
-- and so does a task they handed in: it waits for the vendor's delivery.
UPDATE job_step_assignments
SET assigned_to = NULL
WHERE vendor_tenant_id = @vendor_tenant_id AND assigned_to = @user_id
  AND status IN ('pending', 'in_progress') AND vendor_ready_at IS NULL;

-- name: ClearMemberStepDefaults :exec
-- A member leaves the org: no workflow step of its templates and projects
-- names them as its default assignee.
UPDATE workflow_steps ws SET default_assignee = NULL
FROM settings_profiles sp
WHERE sp.id = ws.settings_profile_id AND sp.tenant_id = @tenant_id
  AND ws.default_assignee = @user_id;

-- name: ClearMemberLibraryDefaults :exec
-- A member leaves the org: no step of its workflow library names them as its
-- default assignee.
UPDATE workflow_definition_steps wds SET default_assignee = NULL
FROM workflows w
WHERE w.id = wds.workflow_id AND w.tenant_id = @tenant_id
  AND wds.default_assignee = @user_id;

-- name: UnassignMemberOpenTasks :execrows
-- A member leaves the org or is disabled: their open tasks in its projects go back to the
-- unassigned queue. Done tasks keep who did them. A task in a vendor's queue
-- is the vendor's to give back (ReturnVendorTasksToQueue).
UPDATE job_step_assignments jsa SET assigned_to = NULL
FROM jobs j
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
WHERE j.id = jsa.job_id AND p.tenant_id = @tenant_id
  AND jsa.assigned_to = @user_id AND jsa.vendor_tenant_id IS NULL
  AND jsa.status IN ('pending', 'in_progress');

-- name: UnassignMemberOpenParts :execrows
-- UnassignMemberOpenTasks for the parts of split tasks: the member's open
-- parts of the org's open tasks go back to nobody.
UPDATE job_step_parts sp SET assigned_to = NULL, updated_at = now()
FROM job_step_assignments jsa
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
WHERE jsa.id = sp.job_step_assignment_id AND p.tenant_id = @tenant_id
  AND sp.assigned_to = @user_id AND sp.status = 'open'
  AND jsa.status IN ('pending', 'in_progress');

-- name: UnassignMemberOpenViewTasks :execrows
-- UnassignMemberOpenTasks for the tasks a filtered view created: the
-- member's open ones in the org go back to nobody.
UPDATE task_view_tasks vt SET assigned_to = NULL, updated_at = now()
FROM task_views tv
WHERE tv.id = vt.task_view_id AND tv.tenant_id = @tenant_id
  AND vt.assigned_to = @user_id AND vt.status = 'open';

-- name: ReleaseVendorOrgTasks :exec
-- Internal: the tenant-delete of a vendor org. Its people leave every client
-- task the vendor had, done ones too, so the client never sees a vendor's
-- person once the vendor (and with it the task's vendor) is gone; the
-- tenant's delete then clears vendor_tenant_id through its foreign key.
UPDATE job_step_assignments
SET assigned_to = NULL
WHERE vendor_tenant_id = @vendor_tenant_id;

-- name: RevokeUserOAuthTokens :exec
-- Internal: a password reset or an email change ends the user's connected
-- apps; each signs in again. Scoped by the user, in every org: the password belongs to the
-- person, not to one org. Access keys stay; the user makes and revokes those
-- by hand.
UPDATE oauth_tokens SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL;

-- name: DeleteUserOAuthCodes :exec
-- Internal: a password reset or an email change drops the user's unredeemed authorization codes
-- in every org, so a consent given before the reset cannot become a token
-- after it.
DELETE FROM oauth_auth_codes WHERE user_id = $1;
