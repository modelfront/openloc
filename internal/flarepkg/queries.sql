-- name: CreateFlarePackage :one
INSERT INTO flare_packages (tenant_id, project_id, created_by, name, storage_path, size_bytes, project_file, language)
VALUES (@tenant_id, @project_id, @created_by, @name, @storage_path, @size_bytes, @project_file, @language)
RETURNING *;

-- name: CreateFlarePackageFiles :copyfrom
INSERT INTO flare_package_files (package_id, tenant_id, path, name, size_bytes, tracked_changes)
VALUES (@package_id, @tenant_id, @path, @name, @size_bytes, @tracked_changes);

-- name: DiscardWaitingFlarePackages :exec
-- A new upload replaces a package of the project still waiting for Import;
-- the sweep removes its zip.
UPDATE flare_packages SET deleted_at = now()
WHERE project_id = @project_id AND tenant_id = @tenant_id AND imported_at IS NULL AND deleted_at IS NULL;

-- name: GetFlarePackage :one
SELECT * FROM flare_packages
WHERE id = @id AND project_id = @project_id AND tenant_id = @tenant_id AND deleted_at IS NULL;

-- name: GetProjectFlarePackage :one
SELECT * FROM flare_packages
WHERE project_id = @project_id AND tenant_id = @tenant_id AND deleted_at IS NULL;

-- name: GetFlarePackageByID :one
-- The package of an attach batch, read by its run.
SELECT * FROM flare_packages WHERE id = @id AND tenant_id = @tenant_id;

-- name: ListFlarePackageFiles :many
SELECT * FROM flare_package_files
WHERE package_id = @package_id AND tenant_id = @tenant_id
ORDER BY name;

-- name: CountFlarePackageFiles :one
SELECT count(*)::int AS files, (count(*) FILTER (WHERE tracked_changes))::int AS tracked
FROM flare_package_files
WHERE package_id = @package_id AND tenant_id = @tenant_id;

-- name: ListFlarePackageTrackedChanges :many
-- The first 200 files with tracked changes, by name; the count says how many.
SELECT name FROM flare_package_files
WHERE package_id = @package_id AND tenant_id = @tenant_id AND tracked_changes
ORDER BY name
LIMIT 200;

-- name: GetFlarePackageFile :one
SELECT * FROM flare_package_files WHERE id = @id AND tenant_id = @tenant_id;

-- name: SetFlarePackageFileAdded :execrows
-- Runs inside the transaction that creates the file.
UPDATE flare_package_files SET file_id = @file_id
WHERE id = @id AND tenant_id = @tenant_id AND file_id IS NULL;

-- name: StartFlarePackageImport :execrows
-- Import runs once per package.
UPDATE flare_packages SET imported_at = now()
WHERE id = @id AND tenant_id = @tenant_id AND imported_at IS NULL AND deleted_at IS NULL;

-- name: GetFlarePackageBatch :one
-- The package's latest attach batch (its import, or the last retry), with its
-- file counts.
SELECT b.id, b.status, b.error, b.accept_tracked_changes,
       count(f.id) FILTER (WHERE f.status = 'added')::int AS added,
       count(f.id) FILTER (WHERE f.status = 'failed')::int AS failed,
       count(f.id)::int AS total
FROM attach_batches b
LEFT JOIN attach_batch_files f ON f.batch_id = b.id
WHERE b.flare_package_id = @package_id AND b.tenant_id = @tenant_id
GROUP BY b.id
ORDER BY b.id DESC
LIMIT 1;

-- name: ListFlarePackageFailures :many
-- The files the import could not add, with the reason the user sees.
SELECT pf.name, f.error
FROM attach_batch_files f
JOIN flare_package_files pf ON pf.id = f.package_file_id
WHERE f.batch_id = @batch_id AND f.tenant_id = @tenant_id AND f.status = 'failed'
ORDER BY pf.name
LIMIT 200;

-- name: ClaimDiscardedFlarePackages :many
-- Internal: flarepkg sweep. Packages never imported a day after the upload,
-- and packages a newer upload replaced. Marking them deleted first closes
-- them to Import (StartFlarePackageImport needs deleted_at IS NULL) before
-- their zips are removed; a claimed package whose zip could not be removed is
-- claimed again by the next sweep.
UPDATE flare_packages SET deleted_at = coalesce(deleted_at, now())
WHERE id IN (
  SELECT id FROM flare_packages
  WHERE imported_at IS NULL
    AND (deleted_at IS NOT NULL OR created_at < now() - interval '24 hours')
  ORDER BY id
  LIMIT 200
  FOR UPDATE SKIP LOCKED
) AND imported_at IS NULL
RETURNING id, tenant_id, storage_path;

-- name: DeleteFlarePackage :exec
-- Internal: flarepkg sweep, once the zip is removed. A package never imported
-- added no file, so nothing else points at it.
DELETE FROM flare_packages WHERE id = @id AND tenant_id = @tenant_id AND imported_at IS NULL;

-- name: ListFlarePackageFilesToRetry :many
-- The package files a batch could not add, and that no file came from since.
-- A file the user deleted was added, so it is not among them.
SELECT pf.* FROM flare_package_files pf
JOIN attach_batch_files f ON f.package_file_id = pf.id
WHERE f.batch_id = @batch_id AND f.tenant_id = @tenant_id AND f.status = 'failed' AND pf.file_id IS NULL
ORDER BY pf.name;

-- name: LockFlarePackage :one
-- Runs in the transaction that creates a retry, before CountFlarePackageBatchesAfter.
-- NO KEY UPDATE: the new batch's foreign key already holds a key-share lock on
-- the row, which FOR UPDATE would wait on and deadlock with a second retry.
SELECT id FROM flare_packages WHERE id = @id AND tenant_id = @tenant_id FOR NO KEY UPDATE;

-- name: CountFlarePackageBatchesAfter :one
-- The package's batches newer than the one a retry starts from, its own included.
SELECT count(*)::int FROM attach_batches
WHERE flare_package_id = @package_id AND tenant_id = @tenant_id AND id > @after_id;
