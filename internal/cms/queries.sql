-- name: CreateCMSConnection :one
INSERT INTO cms_connections (
    tenant_id, ext_id, name, token_encrypted, key_last4, base_url, config, template_id,
    source_language, target_languages, sync_interval_minutes, next_sync_at, created_by,
    license_key_encrypted
) VALUES (
    @tenant_id, @ext_id, @name, @token_encrypted, @key_last4, @base_url, @config, @template_id,
    @source_language, @target_languages, @sync_interval_minutes, @next_sync_at, @created_by,
    @license_key_encrypted
)
RETURNING *;

-- name: UpdateCMSConnection :one
-- A NULL token keeps the saved one (and the way the connection was made); a
-- new one makes it a key connection. license_key_encrypted is written as
-- given: the service passes the stored value to keep it, NULL to clear it.
-- Syncs run as whoever saved last.
UPDATE cms_connections SET
    created_by = @created_by,
    name = @name,
    token_encrypted = COALESCE(sqlc.narg('token_encrypted'), token_encrypted),
    key_last4 = COALESCE(sqlc.narg('key_last4'), key_last4),
    auth_kind = CASE WHEN sqlc.narg('token_encrypted')::text IS NULL THEN auth_kind ELSE 'key' END,
    sign_in_login = CASE WHEN sqlc.narg('token_encrypted')::text IS NULL THEN sign_in_login ELSE '' END,
    sign_in_lost_at = CASE WHEN sqlc.narg('token_encrypted')::text IS NULL THEN sign_in_lost_at ELSE NULL END,
    license_key_encrypted = sqlc.narg('license_key_encrypted'),
    base_url = @base_url, config = @config, template_id = @template_id,
    source_language = @source_language, target_languages = @target_languages,
    sync_interval_minutes = @sync_interval_minutes, next_sync_at = @next_sync_at,
    updated_at = now()
WHERE tenant_id = @tenant_id AND id = @id AND deleted_at IS NULL
RETURNING *;

-- name: GetCMSConnection :one
SELECT * FROM cms_connections
WHERE tenant_id = @tenant_id AND id = @id AND deleted_at IS NULL;

-- name: ListCMSConnections :many
SELECT * FROM cms_connections
WHERE tenant_id = @tenant_id AND deleted_at IS NULL
ORDER BY lower(name), id;

-- name: DeleteCMSConnection :execrows
-- The history needs the row, nothing needs its secrets.
UPDATE cms_connections SET deleted_at = now(), updated_at = now(), next_sync_at = NULL,
    token_encrypted = '', license_key_encrypted = NULL
WHERE tenant_id = @tenant_id AND id = @id AND deleted_at IS NULL;

-- name: ClaimCMSConnectionSync :one
-- Starts a sync: no row when the connection is gone or another sync holds a
-- claim younger than @stale_minutes.
UPDATE cms_connections SET sync_started_at = now()
WHERE tenant_id = @tenant_id AND id = @id AND deleted_at IS NULL
  AND (sync_started_at IS NULL OR sync_started_at < now() - make_interval(mins => @stale_minutes::int))
RETURNING *;

-- name: FinishCMSConnectionSync :exec
UPDATE cms_connections SET last_sync_at = now(), last_error = @last_error, sync_started_at = NULL
WHERE tenant_id = @tenant_id AND id = @id;

-- name: ClaimDueCMSConnections :many
-- Internal: the sync sweeper, across tenants. Moves each due connection's
-- next_sync_at one interval ahead and returns it, so two sweepers never
-- claim the same connection. A connection whose connector is no longer
-- installed is not due.
UPDATE cms_connections c
SET next_sync_at = now() + make_interval(mins => c.sync_interval_minutes)
WHERE c.id IN (
    SELECT d.id FROM cms_connections d
    WHERE d.deleted_at IS NULL AND d.sync_interval_minutes > 0 AND d.next_sync_at <= now()
      AND EXISTS (
          SELECT 1 FROM extensions e
          WHERE e.tenant_id = d.tenant_id AND e.ext_id = d.ext_id AND e.deleted_at IS NULL
      )
    ORDER BY d.next_sync_at
    LIMIT @max_rows
    FOR UPDATE SKIP LOCKED
)
RETURNING c.id, c.tenant_id;

