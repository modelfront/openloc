-- name: ClaimInactivityWarnings :many
-- Internal: the inactivity sweep. Claims, and returns, the enabled vendor org
-- memberships unused since @unused_since that have no warning yet and no live
-- claim (one made after @claims_expire_before). A vendor org, or one whose
-- client, is not approved, or that its client disabled, is left alone: its
-- people cannot use it, so signing in would not help them. A vendor org or
-- member on hold is left alone too: the absence is planned. The warning itself is set only once the email went
-- out (MarkInactivityWarned); a claim whose email never did simply expires.
WITH due AS (
  SELECT m.id FROM memberships m
  JOIN tenants t ON t.id = m.tenant_id AND t.kind = 'vendor' AND t.status = 'approved' AND t.vendor_disabled_at IS NULL
    AND t.vendor_work_status <> 'on_hold'
  JOIN tenants c ON c.id = t.client_tenant_id AND c.status = 'approved'
  JOIN users u ON u.id = m.user_id AND u.is_active
  WHERE m.disabled_at IS NULL AND m.work_status <> 'on_hold' AND m.inactivity_warned_at IS NULL
    AND (m.inactivity_warning_claimed_at IS NULL OR m.inactivity_warning_claimed_at < @claims_expire_before::timestamptz)
    AND m.last_active_at < @unused_since::timestamptz
  ORDER BY m.last_active_at, m.id
  LIMIT @lim
  FOR UPDATE OF m SKIP LOCKED
)
UPDATE memberships m SET inactivity_warning_claimed_at = now()
FROM due, tenants t, users u
WHERE m.id = due.id AND t.id = m.tenant_id AND u.id = m.user_id
RETURNING m.id, m.tenant_id, m.user_id, m.last_active_at, u.email, u.name, t.name AS tenant_name;

-- name: MarkInactivityWarned :exec
-- Internal: the warning email went out; its days start now. Only while the
-- claim holds: a use of the org (or an enable) while the email was on its way
-- withdrew it, and their new days count without a warning.
UPDATE memberships SET inactivity_warned_at = now(), inactivity_warning_claimed_at = NULL
WHERE id = $1 AND inactivity_warning_claimed_at IS NOT NULL AND inactivity_warned_at IS NULL;

-- name: ReleaseInactivityClaims :exec
-- Internal: claims whose email was not sent (it failed, or the sweep stopped
-- first), so the next sweep tries again without waiting for them to expire.
UPDATE memberships SET inactivity_warning_claimed_at = NULL WHERE id = ANY(@ids::bigint[]);

-- name: WithdrawUnusableVendorWarnings :execrows
-- Internal: the inactivity sweep. A warning sent to someone whose vendor org
-- or its client is not approved, or whose client disabled the vendor org, is
-- withdrawn: its days run while the person
-- cannot sign in. So is one to someone on hold, or whose vendor org is: the
-- absence is planned. They are warned afresh, with full days, once it is usable.
UPDATE memberships m SET inactivity_warned_at = NULL, inactivity_warning_claimed_at = NULL
FROM tenants t
LEFT JOIN tenants c ON c.id = t.client_tenant_id
WHERE t.id = m.tenant_id AND t.kind = 'vendor'
  AND (m.inactivity_warned_at IS NOT NULL OR m.inactivity_warning_claimed_at IS NOT NULL) AND m.disabled_at IS NULL
  AND (t.status <> 'approved' OR c.status IS DISTINCT FROM 'approved' OR t.vendor_disabled_at IS NOT NULL
       OR t.vendor_work_status = 'on_hold' OR m.work_status = 'on_hold');

-- name: DisableInactiveVendorMemberships :many
-- Internal: the inactivity sweep. Disables up to @lim vendor org memberships
-- unused since @unused_since whose warning went out before @warned_before,
-- so nobody is disabled without a warning first, nor while their vendor org
-- or its client is not usable. Returns what releasing their work needs.
UPDATE memberships m SET disabled_at = now(), disabled_reason = 'inactive'
FROM tenants t
WHERE t.id = m.tenant_id AND m.id IN (
  SELECT dm.id FROM memberships dm
  JOIN tenants dt ON dt.id = dm.tenant_id AND dt.kind = 'vendor' AND dt.status = 'approved' AND dt.vendor_disabled_at IS NULL
    AND dt.vendor_work_status <> 'on_hold'
  JOIN tenants c ON c.id = dt.client_tenant_id AND c.status = 'approved'
  WHERE dm.disabled_at IS NULL AND dm.work_status <> 'on_hold'
    AND dm.last_active_at < @unused_since::timestamptz
    AND dm.inactivity_warned_at < @warned_before::timestamptz
  ORDER BY dm.id
  LIMIT @lim
  FOR UPDATE OF dm SKIP LOCKED
)
RETURNING m.tenant_id, m.user_id, t.client_tenant_id;

-- name: SeedMembershipIdle :exec
-- Internal: the seed. Dates a membership's last use, warning and disable, to
-- show the inactivity rules on demo data.
UPDATE memberships
SET last_active_at = @last_active_at::timestamptz,
    inactivity_warned_at = sqlc.narg('warned_at')::timestamptz,
    disabled_at = sqlc.narg('disabled_at')::timestamptz,
    disabled_reason = CASE WHEN sqlc.narg('disabled_at')::timestamptz IS NULL THEN NULL ELSE 'inactive' END
WHERE tenant_id = @tenant_id AND user_id = @user_id;
