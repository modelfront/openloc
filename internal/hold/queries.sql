-- name: GetHoldTarget :one
-- Tenant- and job-scoped: the translation, only when it belongs to the job in
-- the route (the job auth.RequireJobOwnership / linguist access authorised).
SELECT t.*
FROM translations t
JOIN segments s ON s.id = t.segment_id
JOIN jobs j ON j.file_id = s.file_id AND j.target_language = t.target_language
JOIN files f ON f.id = s.file_id
JOIN projects p ON p.id = f.project_id
WHERE t.id = @translation_id AND j.id = @job_id AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL;

-- name: MoveTabHold :exec
-- A tab holds one segment at a time: taking a new one drops the tab's others.
DELETE FROM translation_holds
WHERE tenant_id = @tenant_id AND user_id = @user_id AND tab_id = @tab_id
  AND translation_id <> @translation_id;

-- name: AcquireHold :one
-- Takes or renews the hold. Succeeds when the row is free, expired, or already
-- held by the same user (another of their tabs hands it over); otherwise the
-- WHERE is false and no row comes back. acquired_at stays put on a renewal.
-- @vendor_tenant_id is the vendor the holder acts for, if any.
INSERT INTO translation_holds (translation_id, tenant_id, job_id, user_id, tab_id, acquired_at, expires_at, vendor_tenant_id)
VALUES (@translation_id, @tenant_id, @job_id, @user_id, @tab_id, now(),
        now() + make_interval(secs => @ttl_seconds::int), sqlc.narg('vendor_tenant_id'))
ON CONFLICT (translation_id) DO UPDATE
SET tab_id      = EXCLUDED.tab_id,
    user_id     = EXCLUDED.user_id,
    vendor_tenant_id = EXCLUDED.vendor_tenant_id,
    acquired_at = CASE WHEN translation_holds.user_id = EXCLUDED.user_id
                        AND translation_holds.expires_at > now()
                       THEN translation_holds.acquired_at ELSE now() END,
    expires_at  = EXCLUDED.expires_at
WHERE translation_holds.expires_at <= now()
   OR translation_holds.user_id = EXCLUDED.user_id
RETURNING translation_id, user_id, tab_id, acquired_at, expires_at;

-- name: TrimUserJobHolds :exec
-- A user keeps at most @keep holds in a job: the ones renewed most recently.
DELETE FROM translation_holds d
WHERE d.tenant_id = @tenant_id AND d.job_id = @job_id AND d.user_id = @user_id
  AND d.translation_id NOT IN (
      SELECT h.translation_id FROM translation_holds h
      WHERE h.tenant_id = @tenant_id AND h.job_id = @job_id AND h.user_id = @user_id
      ORDER BY h.expires_at DESC
      LIMIT @keep::int);

-- name: GetLiveHolder :one
-- Tenant-scoped: who holds the translation now, for the refusal message,
-- named like ListJobHolds does.
SELECT h.user_id,
       CASE WHEN h.vendor_tenant_id IS NOT NULL AND h.vendor_tenant_id IS DISTINCT FROM sqlc.narg('viewer_vendor_id')::bigint
            THEN COALESCE(hv.name, 'Someone')
            ELSE COALESCE(NULLIF(u.name, ''),
                          CASE WHEN @show_emails::bool AND EXISTS (SELECT 1 FROM memberships m WHERE m.user_id = u.id AND m.tenant_id = @tenant_id)
                               THEN u.email END, 'Someone') END::text AS holder_name,
       h.expires_at
FROM translation_holds h
JOIN users u ON u.id = h.user_id
LEFT JOIN tenants hv ON hv.id = h.vendor_tenant_id
WHERE h.translation_id = @translation_id AND h.tenant_id = @tenant_id
  AND h.expires_at > now();

-- name: ReleaseTabHold :exec
-- Deletes the caller's hold from one tab; a hold another tab took over stays.
DELETE FROM translation_holds
WHERE tenant_id = @tenant_id AND translation_id = @translation_id
  AND user_id = @user_id AND tab_id = @tab_id;

-- name: ReleaseUserHold :exec
-- Deletes the caller's hold on a translation from any tab: the task stopped
-- being editable for them.
DELETE FROM translation_holds
WHERE tenant_id = @tenant_id AND translation_id = @translation_id AND user_id = @user_id;

-- name: ListJobHolds :many
-- Tenant-scoped: the live holds in the jobs of @job_ids, with the holders'
-- names. A holder with no name shows their email only when a member of the
-- tenant and @show_emails. A holder working for a vendor shows as the vendor
-- org, except to that vendor's own people (@viewer_vendor_id).
-- @view_task_ids, when set, keeps the rows those filtered view tasks hold.
SELECT h.translation_id, h.user_id,
       CASE WHEN h.vendor_tenant_id IS NOT NULL AND h.vendor_tenant_id IS DISTINCT FROM sqlc.narg('viewer_vendor_id')::bigint
            THEN COALESCE(hv.name, 'Someone')
            ELSE COALESCE(NULLIF(u.name, ''),
                          CASE WHEN @show_emails::bool AND EXISTS (SELECT 1 FROM memberships m WHERE m.user_id = u.id AND m.tenant_id = @tenant_id)
                               THEN u.email END, 'Someone') END::text AS holder_name,
       h.acquired_at, h.expires_at
FROM translation_holds h
JOIN users u ON u.id = h.user_id
LEFT JOIN tenants hv ON hv.id = h.vendor_tenant_id
JOIN translations t ON t.id = h.translation_id
JOIN segments s ON s.id = t.segment_id
WHERE h.job_id = ANY(@job_ids::bigint[]) AND h.tenant_id = @tenant_id AND h.expires_at > now()
  AND (sqlc.narg('view_task_ids')::bigint[] IS NULL OR (SELECT x.view_task_id FROM segment_view_task x WHERE x.segment_id = s.id AND x.target_language = t.target_language) = ANY(sqlc.narg('view_task_ids')::bigint[]))
ORDER BY h.translation_id;

-- name: DeleteUserHoldsInTenant :exec
-- A member who leaves the organization releases every segment they hold there.
DELETE FROM translation_holds WHERE tenant_id = @tenant_id AND user_id = @user_id;

-- name: DeleteExpiredHolds :execrows
-- Internal: periodic sweep, every tenant. A live hold is never touched.
DELETE FROM translation_holds WHERE expires_at < now() - interval '1 minute';
