-- OAuth 2.1 authorization server. Codes and tokens are
-- stored hashed; every lookup is by hash. Tenant scoping on the connections
-- listing is direct (user_id + tenant_id are columns).

-- name: CreateOAuthClient :one
INSERT INTO oauth_clients (id, kind, name, redirect_uris, metadata_fetched_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (id) DO UPDATE
  SET name = EXCLUDED.name,
      redirect_uris = EXCLUDED.redirect_uris,
      metadata_fetched_at = EXCLUDED.metadata_fetched_at
RETURNING id, kind, name, redirect_uris, created_at, metadata_fetched_at;

-- name: GetOAuthClient :one
SELECT id, kind, name, redirect_uris, created_at, metadata_fetched_at
FROM oauth_clients WHERE id = $1;

-- name: CreateOAuthCode :execrows
-- Stores a code unless the user's password or email changed after the
-- approving session began (granted_at: that session's issue time, whole
-- seconds, on the same clock as password_changed_at and email_changed_at). The
-- row lock makes a password reset or an email change in progress finish first.
-- 0 rows: the session is older than the change.
WITH holder AS (
  SELECT u.id FROM users u
  WHERE u.id = sqlc.arg(user_id)::bigint
    AND (u.password_changed_at IS NULL
         OR date_trunc('second', u.password_changed_at) <= sqlc.arg(granted_at)::timestamptz)
    AND (u.email_changed_at IS NULL
         OR date_trunc('second', u.email_changed_at) <= sqlc.arg(granted_at)::timestamptz)
  FOR SHARE
)
INSERT INTO oauth_auth_codes
  (code_hash, client_id, user_id, tenant_id, scope, redirect_uri, code_challenge, resource, expires_at, granted_at)
SELECT sqlc.arg(code_hash)::text, sqlc.arg(client_id)::text, holder.id, sqlc.arg(tenant_id)::bigint, sqlc.arg(scope)::text,
       sqlc.arg(redirect_uri)::text, sqlc.arg(code_challenge)::text, sqlc.arg(resource)::text,
       sqlc.arg(expires_at)::timestamptz, sqlc.arg(granted_at)::timestamptz
FROM holder;

-- name: ConsumeOAuthCode :one
-- Single-use: the DELETE is the redemption; a second redemption finds nothing.
DELETE FROM oauth_auth_codes WHERE code_hash = $1
RETURNING code_hash, client_id, user_id, tenant_id, scope, redirect_uri, code_challenge, resource, expires_at, granted_at;

-- name: DeleteExpiredOAuthCodes :execrows
-- Internal: hygiene sweep, no tenant scoping needed (codes are opaque hashes).
DELETE FROM oauth_auth_codes WHERE expires_at < now();

-- name: CreateOAuthToken :one
-- Mints a pair unless the user's password or email changed after the grant
-- began (granted_at: the approving session's issue time, carried by the code
-- and by every pair of the family). The row lock makes a password reset or an
-- email change in progress finish first, so its revoke and this insert cannot
-- pass each other. No row: the grant is older than the change.
WITH holder AS (
  SELECT u.id FROM users u
  WHERE u.id = sqlc.arg(user_id)::bigint
    AND (u.password_changed_at IS NULL
         OR date_trunc('second', u.password_changed_at) <= sqlc.arg(granted_at)::timestamptz)
    AND (u.email_changed_at IS NULL
         OR date_trunc('second', u.email_changed_at) <= sqlc.arg(granted_at)::timestamptz)
  FOR SHARE
)
INSERT INTO oauth_tokens
  (family_id, client_id, user_id, tenant_id, scope, access_token_hash, refresh_token_hash, access_expires_at, refresh_expires_at, granted_at)
SELECT sqlc.arg(family_id)::uuid, sqlc.arg(client_id)::text, holder.id, sqlc.arg(tenant_id)::bigint, sqlc.arg(scope)::text,
       sqlc.arg(access_token_hash)::text, sqlc.arg(refresh_token_hash)::text,
       sqlc.arg(access_expires_at)::timestamptz, sqlc.arg(refresh_expires_at)::timestamptz,
       sqlc.arg(granted_at)::timestamptz
FROM holder
RETURNING id, family_id;

-- name: GetOAuthTokenByAccessHash :one
SELECT t.id, t.family_id, t.client_id, t.user_id, t.tenant_id, t.scope,
       t.access_expires_at, t.refresh_expires_at, t.revoked_at, t.last_used_at,
       c.name AS client_name
FROM oauth_tokens t
JOIN oauth_clients c ON c.id = t.client_id
WHERE t.access_token_hash = $1;

-- name: GetOAuthTokenByRefreshHash :one
SELECT id, family_id, client_id, user_id, tenant_id, scope,
       access_expires_at, refresh_expires_at, revoked_at, granted_at
FROM oauth_tokens WHERE refresh_token_hash = $1;

-- name: RevokeOAuthToken :execrows
-- 0 rows: the token was revoked since it was read (a second rotation, or a
-- password reset), so the caller mints nothing.
UPDATE oauth_tokens SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL;

-- name: RevokeOAuthTokenFamily :execrows
UPDATE oauth_tokens SET revoked_at = now() WHERE family_id = $1 AND revoked_at IS NULL;

-- name: TouchOAuthToken :exec
UPDATE oauth_tokens SET last_used_at = now() WHERE id = $1;

-- name: ListOAuthConnections :many
-- One row per live token family for the Connections list on MCP settings.
SELECT DISTINCT ON (t.family_id)
       t.family_id, t.client_id, c.name AS client_name, t.scope,
       t.tenant_id, t.created_at, t.last_used_at
FROM oauth_tokens t
JOIN oauth_clients c ON c.id = t.client_id
WHERE t.user_id = $1 AND t.tenant_id = $2
  AND t.revoked_at IS NULL AND t.refresh_expires_at > now()
ORDER BY t.family_id, t.created_at DESC;

-- name: RevokeOAuthConnection :execrows
-- Scoped to the calling user: you can only disconnect your own grants.
UPDATE oauth_tokens SET revoked_at = now()
WHERE family_id = $1 AND user_id = $2 AND tenant_id = $3 AND revoked_at IS NULL;
