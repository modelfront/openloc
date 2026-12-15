-- name: DisableVendorOrg :one
-- A client turns one of its own vendor orgs off: Disabled (for cause, with a
-- reason) or Archived (the relationship ended). Turning it off twice keeps
-- the first date; the kind and the note are the latest. A hold ends with it:
-- the work status goes back to the one before the hold.
-- Scoped by the client through the vendor's link; ErrNoRows: not a vendor of
-- this client.
UPDATE tenants
SET vendor_disabled_at = COALESCE(vendor_disabled_at, now()),
    vendor_disabled_kind = @kind, vendor_status_note = sqlc.narg('note'),
    vendor_work_status = CASE WHEN vendor_work_status = 'on_hold'
        THEN COALESCE(vendor_status_before_hold, 'active') ELSE vendor_work_status END,
    vendor_on_hold_until = NULL, vendor_status_before_hold = NULL
WHERE id = @vendor_tenant_id AND client_tenant_id = @client_tenant_id AND kind = 'vendor'
RETURNING id, name;

-- name: SetVendorWorkStatus :one
-- A client sets one of its vendor orgs to Testing, Active or On hold, which
-- also turns it back on when it was off. Going on hold remembers the status
-- before it (a hold that only changes its end keeps it); any other status
-- forgets the hold. Returns the status before the change. Scoped by
-- the client; ErrNoRows: not a vendor of this client.
UPDATE tenants t
SET vendor_disabled_at = NULL, vendor_disabled_kind = NULL,
    vendor_work_status = @work_status,
    vendor_on_hold_until = CASE WHEN @work_status = 'on_hold' THEN sqlc.narg('on_hold_until')::timestamptz END,
    vendor_status_before_hold = CASE WHEN @work_status <> 'on_hold' THEN NULL
        WHEN old.vendor_work_status = 'on_hold' THEN old.vendor_status_before_hold
        ELSE old.vendor_work_status END,
    vendor_status_note = sqlc.narg('note')
FROM tenants old
WHERE old.id = t.id AND t.id = @vendor_tenant_id AND t.client_tenant_id = @client_tenant_id AND t.kind = 'vendor'
RETURNING t.id, t.name, old.vendor_work_status AS previous_work_status, (old.vendor_disabled_at IS NOT NULL)::bool AS was_disabled;

-- name: RestartVendorIdleClocks :exec
-- Internal: the caller checked the vendor org. Its hold ended by hand: the
-- 90 days without use count again from now for its enabled people, as if each
-- had just used it, so nobody is warned for the time the hold lasted.
UPDATE memberships
SET last_active_at = now(), inactivity_warned_at = NULL, inactivity_warning_claimed_at = NULL
WHERE tenant_id = @vendor_tenant_id AND disabled_at IS NULL;

-- name: ListDueVendorHolds :many
-- Internal: the hold sweep. Vendor orgs whose hold has ended and that are
-- still on, with their client: each is then disabled (DisableVendorOrgHoldEnded).
-- A page starts after (@after_until, @after_id), the last row of the one
-- before, so rows that failed to end never fill a page again.
SELECT id, client_tenant_id::bigint AS client_tenant_id, vendor_on_hold_until::timestamptz AS on_hold_until
FROM tenants
WHERE kind = 'vendor' AND vendor_work_status = 'on_hold' AND vendor_disabled_at IS NULL
  AND vendor_on_hold_until IS NOT NULL AND vendor_on_hold_until <= now()
  AND (vendor_on_hold_until, id) > (@after_until::timestamptz, @after_id::bigint)
ORDER BY vendor_on_hold_until, id
LIMIT @lim;

-- name: DisableVendorOrgHoldEnded :one
-- Internal: the hold sweep, for a vendor org ListDueVendorHolds named. Its
-- hold ended: it is disabled, with no note, and its work status goes back to
-- the one before the hold. Only while it is still on hold and due, so a
-- status set at the same moment wins. ErrNoRows: not due any more.
UPDATE tenants
SET vendor_disabled_at = now(), vendor_disabled_kind = 'disabled', vendor_status_note = NULL,
    vendor_work_status = COALESCE(vendor_status_before_hold, 'active'),
    vendor_on_hold_until = NULL, vendor_status_before_hold = NULL
