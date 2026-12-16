-- name: LockEmailChangeMembers :many
-- The rows an email change reads, locked: in every org of @user_id where a
-- member can be disabled (a customer org, a vendor org with its client), the
-- person's own membership and every enabled admin or owner. Rows come in
-- (org, user) order, so a member change in one of these orgs, which locks in
-- user order, waits for this one or this one waits for it.
SELECT m.tenant_id, t.name AS tenant_name, t.kind AS tenant_kind,
       m.user_id, m.role, m.disabled_at, m.disabled_reason, u.is_active AS active_user
FROM memberships m
JOIN users u ON u.id = m.user_id
JOIN tenants t ON t.id = m.tenant_id
WHERE m.tenant_id IN (SELECT own.tenant_id FROM memberships own WHERE own.user_id = @user_id)
  AND t.status <> 'deleting'
  AND (t.kind = 'customer' OR (t.kind = 'vendor' AND t.client_tenant_id IS NOT NULL))
  AND (m.user_id = @user_id OR (m.role IN ('admin', 'owner') AND m.disabled_at IS NULL))
ORDER BY m.tenant_id, m.user_id
FOR UPDATE OF m;

-- name: LockActiveUser :one
-- An active account, locked while its email changes or an admin turns its
-- two-step sign-in off; a new membership of the person waits too. ErrNoRows:
-- gone or deactivated.
SELECT * FROM users WHERE id = $1 AND is_active = true FOR UPDATE;

-- name: SetUserEmail :exec
-- The person proved @email is theirs. Sessions issued before
-- @email_changed_at end (auth.Middleware). A name that is just the old email
-- (an account made without a name) follows it, so no list keeps showing the
-- old address as the person's name.
UPDATE users
SET email = @email, email_changed_at = @email_changed_at,
    name = CASE WHEN name = email THEN @email ELSE name END
WHERE id = @id;

-- name: DisableMembershipsForEmailChange :execrows
-- The email change turns off the person's enabled memberships in
-- @tenant_ids until someone there enables them. A membership already
-- disabled keeps its reason and date.
UPDATE memberships
SET disabled_at = now(), disabled_reason = 'email_changed', previous_email = @previous_email,
    inactivity_warned_at = NULL, inactivity_warning_claimed_at = NULL
WHERE user_id = @user_id AND tenant_id = ANY(@tenant_ids::bigint[]) AND disabled_at IS NULL;

-- name: CreateEmailChangeToken :one
INSERT INTO email_change_tokens (user_id, new_email, token_hash, expires_at)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetValidEmailChangeToken :one
-- A presented email-change link: unused, unexpired, its user active.
-- ErrNoRows: one flat error to the client.
SELECT ect.id, ect.user_id, ect.new_email
FROM email_change_tokens ect
JOIN users u ON u.id = ect.user_id
WHERE ect.token_hash = $1
  AND ect.used_at IS NULL
  AND ect.expires_at > now()
  AND u.is_active = true;

-- name: DeleteEmailChangeTokensForUser :exec
-- A new request, or the change itself, ends every earlier link: one live
-- link per user at most.
DELETE FROM email_change_tokens WHERE user_id = $1;

-- name: ListActiveUsersByIDs :many
-- The people told about an email change.
SELECT id, email, name FROM users WHERE id = ANY(@ids::bigint[]) AND is_active = true ORDER BY id;
