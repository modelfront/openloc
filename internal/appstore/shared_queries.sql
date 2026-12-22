-- name: SaveSharedOrgAccess :exec
-- Internal: the Store's newest answer for one organization on a server we host
-- and share. A new trial end clears the trial email already sent, a new
-- license end the license email, a new delete date the warning. @tenant_id comes from the
-- store's answer and is checked against tenants: an unknown one is skipped,
-- and one being deleted, whose row may go before this one is saved.
-- The trial AI credit's on, who and when, and spent stay as the server keeps them.
-- ai_credit_translation_cents is NULL when the Store names no translation limit.
INSERT INTO shared_org_access (tenant_id, plan, limits, state, reason, since, license_ends_at, access_ends_at, delete_at, ai_credit_cents, ai_credit_translation_cents)
SELECT tn.id, @plan::text, sqlc.narg(limits)::jsonb, @state::text, @reason::text, sqlc.narg(since)::timestamptz,
       sqlc.narg(license_ends_at)::timestamptz, sqlc.narg(access_ends_at)::timestamptz, sqlc.narg(delete_at)::timestamptz,
       @ai_credit_cents::bigint, sqlc.narg(ai_credit_translation_cents)::bigint
FROM tenants tn WHERE tn.id = @tenant_id AND tn.status <> 'deleting'
ON CONFLICT (tenant_id) DO UPDATE SET
    plan = EXCLUDED.plan, limits = EXCLUDED.limits, since = EXCLUDED.since,
    -- A refused sign-up keeps its state and reason while the Store lists it
    -- with its trial ended: the waiting page shows that reason.
    state = CASE WHEN shared_org_access.state = 'trial_refused' AND EXCLUDED.state = 'expired'
                 THEN shared_org_access.state ELSE EXCLUDED.state END,
    reason = CASE WHEN shared_org_access.state = 'trial_refused' AND EXCLUDED.state = 'expired'
                  THEN shared_org_access.reason ELSE EXCLUDED.reason END,
    license_ends_at = EXCLUDED.license_ends_at, access_ends_at = EXCLUDED.access_ends_at,
    delete_at = EXCLUDED.delete_at, ai_credit_cents = EXCLUDED.ai_credit_cents,
    ai_credit_translation_cents = EXCLUDED.ai_credit_translation_cents,
    trial_notice = CASE WHEN shared_org_access.access_ends_at IS NOT DISTINCT FROM EXCLUDED.access_ends_at
                        THEN shared_org_access.trial_notice ELSE '' END,
    license_notice = CASE WHEN shared_org_access.license_ends_at IS NOT DISTINCT FROM EXCLUDED.license_ends_at
                          THEN shared_org_access.license_notice ELSE '' END,
    delete_warned_at = CASE WHEN shared_org_access.delete_at IS NOT DISTINCT FROM EXCLUDED.delete_at
                            THEN shared_org_access.delete_warned_at END,
    updated_at = now();

-- name: GetSharedOrgAccess :one
-- The Store's newest answer for the organization, on a server we host and
-- share. No row: the organization has none.
SELECT * FROM shared_org_access WHERE tenant_id = @tenant_id;

-- name: ListSharedOrgsToNotify :many
-- Internal: the daily pass over shared-hosting organizations — the live ones
-- whose trial ends without its last email yet, whose license ends without its
-- last email yet, or whose delete date comes. fresh: the Store's answer was
-- saved in the last 12 hours, so its delete date is the Store's current one.
SELECT a.*, tn.name, (a.updated_at > now() - interval '12 hours')::bool AS fresh
FROM shared_org_access a
JOIN tenants tn ON tn.id = a.tenant_id AND tn.status = 'approved'
WHERE (a.state IN ('trial', 'expired') AND a.license_ends_at IS NULL AND a.access_ends_at IS NOT NULL AND a.trial_notice <> 'ended')
   OR (a.state IN ('active', 'expired') AND a.license_ends_at IS NOT NULL AND a.license_notice <> 'ended')
   OR a.delete_at IS NOT NULL;

-- name: MarkUnlistedSharedOrgs :exec
-- Internal: the Store's answer leaves out an organization that has no access
-- any more (a trial past its delete date): a trial or active one becomes
-- expired, and the answer counts as today's, so its delete date holds. A row
-- saved after the report was sent (a sign-up meanwhile) is not in the answer yet.
UPDATE shared_org_access
SET state = CASE WHEN state IN ('trial', 'active') THEN 'expired' ELSE state END, updated_at = now()
WHERE NOT (tenant_id = ANY(@listed::bigint[])) AND updated_at < @asked_at;

-- name: SharesOrganizations :one
-- Internal: the server shares its organizations: at least one has the
-- store's answer of its own.
SELECT EXISTS (SELECT 1 FROM shared_org_access)::bool;

-- name: ApproveWaitingSharedTenant :execrows
-- Internal: the Store lets a waiting organization work (its company bought
-- after its trial was refused, or its trial started after the sign-up), so it
-- no longer waits for approval. 1 when it waited.
UPDATE tenants SET status = 'approved' WHERE id = @id AND status = 'pending';

-- name: SetSignupTrialWaits :exec
-- The trial of a new organization waits for an owner or admin to start it, or
-- no longer does: the Store answered. The organization ticked the papers.
UPDATE hosted_papers_acceptances SET trial_waits = @waits WHERE tenant_id = @tenant_id;