-- name: ListCMSItemVersions :many
-- last_content_hash is the hash of the item's last file while that file's
-- project is live: a deleted project's content counts as not taken in.
SELECT ci.external_id, ci.version, ci.resync, ci.file_id, ci.synced_at, cf.content_hash AS last_content_hash
FROM cms_items ci
LEFT JOIN cms_files cf ON cf.file_id = ci.file_id AND cf.tenant_id = ci.tenant_id
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = cf.project_id AND p.tenant_id = ci.tenant_id AND p.deleted_at IS NULL)
WHERE ci.tenant_id = @tenant_id AND ci.connection_id = @connection_id;

-- name: MarkCMSItemsForResync :exec
-- Sync all files again: every item of the connection counts as changed for
-- the syncs that follow, until each is taken in again.
UPDATE cms_items SET resync = true
WHERE tenant_id = @tenant_id AND connection_id = @connection_id;

-- name: UpsertCMSItem :exec
INSERT INTO cms_items (tenant_id, connection_id, external_id, path, version, file_id)
VALUES (@tenant_id, @connection_id, @external_id, @path, @version, @file_id)
ON CONFLICT (connection_id, external_id) DO UPDATE
SET path = EXCLUDED.path, version = EXCLUDED.version, file_id = EXCLUDED.file_id, resync = false, synced_at = now();

-- name: ListCMSItems :many
-- One page by id after @cursor.
SELECT * FROM cms_items
WHERE tenant_id = @tenant_id AND connection_id = @connection_id AND id > @cursor
ORDER BY id
LIMIT @max_rows;

-- name: CreateCMSFile :exec
INSERT INTO cms_files (file_id, tenant_id, connection_id, project_id, external_id, path, version, content_hash)
VALUES (@file_id, @tenant_id, @connection_id, @project_id, @external_id, @path, @version, @content_hash);

-- name: QueueDueCMSDeliveryGroups :many
-- Internal: the delivery sweeper, across tenants. The (project, language)
-- groups with a pending delivery due now and not already queued, longest
-- waiting first, so no group can starve the rest. Their rows are marked
-- queued for @queued_minutes, so a group that waits in the queue is not
-- queued again. It starts from the connections whose connector is installed
-- (cms_deliveries_due_by_connection), so the rows of an uninstalled one wait,
-- untried and unread, until it is uploaded again.
WITH live AS (
    SELECT c.id, c.tenant_id FROM cms_connections c
    WHERE EXISTS (
        SELECT 1 FROM extensions e
        WHERE e.tenant_id = c.tenant_id AND e.ext_id = c.ext_id AND e.deleted_at IS NULL
          AND 'cms_connector' = ANY(e.capabilities)
    )
), due AS (
    SELECT dd.tenant_id, dd.connection_id, dd.project_id, dd.target_language, min(dd.next_attempt_at) AS first_due
    FROM live
    JOIN cms_deliveries dd ON dd.connection_id = live.id AND dd.tenant_id = live.tenant_id
    WHERE dd.status = 'pending' AND dd.next_attempt_at <= now() AND (dd.queued_until IS NULL OR dd.queued_until < now())
    GROUP BY dd.tenant_id, dd.connection_id, dd.project_id, dd.target_language
    ORDER BY first_due
    LIMIT @max_rows
), queued AS (
    UPDATE cms_deliveries d SET queued_until = now() + make_interval(mins => @queued_minutes::int)
    FROM due
    WHERE d.project_id = due.project_id AND d.target_language = due.target_language AND d.status = 'pending'
)
SELECT tenant_id, connection_id, project_id, target_language FROM due;

