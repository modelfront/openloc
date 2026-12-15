-- ============================================================
-- Productivity Metrics
-- ============================================================

-- name: GetProductivityByProject :many
-- A vendor member's edits read as their vendor org, with no person: the
-- writer's last history row on the translation carries the vendor mark
-- (translation_history.vendor_tenant_id), decided when it was written. An
-- editor with no history row on it (only a draft) is a vendor's when they are
-- a member of one of the client's vendors and not of the client.
SELECT
    u.id AS user_id,
    COALESCE(u.name, v.name, '')::text AS user_name,
    t.target_language,
    COUNT(*)::int AS segments_edited,
    COALESCE(SUM(s.word_count), 0)::int AS words_edited,
    COALESCE(SUM(length(s.source_text)), 0)::int AS chars_edited,
    COALESCE(SUM(t.editing_time_ms), 0)::bigint AS total_editing_time_ms,
    COALESCE(AVG(t.edit_distance), 0)::float AS avg_edit_distance,
    COALESCE(AVG(
        CASE WHEN length(s.source_text) > 0
        THEN t.edit_distance::float / length(s.source_text)
        ELSE 0 END
    ), 0)::float AS avg_ter
FROM translations t
JOIN segments s ON s.id = t.segment_id
JOIN files f ON f.id = s.file_id
JOIN projects p ON p.id = f.project_id
LEFT JOIN LATERAL (
    SELECT th.vendor_tenant_id, true AS found FROM translation_history th
    WHERE th.translation_id = t.id AND th.created_by = t.edited_by
    ORDER BY th.created_at DESC, th.id DESC
    LIMIT 1
) hv ON true
LEFT JOIN LATERAL (
    SELECT vo.id FROM memberships vm
    JOIN tenants vo ON vo.id = vm.tenant_id AND vo.kind = 'vendor'
    WHERE hv.found IS NULL AND vm.user_id = t.edited_by AND vo.client_tenant_id = p.tenant_id
      AND NOT EXISTS (SELECT 1 FROM memberships cm WHERE cm.user_id = t.edited_by AND cm.tenant_id = p.tenant_id)
    ORDER BY vo.id
    LIMIT 1
) gv ON true
LEFT JOIN users u ON u.id = t.edited_by AND hv.vendor_tenant_id IS NULL AND gv.id IS NULL
LEFT JOIN tenants v ON v.id = COALESCE(hv.vendor_tenant_id, gv.id)
WHERE f.project_id = @project_id
  AND t.edited_by IS NOT NULL
  AND t.editing_time_ms > 0
GROUP BY u.id, u.name, v.name, t.target_language
ORDER BY words_edited DESC;

-- name: GetProductivityByTenant :many
SELECT
    t.edited_by AS user_id,
    u.name AS user_name,
    COUNT(*)::int AS segments_edited,
    COALESCE(SUM(s.word_count), 0)::int AS words_edited,
    COALESCE(SUM(length(s.source_text)), 0)::int AS chars_edited,
    COALESCE(SUM(t.editing_time_ms), 0)::bigint AS total_editing_time_ms,
    COALESCE(AVG(t.edit_distance), 0)::float AS avg_edit_distance
FROM translations t
JOIN segments s ON s.id = t.segment_id
JOIN files f ON f.id = s.file_id
JOIN projects p ON p.id = f.project_id AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL
JOIN users u ON u.id = t.edited_by
-- Work a member did for a vendor org (the writer's last history row carries
-- the vendor mark) is the vendor's, not theirs: left out here.
LEFT JOIN LATERAL (
    SELECT th.vendor_tenant_id FROM translation_history th
    WHERE th.translation_id = t.id AND th.created_by = t.edited_by
    ORDER BY th.created_at DESC, th.id DESC
    LIMIT 1
) hv ON true
WHERE EXISTS (SELECT 1 FROM memberships m WHERE m.user_id = u.id AND m.tenant_id = @tenant_id)
  AND hv.vendor_tenant_id IS NULL
  AND t.edited_by IS NOT NULL
  AND t.editing_time_ms > 0
  AND t.updated_at >= @from_date
  AND t.updated_at < @to_date
GROUP BY t.edited_by, u.name
ORDER BY words_edited DESC;