-- name: SignupTrialWaits :one
-- Whether the new organization waits for an owner or admin to start its trial.
SELECT EXISTS (
    SELECT 1 FROM tenants t JOIN hosted_papers_acceptances h ON h.tenant_id = t.id
    WHERE t.id = @tenant_id AND t.status = 'pending' AND h.trial_waits
)::bool;

-- name: ListSignupsToRetry :many
-- Internal: customer organizations that wait for approval, whose creator
-- ticked the papers at sign-up, and that have no Store answer (the Store
-- call at sign-up failed) or one that lets them work (the trial started,
-- the approval did not). started: the Store's answer is saved. Only sign-ups
-- older than 5 minutes, so a sign-up still waiting for its own Store call
-- is left alone. One with no answer also only until it is 7 days old, so one
-- the Store never answers stops being asked; newest first, so old ones never hold back new ones. One
-- whose trial waits for its owner's click is never asked for, only approved
-- when its trial already runs.
SELECT t.id, t.name, t.domain, h.papers, h.accepted_at, (a.tenant_id IS NOT NULL)::boolean AS started
FROM tenants t
JOIN hosted_papers_acceptances h ON h.tenant_id = t.id
LEFT JOIN shared_org_access a ON a.tenant_id = t.id
WHERE t.status = 'pending' AND t.kind = 'customer' AND t.test_of IS NULL
  AND (NOT h.trial_waits OR a.state IN ('trial', 'active'))
  AND t.created_at < now() - interval '5 minutes'
  AND (a.tenant_id IS NOT NULL OR t.created_at > now() - interval '7 days')
  AND (a.tenant_id IS NULL OR a.state IN ('trial', 'active'))
ORDER BY t.id DESC
LIMIT @max;

-- name: SetSharedTrialNotice :exec
-- Internal: the trial email @notice went to the organization's admins.
UPDATE shared_org_access SET trial_notice = @notice::text WHERE tenant_id = @tenant_id;

-- name: SetSharedLicenseNotice :exec
-- Internal: the license email @notice went to the organization's admins.
UPDATE shared_org_access SET license_notice = @notice::text WHERE tenant_id = @tenant_id;

-- name: SetSharedDeleteWarned :exec
-- Internal: the admins were told the organization's data goes on delete_at.
UPDATE shared_org_access SET delete_warned_at = now() WHERE tenant_id = @tenant_id;

-- name: ListTenantAdminEmails :many
-- Internal: the email addresses of an organization's owners and admins with an
-- active membership, for a trial or delete email.
SELECT u.email
FROM memberships m JOIN users u ON u.id = m.user_id
WHERE m.tenant_id = @tenant_id AND m.role IN ('owner', 'admin') AND m.disabled_at IS NULL AND u.is_active
ORDER BY u.email;

-- name: GetOrgStoreAccess :one
-- Internal: the Store's newest answer that decides whether the organization
-- may run integrations from the Store, on a server we host and share; a
-- vendor org follows its client, a test organization its organization. No
-- row: the server's own access decides.
SELECT a.state, a.access_ends_at
FROM tenants t
JOIN shared_org_access a ON a.tenant_id = COALESCE(t.client_tenant_id, t.test_of, t.id)
WHERE t.id = @tenant_id;

-- name: ReplaceSharedTrialsWaiting :exec
-- Internal: the organizations whose trial, given by staff in the Store,
-- waits for an owner or admin to start it; each report's answer on a server
-- we host and share replaces the list, and an empty one clears it. Only
-- customer organizations, never a test one or one being deleted.
WITH gone AS (
    DELETE FROM shared_trial_waiting WHERE NOT (tenant_id = ANY(@waiting::bigint[]))
)
INSERT INTO shared_trial_waiting (tenant_id)
SELECT tn.id FROM tenants tn
WHERE tn.id = ANY(@waiting::bigint[]) AND tn.kind = 'customer' AND tn.test_of IS NULL AND tn.status <> 'deleting'
ON CONFLICT (tenant_id) DO NOTHING;

-- name: SharedTrialReady :one
-- The organization's trial waits (a mark and no Store state yet; a mark an
-- answer puts back after the start does not count) and it accepted the
-- Store Terms: an owner or admin may start it.
SELECT EXISTS (
    SELECT 1 FROM shared_trial_waiting w
    WHERE w.tenant_id = @tenant_id
      AND NOT EXISTS (SELECT 1 FROM shared_org_access o WHERE o.tenant_id = w.tenant_id)
      AND EXISTS (SELECT 1 FROM store_terms_acceptances a WHERE a.tenant_id = w.tenant_id)
)::bool;

-- name: DeleteSharedTrialWaiting :exec
-- The organization's waiting trial started, or the Store refused to start it.
DELETE FROM shared_trial_waiting WHERE tenant_id = @tenant_id;

-- name: ListReportOrganizationIDs :many
-- Internal: the organizations a Store report lists (ListReportOrganizations).
SELECT id FROM tenants WHERE kind = 'customer' AND status = 'approved' ORDER BY id;

-- name: ListDeletedOrganizations :many
-- Internal: those of @ids, organizations the Store has a record of, that are
-- gone here or being deleted.
SELECT r.id::bigint AS id FROM unnest(@ids::bigint[]) AS r(id)
WHERE NOT EXISTS (SELECT 1 FROM tenants tn WHERE tn.id = r.id AND tn.status <> 'deleting');
