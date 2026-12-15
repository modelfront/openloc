-- name: AnyProjectArchived :one
-- Whether a write reaches an archived project: true when any of the named
-- projects, or the project of any named file, job, translation or filtered
-- view, is an
-- archived live project of the tenant. An id outside the tenant reaches
-- nothing here; the write's own lookup answers 404 for it.
SELECT EXISTS (
    SELECT 1 FROM projects p
    WHERE p.tenant_id = @tenant_id AND p.deleted_at IS NULL AND p.archived_at IS NOT NULL
      AND p.id IN (
          SELECT unnest(@project_ids::bigint[])
          UNION ALL
          SELECT f.project_id FROM files f WHERE f.id = ANY(@file_ids::bigint[])
          UNION ALL
          SELECT f.project_id FROM jobs j JOIN files f ON f.id = j.file_id
          WHERE j.id = ANY(@job_ids::bigint[])
          UNION ALL
          SELECT f.project_id FROM translations t
          JOIN segments s ON s.id = t.segment_id
          JOIN files f ON f.id = s.file_id
          WHERE t.id = ANY(@translation_ids::bigint[])
          UNION ALL
          SELECT v.project_id FROM task_views v WHERE v.id = ANY(@view_ids::bigint[])
      )
)::bool AS archived;