-- name: GetStepProductivityByProject :many
-- Per-workflow-step productivity from translation_history.
-- Unlike GetProductivityByProject (which reads translations.edited_by — only
-- the LAST editor), this attributes every human confirm event to the step it
-- happened in, so a translator's work is visible even after a reviewer touches
-- the segment. The CTE collapses repeated edits of the same segment within a
-- (step, user) group to one row first, so words_edited counts each segment once
-- while total_editing_time_ms sums across all of that segment's edit events.
WITH per_translation AS (
    SELECT
        th.job_step_assignment_id,
        -- A vendor's rows are one group, whichever of its people wrote them,
        -- so a segment two of them touched in a step counts once.
        CASE WHEN th.vendor_tenant_id IS NULL THEN th.created_by END AS created_by,
        th.vendor_tenant_id,
        -- A history row a split or join moved keeps the translation and the
        -- source words and characters it was written for: each original
        -- translation counts once, with the counts of its earliest edit here.
        MIN(th.translation_id) AS translation_id,
        (array_agg((th.details->>'word_count')::int ORDER BY th.created_at, th.id))[1] AS word_count,
        (array_agg((th.details->>'char_count')::int ORDER BY th.created_at, th.id))[1] AS char_count,
        SUM(COALESCE(th.editing_time_ms, 0)) AS editing_time_ms,
        AVG(th.edit_distance) AS avg_edit_distance
    -- Starts from the project's step assignments, so the history read is
    -- bounded by the project, not by the whole table.
    FROM jobs pj
    JOIN files pf ON pf.id = pj.file_id AND pf.project_id = @project_id
    JOIN job_step_assignments pjsa ON pjsa.job_id = pj.id
    JOIN translation_history th ON th.job_step_assignment_id = pjsa.id
    -- 'approved' counts alongside 'human': a reviewer who reads a segment and
    -- confirms it unchanged did that step's work. Those rows carry no edit
    -- distance, and AVG ignores NULLs, so avg_edit_distance stays a measure of
    -- actual rewriting.
    WHERE th.kind IN ('human', 'approved')
      AND th.created_by IS NOT NULL
    GROUP BY th.job_step_assignment_id, 2, th.vendor_tenant_id,
             COALESCE((th.details->>'translation_id')::bigint, th.translation_id)
)
SELECT
    jsa.id AS step_assignment_id,
    ws.name AS step_name,
    ws.step_order,
    u.id AS user_id,
    COALESCE(u.name, v.name, '')::text AS user_name,
    t.target_language,
    COUNT(*)::int AS segments_edited,
    COALESCE(SUM(COALESCE(pt.word_count, s.word_count)), 0)::int AS words_edited,
    COALESCE(SUM(COALESCE(pt.char_count, length(s.source_text))), 0)::int AS chars_edited,
    COALESCE(SUM(pt.editing_time_ms), 0)::bigint AS total_editing_time_ms,
    COALESCE(AVG(pt.avg_edit_distance), 0)::float AS avg_edit_distance
FROM per_translation pt
JOIN translations t ON t.id = pt.translation_id
JOIN segments s ON s.id = t.segment_id
JOIN files f ON f.id = s.file_id
JOIN job_step_assignments jsa ON jsa.id = pt.job_step_assignment_id
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
-- A vendor's rows read as the vendor org, with no person.
LEFT JOIN users u ON u.id = pt.created_by
LEFT JOIN tenants v ON v.id = pt.vendor_tenant_id
WHERE f.project_id = @project_id
GROUP BY jsa.id, ws.name, ws.step_order, u.id, u.name, v.name, t.target_language
ORDER BY ws.step_order, words_edited DESC;

-- ── Attention and progress (MCP insight tools) ──────────────────────────────
-- Every query here is tenant-scoped structurally through projects.tenant_id.
-- The attention lists look at in_progress projects only: a draft has not
-- started, and on_hold / completed work is not expected to move.

-- name: ListUnassignedCurrentSteps :many
-- Jobs whose current workflow step needs a person and has nobody assigned.
-- AI steps run without an assignee, so they are left out, and so is a step
-- with a vendor organization: its people are the vendor's to pick.
SELECT
    j.id              AS job_id,
    p.id              AS project_id,
    p.name            AS project_name,
    f.name            AS file_name,
    j.target_language AS target_language,
    ws.name           AS step_name,
    jsa.deadline      AS step_deadline
FROM jobs j
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
JOIN job_step_assignments jsa ON jsa.id = j.current_step_id
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
WHERE p.tenant_id = @tenant_id AND p.deleted_at IS NULL AND p.archived_at IS NULL
  AND p.status = 'in_progress'
  AND j.status NOT IN ('completed', 'failed')
  AND jsa.status IN ('pending', 'in_progress')
  AND jsa.assigned_to IS NULL AND jsa.vendor_tenant_id IS NULL
  AND ws.step_type NOT IN ('ai', 'pretranslate')
ORDER BY jsa.deadline ASC NULLS LAST, j.id
LIMIT @row_limit;

-- name: ListStaleJobs :many
-- Open jobs with no activity since @before. Activity is the later of the job
-- row's own update (status, step, pipeline) and the newest translation edit,
-- read from job_translation_stats.
SELECT
    j.id              AS job_id,
    p.id              AS project_id,
    p.name            AS project_name,
    f.name            AS file_name,
    j.target_language AS target_language,
    j.status          AS status,
    j.current_step    AS current_step,
    GREATEST(j.updated_at, COALESCE(te.last_edit, j.updated_at))::timestamptz AS last_activity_at
FROM jobs j
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
LEFT JOIN LATERAL (
    SELECT max(st.last_activity_at) AS last_edit
    FROM job_translation_stats st
    WHERE st.file_id = j.file_id AND st.target_language = j.target_language
) te ON true
WHERE p.tenant_id = @tenant_id AND p.deleted_at IS NULL AND p.archived_at IS NULL
  AND p.status = 'in_progress'
  AND j.status NOT IN ('completed', 'failed')
  -- Implied by the GREATEST check below; it is here so the lateral max() only
  -- runs for jobs that can still qualify.
  AND j.updated_at < @before::timestamptz
  AND GREATEST(j.updated_at, COALESCE(te.last_edit, j.updated_at)) < @before::timestamptz