-- name: ClaimPendingCMSDeliveries :many
-- Takes up to @max_rows due pending deliveries of one project and language,
-- with the item each job's file came from, and leases them for
-- @lease_seconds: a second delivery of the group finds nothing, and a push
-- that dies is due again when the lease ends. Rows past @max_rows wait for
-- the next sweep.
WITH due AS (
    SELECT dd.id FROM cms_deliveries dd
    WHERE dd.tenant_id = @tenant_id AND dd.project_id = @project_id
      AND dd.target_language = @target_language AND dd.status = 'pending' AND dd.next_attempt_at <= now()
    ORDER BY dd.id
    LIMIT @max_rows
    FOR UPDATE SKIP LOCKED
)
UPDATE cms_deliveries d
SET next_attempt_at = now() + make_interval(secs => @lease_seconds::double precision), queued_until = NULL, updated_at = now()
FROM due, jobs j, cms_files f
WHERE d.id = due.id AND j.id = d.job_id AND f.file_id = j.file_id
RETURNING d.id, d.connection_id, d.job_id, d.attempts, j.file_id, f.external_id, f.path;

-- name: UnqueueCMSDeliveries :exec
-- The group's queued task is running: its rows may be queued again as soon
-- as they are due (a retry, the rows past one delivery's limit, a group
-- left for later because another delivery of the project runs).
UPDATE cms_deliveries SET queued_until = NULL
WHERE tenant_id = @tenant_id AND project_id = @project_id AND target_language = @target_language
  AND status = 'pending' AND queued_until IS NOT NULL;

-- name: MarkCMSDeliveriesDelivered :exec
UPDATE cms_deliveries
SET status = 'delivered', external_url = @external_url, error = '', delivered_at = now(), updated_at = now()
WHERE tenant_id = @tenant_id AND id = ANY(@ids::bigint[]) AND status = 'pending';

-- name: ReleaseCMSDeliveries :exec
-- Gives back leased rows untried: their connector is not installed.
UPDATE cms_deliveries SET next_attempt_at = now(), updated_at = now()
WHERE tenant_id = @tenant_id AND id = ANY(@ids::bigint[]) AND status = 'pending';

-- name: RetryCMSDeliveries :exec
-- A failed push that may work later: try again after @delay_seconds.
UPDATE cms_deliveries
SET attempts = attempts + 1, error = @error,
    next_attempt_at = now() + make_interval(secs => @delay_seconds::double precision), updated_at = now()
WHERE tenant_id = @tenant_id AND id = ANY(@ids::bigint[]) AND status = 'pending';

-- name: FailCMSDeliveries :exec
UPDATE cms_deliveries
SET status = 'failed', attempts = attempts + 1, error = @error, updated_at = now()
WHERE tenant_id = @tenant_id AND id = ANY(@ids::bigint[]) AND status = 'pending';

-- name: CreateCMSRun :one
INSERT INTO cms_runs (tenant_id, connection_id, kind, project_id, target_language, triggered_by)
VALUES (@tenant_id, @connection_id, @kind, @project_id, @target_language, @triggered_by)
RETURNING *;

-- name: FinishCMSRun :exec
UPDATE cms_runs SET
    status = @status, items_seen = @items_seen, items_changed = @items_changed, skipped = @skipped,
    project_id = COALESCE(sqlc.narg('project_id'), project_id), external_url = @external_url,
    error = @error, finished_at = now()
WHERE tenant_id = @tenant_id AND id = @id;

-- name: FailStaleCMSRuns :execrows
-- Internal: the sweep, across tenants. A run still running after
-- @stale_minutes was cut off (a timeout, a restart) before it could record
-- its end.
UPDATE cms_runs SET status = 'failed', error = @error, finished_at = now()
WHERE status = 'running' AND started_at < now() - make_interval(mins => @stale_minutes::int);

-- name: ListCMSRuns :many
-- One page, newest first, before @cursor (0 = the first page).
SELECT * FROM cms_runs
WHERE tenant_id = @tenant_id AND connection_id = @connection_id
  AND (@cursor::bigint = 0 OR id < @cursor)
ORDER BY id DESC
LIMIT @max_rows;

