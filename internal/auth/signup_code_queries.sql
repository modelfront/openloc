-- Sign-up with an emailed code. Every query is keyed by the address or its
-- domain: a sign-up belongs to no tenant yet.

-- name: UpsertSignupCode :execrows
-- Internal: stores the newest sign-up request for @email. An older one is
-- replaced only after @wait_seconds, and a locked one (@max_failures wrong
-- codes) only once it has expired. 0 rows: not yet.
INSERT INTO signup_codes (email, code_hash, request_hash, password_hash, name, expires_at)
VALUES (@email, @code_hash, @request_hash, @password_hash, @name, @expires_at)
ON CONFLICT (email) DO UPDATE
SET code_hash = EXCLUDED.code_hash,
    request_hash = EXCLUDED.request_hash,
    password_hash = EXCLUDED.password_hash,
    name = EXCLUDED.name,
    failed_attempts = 0,
    expires_at = EXCLUDED.expires_at,
    created_at = now()
WHERE signup_codes.created_at < now() - make_interval(secs => @wait_seconds::int)
  AND (signup_codes.failed_attempts < @max_failures::int OR signup_codes.expires_at < now());

-- name: DeleteExpiredSignupCodes :execrows
-- Internal: clears sign-ups whose code ran out.
DELETE FROM signup_codes WHERE expires_at < now();

-- name: GetSignupCodeForUpdate :one
-- Internal: the waiting sign-up of @email, locked while its code is checked.
SELECT * FROM signup_codes WHERE email = @email FOR UPDATE;

-- name: RecordSignupCodeFailure :one
-- Internal: counts one wrong code for the sign-up.
UPDATE signup_codes SET failed_attempts = failed_attempts + 1
WHERE id = @id
RETURNING failed_attempts;

-- name: DeleteSignupCode :exec
-- Internal: ends a sign-up: used or expired.
DELETE FROM signup_codes WHERE id = @id;

-- name: InsertSignupCodeFailure :exec
-- Internal: one wrong code for an address at @domain.
INSERT INTO signup_code_failures (domain) VALUES (@domain);

-- name: LockSignupDomain :exec
-- Internal: serializes, until the transaction ends, the verifies of
-- addresses at @domain, so the per-domain count of wrong codes holds under
-- parallel requests.
SELECT pg_advisory_xact_lock(hashtext('signup-domain:' || @domain::text));

-- name: CountSignupCodeFailures :one
-- Internal: the wrong codes for addresses at @domain since @since.
SELECT count(*) FROM signup_code_failures
WHERE domain = @domain AND created_at >= @since;

-- name: DeleteOldSignupCodeFailures :execrows
-- Internal: clears wrong codes older than @before.
DELETE FROM signup_code_failures WHERE created_at < @before;
