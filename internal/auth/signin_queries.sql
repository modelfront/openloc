-- Sign-in rules and two-step sign-in.

-- name: GetSignInRequirements :one
-- The requirements of the sign-in rules that cover @user_id in @tenant_id
-- (see the sign_in_requirements function).
SELECT sign_in_requirements(@tenant_id::bigint, @user_id::bigint)::text[] AS requirements;

-- name: ListSignInRules :many
-- An organization's sign-in rules, with the vendor org's name on a vendor
-- rule. Scoped by the organization's tenant id.
SELECT r.id, r.scope, r.vendor_tenant_id, v.name AS vendor_name, r.requirement, r.updated_at
FROM sign_in_rules r
LEFT JOIN tenants v ON v.id = r.vendor_tenant_id
WHERE r.tenant_id = @tenant_id AND r.deleted_at IS NULL
ORDER BY CASE r.scope WHEN 'org' THEN 0 WHEN 'team' THEN 1 WHEN 'customers' THEN 2 ELSE 3 END, v.name, r.id;

-- name: UpsertSignInRule :one
-- Sets the rule for one scope. A vendor rule needs a vendor org of this
-- organization: no row otherwise.
INSERT INTO sign_in_rules (tenant_id, scope, vendor_tenant_id, requirement, created_by)
SELECT @tenant_id, @scope, sqlc.narg('vendor_tenant_id')::bigint, @requirement, @created_by
WHERE sqlc.narg('vendor_tenant_id')::bigint IS NULL
   OR EXISTS (SELECT 1 FROM tenants v
              WHERE v.id = sqlc.narg('vendor_tenant_id')::bigint
                AND v.client_tenant_id = @tenant_id AND v.kind = 'vendor')
ON CONFLICT (tenant_id, scope, COALESCE(vendor_tenant_id, 0)) WHERE deleted_at IS NULL
DO UPDATE SET requirement = EXCLUDED.requirement, updated_at = now()
RETURNING id;

-- name: DeleteSignInRule :execrows
-- Removes the rule for one scope (soft delete). Scoped by tenant id.
UPDATE sign_in_rules SET deleted_at = now()
WHERE tenant_id = @tenant_id AND scope = @scope
  AND COALESCE(vendor_tenant_id, 0) = COALESCE(sqlc.narg('vendor_tenant_id')::bigint, 0)
  AND deleted_at IS NULL;

-- name: SetTOTPPending :exec
-- Starts (or restarts) a two-step sign-in setup.
UPDATE users SET totp_pending_secret_encrypted = @secret WHERE id = @id;

-- name: EnableTOTP :one
-- Confirms the pending setup with the step of its first code. No row when no
-- setup is pending.
UPDATE users
SET totp_secret_encrypted = totp_pending_secret_encrypted,
    totp_pending_secret_encrypted = NULL,
    totp_enabled_at = now(),
    totp_last_step = @step,
    totp_failed_attempts = 0,
    totp_locked_until = NULL
WHERE id = @id AND totp_pending_secret_encrypted IS NOT NULL
RETURNING id;

-- name: DisableTOTP :exec
UPDATE users
SET totp_secret_encrypted = NULL, totp_pending_secret_encrypted = NULL,
    totp_enabled_at = NULL, totp_last_step = 0,
    totp_failed_attempts = 0, totp_locked_until = NULL
WHERE id = @id;

-- name: ClaimTOTPStep :one
-- Records that a code for @step was accepted. No row when a code for this
-- step or a later one was accepted already, so a code works only once.
UPDATE users SET totp_last_step = @step
WHERE id = @id AND totp_enabled_at IS NOT NULL AND totp_last_step < @step
RETURNING id;

-- name: ClaimTOTPAttempt :one
-- Takes one code attempt before the code is checked, in one step, so
-- parallel requests cannot all pass a lock check: it counts as wrong until a
-- right code resets the count (ResetTOTPFailures). From the fifth in a row,
-- codes are refused for 15 minutes, doubling with each further one, at most
-- a day (the exponent is capped so the interval never overflows). No
-- row while locked. Answers the count this attempt made and the lock before
-- it, for ReleaseTOTPAttempt.
UPDATE users u
SET totp_failed_attempts = u.totp_failed_attempts + 1,
    totp_locked_until = CASE WHEN u.totp_failed_attempts + 1 >= 5
        THEN now() + LEAST(interval '15 minutes' * power(2, LEAST(u.totp_failed_attempts + 1 - 5, 7)), interval '24 hours')
        ELSE u.totp_locked_until END
