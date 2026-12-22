-- name: GetAppStoreConnection :one
-- Internal: the server's one Store connection (platform admins only).
SELECT * FROM app_store_connection WHERE id;

-- name: SaveAppStoreConnection :exec
-- Internal: connecting replaces any earlier connection.
INSERT INTO app_store_connection (instance_id, secret_encrypted, plan, instance_key, key_expires_at, company, admin_email, connected_by, limits, shared, papers)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, @shared, @papers)
ON CONFLICT (id) DO UPDATE SET
    instance_id = EXCLUDED.instance_id, secret_encrypted = EXCLUDED.secret_encrypted,
    plan = EXCLUDED.plan, shared = EXCLUDED.shared, papers = EXCLUDED.papers, limits = EXCLUDED.limits, instance_key = EXCLUDED.instance_key, key_expires_at = EXCLUDED.key_expires_at,
    company = EXCLUDED.company, admin_email = EXCLUDED.admin_email, connected_by = EXCLUDED.connected_by,
    connected_at = now(), last_report_at = NULL, last_error = NULL;

-- name: RenewAppStoreKey :exec
-- Internal: the store accepted the daily report.
UPDATE app_store_connection
SET instance_key = $1, key_expires_at = $2, plan = $3, limits = $5, shared = @shared, papers = @papers, last_report_at = now(), last_error = NULL
WHERE id AND instance_id = $4;

-- name: SetAppStoreError :exec
-- Internal: the store refused the daily report.
UPDATE app_store_connection SET last_error = $1 WHERE id AND instance_id = $2;

-- name: DeleteAppStoreConnection :exec
-- Internal: disconnecting drops the credentials (a credential row, so a hard delete).
DELETE FROM app_store_connection WHERE id;

-- name: CountReportUsers :one
-- Internal: the Store report — active users with an active membership in
-- an approved organization other than the demo one, and the number of their
-- different email domains (never the domains); each in total and added that
-- day. A domain is added on the day its first such user was created.
WITH counted AS (
    SELECT u.created_at, lower(split_part(u.email, '@', 2)) AS domain
    FROM users u
    WHERE u.is_active AND EXISTS (
        SELECT 1 FROM memberships m JOIN tenants tn ON tn.id = m.tenant_id
        WHERE m.user_id = u.id AND m.disabled_at IS NULL AND tn.status = 'approved' AND tn.kind <> 'demo'
    )
), domains AS (
    SELECT min(created_at) AS first_at FROM counted WHERE domain <> '' GROUP BY domain
)
SELECT (SELECT count(*) FROM counted)::bigint AS total,
       (SELECT count(*) FROM counted
        WHERE created_at >= @day_start::timestamptz AND created_at < @day_end::timestamptz)::bigint AS added,
       (SELECT count(*) FROM domains)::bigint AS domains,
       (SELECT count(*) FROM domains
        WHERE first_at >= @day_start::timestamptz AND first_at < @day_end::timestamptz)::bigint AS domains_added;

-- name: ListInstalledExtensionsForReport :many
-- Internal: the Store report — installed extensions across organizations. With
-- tenant_id: only that organization's. The pre-installed integrations are
-- listed once, also with tenant_id, since every organization has them.
SELECT ext_id, version, tier
FROM extensions
WHERE deleted_at IS NULL AND (sqlc.narg(tenant_id)::bigint IS NULL OR tenant_id = sqlc.narg(tenant_id)::bigint)
UNION
SELECT ext_id, version, 'verified'
FROM server_extensions
ORDER BY ext_id, version, tier;

-- name: RecordAppStoreAccess :exec
-- Internal: the state the store gave this server. A row only when it differs
-- from the instance's newest row, so the table keeps each change once.
INSERT INTO app_store_access_history (instance_id, state, reason, since, license_ends_at, access_ends_at)
SELECT @instance_id::text, @state::text, @reason::text, sqlc.narg(since)::timestamptz,
       sqlc.narg(license_ends_at)::timestamptz, sqlc.narg(access_ends_at)::timestamptz
WHERE NOT EXISTS (
    SELECT 1 FROM (
        SELECT * FROM app_store_access_history h
        WHERE h.instance_id = @instance_id::text
        ORDER BY h.id DESC LIMIT 1
    ) newest
    WHERE newest.state = @state::text AND newest.reason = @reason::text
      AND newest.since IS NOT DISTINCT FROM sqlc.narg(since)::timestamptz
      AND newest.license_ends_at IS NOT DISTINCT FROM sqlc.narg(license_ends_at)::timestamptz
      AND newest.access_ends_at IS NOT DISTINCT FROM sqlc.narg(access_ends_at)::timestamptz
);

-- name: GetLatestAppStoreAccess :one
-- Internal: the newest state the store gave an instance.
SELECT * FROM app_store_access_history
WHERE instance_id = $1
ORDER BY id DESC
LIMIT 1;

-- name: LockAppStoreSync :exec
-- Internal: waits until no other sync the Store asked for runs, on any pod;
-- the lock is held until the session ends.
SELECT pg_advisory_lock(hashtextextended('app-store-sync', 0));

-- name: GetStoreTermsVersion :one
-- Internal: server-wide, no organization's data.
-- The version of the Store Terms the Store serves, as last read; no row: not
-- connected.
SELECT store_terms_version FROM app_store_connection;

-- name: SaveStoreTermsVersion :exec
-- Internal: server-wide, for every organization at once; only the report's
-- RefreshStoreTerms runs it, never a handler.
-- Keeps the version the Store serves. A Store Terms acceptance with no
-- version takes it when its tick is not older than the day the version is in
-- force from (@since): its tick linked to that version. An older tick keeps
-- no version, and the banner asks for this one. A NULL @since (a version
-- with no date) gives none a version.
WITH saved AS (
    UPDATE app_store_connection SET store_terms_version = @version::text
)
UPDATE store_terms_acceptances SET terms_version = @version::text
WHERE terms_version IS NULL AND accepted_at >= sqlc.narg(since)::timestamptz;
