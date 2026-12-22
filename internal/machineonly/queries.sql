-- name: MarkMachineOnlyProjectsDeleted :one
-- Internal: every tenant. Marks deleted, as a person's delete does, the first
-- machine-only project with an id above @after_id and no change since
-- @before. One project per statement bounds the translations it reads. A
-- candidate passes the cheap tests, each an index probe by project, file or
-- job: every workflow step is automated, every job is completed, every event
-- is the machine's (@machine_events, the machine's own @job_completed, an
-- @job_exported of the finished file, the @analysis_created an upload asked
-- for), no job carries a person's lock, unlock or bulk confirm
-- (person_write_at), no translation was written after its job closed, no content
-- connector delivery of a job waits or failed, nothing changed since @before,
-- and the project is live, not a draft, not archived and not in the demo
-- organization. Only then are its translations read: a person's edit,
-- confirm, step edit, history row, comment, resolved comment or ignored QA
-- finding keeps it. An 'unconfirmed' row that names an AI engine is the AI
-- step taking an approval back, not a person. Returns the candidate's id (0 when none is left) and
-- whether it was marked. projectdelete's sweep then purges it.
WITH candidates AS MATERIALIZED (
    SELECT p.id
    FROM projects p
    JOIN tenants t ON t.id = p.tenant_id
    WHERE p.id > @after_id::bigint
      AND p.deleted_at IS NULL AND p.archived_at IS NULL AND p.status <> 'draft'
      AND t.kind <> 'demo'
      AND p.updated_at < @before
      AND EXISTS (SELECT 1 FROM workflow_steps ws WHERE ws.settings_profile_id = p.settings_profile_id)
      AND NOT EXISTS (
          SELECT 1 FROM workflow_steps ws
          WHERE ws.settings_profile_id = p.settings_profile_id AND ws.step_type NOT IN ('ai', 'pretranslate')
      )
      AND EXISTS (SELECT 1 FROM files f JOIN jobs j ON j.file_id = f.id WHERE f.project_id = p.id)
      AND NOT EXISTS (
          SELECT 1 FROM project_events e
          WHERE e.project_id = p.id
            AND (e.created_at >= @before
                 OR (e.event_type = ANY (@machine_events::text[])
                     OR (e.event_type = @job_completed::text AND e.actor_id IS NULL AND e.details->>'actor_name' IS NULL)
                     OR (e.event_type = @job_exported::text AND e.details->>'format' = 'source')
                     OR (e.event_type = @analysis_created::text AND e.details->>'trigger' = 'auto')) IS NOT TRUE)
      )
      AND NOT EXISTS (
          SELECT 1 FROM files f
          LEFT JOIN jobs j ON j.file_id = f.id
          WHERE f.project_id = p.id
            AND (f.updated_at >= @before OR j.status <> 'completed' OR j.updated_at >= @before
                 OR j.person_write_at IS NOT NULL
                 OR EXISTS (
                     SELECT 1 FROM job_translation_stats st
                     WHERE st.file_id = j.file_id AND st.target_language = j.target_language
                       AND (st.last_activity_at >= @before OR st.last_activity_at > j.updated_at)
                 )
                 OR EXISTS (SELECT 1 FROM cms_deliveries d WHERE d.job_id = j.id AND d.status <> 'delivered'))
      )
    ORDER BY p.id
    LIMIT 1
), marked AS (
    UPDATE projects p SET deleted_at = now(), updated_at = now()
    FROM candidates c
    WHERE p.id = c.id
      AND p.deleted_at IS NULL AND p.archived_at IS NULL AND p.updated_at < @before
      AND NOT EXISTS (
          SELECT 1 FROM files f
          JOIN segments s ON s.file_id = f.id
          JOIN translations tr ON tr.segment_id = s.id
          WHERE f.project_id = c.id
            AND (tr.edited_by IS NOT NULL OR tr.step_edited
                 OR EXISTS (
                     SELECT 1 FROM translation_history h
                     WHERE h.translation_id = tr.id AND h.kind NOT IN ('tm', 'mt', 'ape', 'auto_approved', 'file_import')
                       AND NOT (h.kind = 'unconfirmed' AND h.ai_engine_id IS NOT NULL)
                 )
                 OR EXISTS (
                     SELECT 1 FROM segment_comments sc
                     WHERE sc.translation_id = tr.id AND (sc.user_id IS NOT NULL OR sc.resolved_by IS NOT NULL)
                 )
                 OR EXISTS (SELECT 1 FROM qa_results qr WHERE qr.translation_id = tr.id AND qr.ignored))
      )
    RETURNING p.id
)
SELECT coalesce(max(c.id), 0)::bigint AS last_id,
       (SELECT count(*) FROM marked)::int AS deleted
FROM candidates c;