FROM (SELECT p.id, p.totp_locked_until FROM users p WHERE p.id = @id FOR UPDATE) prev
WHERE u.id = prev.id AND (prev.totp_locked_until IS NULL OR prev.totp_locked_until <= now())
RETURNING u.totp_failed_attempts AS claimed, prev.totp_locked_until AS prev_locked_until;

-- name: ReleaseTOTPAttempt :exec
-- Gives back an attempt whose check failed on the server's side (a database
-- or decrypt error, a dropped connection): it was no wrong code. With no
-- other attempt since (the count is still the one it made), the lock goes
-- back to what it was before; otherwise a lock the others set stays.
UPDATE users
SET totp_failed_attempts = GREATEST(totp_failed_attempts - 1, 0),
    totp_locked_until = CASE WHEN totp_failed_attempts = @claimed::int
        THEN sqlc.narg('prev_locked_until')::timestamptz ELSE totp_locked_until END
WHERE id = @id;

-- name: ResetTOTPFailures :exec
-- A right code: the count of wrong ones starts again.
UPDATE users SET totp_failed_attempts = 0, totp_locked_until = NULL
WHERE id = @id AND (totp_failed_attempts <> 0 OR totp_locked_until IS NOT NULL);

-- name: DeleteRecoveryCodes :exec
DELETE FROM user_recovery_codes WHERE user_id = @user_id;

-- name: InsertRecoveryCodes :exec
INSERT INTO user_recovery_codes (user_id, code_hash)
SELECT @user_id, unnest(@code_hashes::text[]);

-- name: UseRecoveryCode :one
-- Spends one unused backup code. No row when it does not match one.
UPDATE user_recovery_codes SET used_at = now()
WHERE user_id = @user_id AND code_hash = @code_hash AND used_at IS NULL
RETURNING id;

-- name: CountUnusedRecoveryCodes :one
SELECT count(*) FROM user_recovery_codes WHERE user_id = @user_id AND used_at IS NULL;

-- name: HasOtherMembership :one
-- Whether @user_id has a membership in any organization but @tenant_id, a
-- disabled one included. The test organization of @tenant_id has the same
-- people and is not another organization.
SELECT EXISTS (
  SELECT 1 FROM memberships m
  JOIN tenants t ON t.id = m.tenant_id
  WHERE m.user_id = @user_id AND m.tenant_id <> @tenant_id
    AND t.test_of IS DISTINCT FROM @tenant_id::bigint
);

-- name: ListTwoStepRequiringOrgs :many
-- The organizations whose sign-in rules ask @user_id for two-step sign-in
-- (requirement '2fa'), among the user's memberships, for turning it off. A
-- test organization has its organization's rules and name: left out.
SELECT t.id, t.name
FROM memberships m
JOIN tenants t ON t.id = m.tenant_id
WHERE m.user_id = @user_id AND m.disabled_at IS NULL AND t.test_of IS NULL
  AND '2fa' = ANY(sign_in_requirements(t.id, @user_id::bigint))
ORDER BY t.name;

-- name: ListMembersRequiring :many
-- The active members of @tenant_id and of its vendor orgs whose sign-in
-- rules include @requirement, each once. needs_setup: two-step sign-in is off
-- and they can sign in with a password; someone with no password signs in
-- with Google or Microsoft, which already meets a 2fa rule. For the preview
-- of a rule, before and after a trial save that is rolled back.
SELECT DISTINCT u.id, (u.totp_enabled_at IS NULL AND u.password_hash IS NOT NULL)::bool AS needs_setup
FROM memberships m
JOIN users u ON u.id = m.user_id AND u.is_active
JOIN tenants t ON t.id = m.tenant_id
WHERE m.disabled_at IS NULL
  AND (t.id = @tenant_id OR (t.client_tenant_id = @tenant_id AND t.kind = 'vendor'))
  AND @requirement::text = ANY(sign_in_requirements(t.id, u.id));
