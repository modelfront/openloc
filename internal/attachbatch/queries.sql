-- name: CreateAttachBatch :one
INSERT INTO attach_batches (tenant_id, project_id, user_id, role, impersonated, run_analysis, flare_package_id, accept_tracked_changes)
VALUES (@tenant_id, @project_id, @user_id, @role, @impersonated, @run_analysis, sqlc.narg(flare_package_id), @accept_tracked_changes)
RETURNING *;

-- name: CreateAttachBatchFile :one
-- A file is a chat upload (upload_id) or a file of the batch's Flare package
-- (package_file_id), never both.
INSERT INTO attach_batch_files (batch_id, tenant_id, position, upload_id, package_file_id, filename, size_bytes, xlsx_layout, xml_limit, filter_profile_id, status, error)
VALUES (@batch_id, @tenant_id, @position, @upload_id, sqlc.narg(package_file_id), @filename, @size_bytes, @xlsx_layout, @xml_limit, sqlc.narg(filter_profile_id), @status, @error)
RETURNING *;

-- name: GetAttachBatch :one
SELECT * FROM attach_batches WHERE id = @id AND tenant_id = @tenant_id;

-- name: ListAttachBatchFiles :many
SELECT * FROM attach_batch_files
WHERE batch_id = @batch_id AND tenant_id = @tenant_id
ORDER BY position;

-- name: ClaimAttachBatchFile :one
-- A file is claimed again after a run stopped while it was running; the
-- attempts count stops a file that keeps crashing the worker.
UPDATE attach_batch_files
SET status = 'running', attempts = attempts + 1
WHERE id = @id AND tenant_id = @tenant_id AND status IN ('queued', 'running')
RETURNING *;

-- name: MarkAttachBatchFileAdded :execrows
-- Runs inside the transaction that creates the file, so a file row and its
-- 'added' mark commit together or not at all.
UPDATE attach_batch_files
SET status = 'added', file_id = @file_id
WHERE id = @id AND tenant_id = @tenant_id AND status = 'running';

-- name: SetAttachBatchFileWarnings :exec
UPDATE attach_batch_files SET warnings = @warnings::text[]
WHERE id = @id AND tenant_id = @tenant_id;

-- name: FailAttachBatchFile :exec
UPDATE attach_batch_files SET status = 'failed', error = @error
WHERE id = @id AND tenant_id = @tenant_id AND status IN ('queued', 'running');

-- name: FailOpenAttachBatchFiles :exec
UPDATE attach_batch_files SET status = 'failed', error = @error
WHERE batch_id = @batch_id AND tenant_id = @tenant_id AND status IN ('queued', 'running');

-- name: StartAttachBatch :exec
UPDATE attach_batches SET status = 'running', updated_at = now()
WHERE id = @id AND tenant_id = @tenant_id AND status IN ('queued', 'running');

-- name: TouchAttachBatch :exec
UPDATE attach_batches SET updated_at = now() WHERE id = @id AND tenant_id = @tenant_id;

-- name: FinishAttachBatch :exec
UPDATE attach_batches SET status = @status, error = @error, updated_at = now(), finished_at = now()
WHERE id = @id AND tenant_id = @tenant_id;

-- name: TryLockAttachBatch :one
-- Internal: attachbatch. The batch's run lock, held by the connection for the
-- whole run, so two runs of one batch never add files together.
SELECT pg_try_advisory_lock(hashtextextended('attach-batch:' || @batch_id::bigint, 0))::bool AS locked;

-- name: UnlockAttachBatch :one
-- Internal: attachbatch. Releases TryLockAttachBatch on the same connection.
SELECT pg_advisory_unlock(hashtextextended('attach-batch:' || @batch_id::bigint, 0))::bool AS unlocked;

-- name: ListStaleAttachBatches :many
-- Internal: attachbatch sweep. Open batches no run has touched for a while:
-- their task was lost or is waiting for a retry.
SELECT id, tenant_id FROM attach_batches
WHERE status IN ('queued', 'running') AND updated_at < now() - interval '15 minutes'
ORDER BY id
LIMIT 500;

-- name: FailAbandonedAttachBatchFiles :execrows
-- Internal: attachbatch sweep. The open files of batches still open a day
-- after they were made; their uploads are gone by then.
UPDATE attach_batch_files f SET status = 'failed', error = @error
FROM attach_batches b
WHERE f.batch_id = b.id AND f.status IN ('queued', 'running')
  AND b.status IN ('queued', 'running') AND b.created_at < now() - interval '24 hours';

-- name: FailAbandonedAttachBatches :execrows
-- Internal: attachbatch sweep. Closes the batches FailAbandonedAttachBatchFiles
-- emptied.
UPDATE attach_batches SET status = 'failed', error = @error, updated_at = now(), finished_at = now()
WHERE status IN ('queued', 'running') AND created_at < now() - interval '24 hours';

-- name: DeleteFinishedAttachBatches :execrows
-- Internal: attachbatch sweep. Progress rows are kept 30 days after the batch
-- ends; nothing in the UI or the MCP server deletes them.
DELETE FROM attach_batches
WHERE id IN (
    SELECT id FROM attach_batches
    WHERE finished_at < now() - interval '30 days'
    ORDER BY id
    LIMIT 1000
);