WHERE id = @vendor_tenant_id AND client_tenant_id = @client_tenant_id AND kind = 'vendor'
  AND vendor_work_status = 'on_hold' AND vendor_disabled_at IS NULL
  AND vendor_on_hold_until IS NOT NULL AND vendor_on_hold_until <= now()
RETURNING id, name;

-- name: ListDueMemberHolds :many
-- Internal: the hold sweep. Vendor org members whose hold has ended and who
-- are still enabled, with the vendor's client: each is then disabled
-- (DisableMembershipHoldEnded). Leaves out the org's last enabled admin, who
-- stays on hold until another admin is enabled. Paged as ListDueVendorHolds.
SELECT m.id, m.tenant_id, m.user_id, t.client_tenant_id::bigint AS client_tenant_id, m.on_hold_until::timestamptz AS on_hold_until
FROM memberships m
JOIN tenants t ON t.id = m.tenant_id AND t.kind = 'vendor'
WHERE m.work_status = 'on_hold' AND m.disabled_at IS NULL
  AND m.on_hold_until IS NOT NULL AND m.on_hold_until <= now()
  AND (m.role NOT IN ('admin', 'owner') OR EXISTS (
    SELECT 1 FROM memberships o JOIN users u ON u.id = o.user_id
    WHERE o.tenant_id = m.tenant_id AND o.user_id <> m.user_id
      AND o.role IN ('admin', 'owner') AND o.disabled_at IS NULL AND u.is_active))
  AND (m.on_hold_until, m.id) > (@after_until::timestamptz, @after_id::bigint)
ORDER BY m.on_hold_until, m.id
LIMIT @lim;

-- name: DisableMembershipHoldEnded :one
-- Internal: the hold sweep, for a member ListDueMemberHolds named. Their hold
-- ended: the membership is disabled ('offboarded', so only the vendor enables
-- it), with no note, and the work status goes back to the one before the
-- hold. Only while still on hold and due. ErrNoRows: not due any more.
UPDATE memberships
SET disabled_at = now(), disabled_reason = 'offboarded', status_note = NULL,
    work_status = COALESCE(status_before_hold, 'active'),
    on_hold_until = NULL, status_before_hold = NULL,
    inactivity_warned_at = NULL, inactivity_warning_claimed_at = NULL
WHERE tenant_id = @tenant_id AND user_id = @user_id
  AND work_status = 'on_hold' AND disabled_at IS NULL
  AND on_hold_until IS NOT NULL AND on_hold_until <= now()
RETURNING user_id;

-- name: ReturnVendorOrgTasks :many
-- A client turned a vendor org off (by hand or when its hold ended): every
-- open task the vendor had in the client's projects, queued, given to one of
-- its people or handed in, comes back to the client with nobody on it. The hand-in ends with the change
-- (jsa_end_vendor_handin). Done tasks keep the vendor. Returns each task's
-- project and job, for History and the holds.
UPDATE job_step_assignments jsa
SET vendor_tenant_id = NULL, assigned_to = NULL
FROM jobs j, files f, projects p
WHERE jsa.vendor_tenant_id = @vendor_tenant_id AND jsa.status IN ('pending', 'in_progress')
  AND j.id = jsa.job_id AND f.id = j.file_id AND p.id = f.project_id
  AND p.tenant_id = @client_tenant_id
RETURNING jsa.id, jsa.job_id, p.id AS project_id;

-- name: ClearVendorStepDefaults :execrows
-- A client turned a vendor org off: no step of the client's projects and
-- templates names it as its default vendor any more.
UPDATE workflow_steps ws SET default_vendor_tenant_id = NULL
FROM settings_profiles sp
WHERE sp.id = ws.settings_profile_id AND sp.tenant_id = @client_tenant_id
  AND ws.default_vendor_tenant_id = @vendor_tenant_id;

-- name: ReleaseVendorOrgHolds :exec
-- A client turned a vendor org off: the vendor's people let go of the
-- segments they hold in the client's jobs that came back (@job_ids). A hold
-- on another job is one a person took as a member of the client itself.
DELETE FROM translation_holds h
USING memberships m
WHERE h.tenant_id = @client_tenant_id AND h.job_id = ANY(@job_ids::bigint[])
  AND m.tenant_id = @vendor_tenant_id AND m.user_id = h.user_id;