-- name: RearmFailedCMSDeliveries :exec
-- Saving a connection again retries its failed deliveries.
UPDATE cms_deliveries
SET status = 'pending', attempts = 0, next_attempt_at = now(), error = '', updated_at = now()
WHERE tenant_id = @tenant_id AND connection_id = @connection_id AND status = 'failed';

-- name: TryLockCMSProjectDelivery :one
-- One delivery of a project at a time, across its languages: a second one
-- would push to the same branch at once. A session lock, held on one
-- connection for the delivery and released by UnlockCMSProjectDelivery.
SELECT pg_try_advisory_lock(1246057400, mod(@project_id::bigint, 2147483647)::int);

-- name: UnlockCMSProjectDelivery :one
SELECT pg_advisory_unlock(1246057400, mod(@project_id::bigint, 2147483647)::int);

-- name: InsertCMSDeliveriesForFile :exec
-- A job of a newly linked file that completed before the link existed: the
-- status trigger found no link then, so it gets its delivery here.
INSERT INTO cms_deliveries (tenant_id, connection_id, project_id, job_id, target_language)
SELECT f.tenant_id, f.connection_id, f.project_id, j.id, j.target_language
FROM cms_files f
JOIN jobs j ON j.file_id = f.file_id
WHERE f.tenant_id = @tenant_id AND f.file_id = @file_id AND j.status = 'completed'
ON CONFLICT (job_id) DO NOTHING;

-- name: SetCMSConnectionSignIn :exec
-- A sign-in made or renewed the connection: the new refresh token, where it
-- came from, the account's address, and no lost sign-in.
UPDATE cms_connections SET
    auth_kind = 'sign_in', token_encrypted = @token_encrypted, key_last4 = '',
    sign_in_login = @sign_in_login, base_url = @base_url,
    token_renewed_at = now(), sign_in_lost_at = NULL, last_error = '', updated_at = now()
WHERE tenant_id = @tenant_id AND id = @id AND deleted_at IS NULL;

-- name: LockCMSConnectionToken :one
-- Holds the connection's row while its refresh token is renewed, so two
-- renewals at once cannot each use and lose a rotated token.
SELECT token_encrypted, sign_in_login, sign_in_lost_at FROM cms_connections
WHERE tenant_id = @tenant_id AND id = @id AND deleted_at IS NULL AND auth_kind = 'sign_in'
FOR UPDATE;

-- name: SaveCMSConnectionToken :exec
UPDATE cms_connections SET token_encrypted = @token_encrypted, token_renewed_at = now()
WHERE tenant_id = @tenant_id AND id = @id;

-- name: MarkCMSConnectionSignInLost :exec
UPDATE cms_connections SET sign_in_lost_at = now(), last_error = @last_error, updated_at = now()
WHERE tenant_id = @tenant_id AND id = @id AND sign_in_lost_at IS NULL;

-- name: ListCMSConnectionsToKeepAlive :many
-- Internal: every live signed-in connection not renewed since @before, across
-- organizations, for the daily keep-alive.
SELECT id, tenant_id FROM cms_connections
WHERE deleted_at IS NULL AND auth_kind = 'sign_in' AND sign_in_lost_at IS NULL
  AND (token_renewed_at IS NULL OR token_renewed_at < @before)
  AND id > @after_id
ORDER BY id
LIMIT @max_rows;

-- name: CreateCMSSignInState :exec
INSERT INTO cms_sign_in_states (state_hash, tenant_id, user_id, ext_id, connection_id, draft, login, verifier_encrypted, expires_at)
VALUES (@state_hash, @tenant_id, @user_id, @ext_id, @connection_id, @draft, @login, @verifier_encrypted, @expires_at);

-- name: TakeCMSSignInState :one
-- A sign-in's state is used once, by the person who started it.
DELETE FROM cms_sign_in_states
WHERE state_hash = @state_hash AND tenant_id = @tenant_id AND user_id = @user_id
RETURNING *;

-- name: DeleteExpiredCMSSignInStates :execrows
-- Internal: sign-ins nobody finished.
DELETE FROM cms_sign_in_states WHERE expires_at < now();