ORDER BY last_activity_at ASC, j.id
LIMIT @row_limit;

-- name: ListFailedJobs :many
-- Jobs whose pipeline ended in an error, newest first.
SELECT
    j.id              AS job_id,
    p.id              AS project_id,
    p.name            AS project_name,
    f.name            AS file_name,
    j.target_language AS target_language,
    j.current_step    AS current_step,
    j.error_message   AS error_message,
    j.updated_at      AS failed_at
FROM jobs j
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
WHERE p.tenant_id = @tenant_id AND p.deleted_at IS NULL AND p.archived_at IS NULL
  AND p.status = 'in_progress'
  AND j.status = 'failed'
ORDER BY j.updated_at DESC, j.id
LIMIT @row_limit;

-- name: ListQAErrorHotspots :many
-- Open jobs ranked by unresolved (not ignored) QA errors.
SELECT
    j.id              AS job_id,
    p.id              AS project_id,
    p.name            AS project_name,
    f.name            AS file_name,
    j.target_language AS target_language,
    count(*)::bigint  AS error_count
FROM qa_results qr
JOIN translations t ON t.id = qr.translation_id
JOIN segments s ON s.id = t.segment_id
JOIN files f ON f.id = s.file_id
JOIN projects p ON p.id = f.project_id
JOIN jobs j ON j.file_id = f.id AND j.target_language = t.target_language
WHERE p.tenant_id = @tenant_id AND p.deleted_at IS NULL AND p.archived_at IS NULL
  AND p.status = 'in_progress'
  AND j.status <> 'completed'
  AND qr.severity = 'error'
  AND NOT qr.ignored
GROUP BY j.id, p.id, p.name, f.name, j.target_language
ORDER BY error_count DESC, j.id
LIMIT @row_limit;

-- name: ListProgressProjectPage :many
-- One page of project ids for the progress report, newest first. A project_id
-- of 0 means every project; cursor 0 means the first page.
SELECT id
FROM projects
WHERE tenant_id = @tenant_id AND deleted_at IS NULL
  AND (@project_id::bigint = 0 OR id = @project_id::bigint)
  AND (@cursor::bigint = 0 OR id < @cursor::bigint)
ORDER BY id DESC
LIMIT @row_limit;

-- name: GetTranslationProgress :many
-- Segment and word counts per project × target language, split by where each
-- translation stands, from job_translation_stats. The buckets do not overlap:
--   untranslated   needs_review with no or empty target text
--   pre_translated needs_review with text nobody has edited (TM / MT fill)
--   draft          needs_review with text a person edited but did not confirm
--   auto_approved  approved by quality prediction, no human confirm
--   confirmed      confirmed by a person
SELECT
    p.id                AS project_id,
    p.name              AS project_name,
    st.target_language  AS target_language,
    sum(st.segments)::bigint AS total_segments,
    COALESCE(sum(st.words), 0)::bigint AS total_words,
    COALESCE(sum(st.segments) FILTER (WHERE st.status = 'needs_review' AND st.text_state = 0), 0)::bigint AS untranslated_segments,
    COALESCE(sum(st.words) FILTER (WHERE st.status = 'needs_review' AND st.text_state = 0), 0)::bigint AS untranslated_words,
    COALESCE(sum(st.segments) FILTER (WHERE st.status = 'needs_review' AND st.text_state > 0 AND NOT st.edited), 0)::bigint AS pre_translated_segments,
    COALESCE(sum(st.words) FILTER (WHERE st.status = 'needs_review' AND st.text_state > 0 AND NOT st.edited), 0)::bigint AS pre_translated_words,
    COALESCE(sum(st.segments) FILTER (WHERE st.status = 'needs_review' AND st.text_state > 0 AND st.edited), 0)::bigint AS draft_segments,
    COALESCE(sum(st.words) FILTER (WHERE st.status = 'needs_review' AND st.text_state > 0 AND st.edited), 0)::bigint AS draft_words,
    COALESCE(sum(st.segments) FILTER (WHERE st.status = 'auto_approved'), 0)::bigint AS auto_approved_segments,
    COALESCE(sum(st.words) FILTER (WHERE st.status = 'auto_approved'), 0)::bigint AS auto_approved_words,
    COALESCE(sum(st.segments) FILTER (WHERE st.status = 'approved'), 0)::bigint AS confirmed_segments,
    COALESCE(sum(st.words) FILTER (WHERE st.status = 'approved'), 0)::bigint AS confirmed_words
FROM projects p
JOIN files f ON f.project_id = p.id
JOIN job_translation_stats st ON st.file_id = f.id
WHERE p.tenant_id = @tenant_id AND p.deleted_at IS NULL
  AND p.id = ANY(@project_ids::bigint[])
GROUP BY p.id, p.name, st.target_language
HAVING sum(st.segments) > 0
ORDER BY p.id DESC, st.target_language;
