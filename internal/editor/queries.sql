-- name: ListEditorIndex :many
-- One row per segment of the editor's scope (the files of its jobs, in the
-- order of @file_ids, each in document order), without the text the grid
-- renders: what the CAT editor counts, filters and navigates on. A job's rows
-- are the segments that own a translation in its language, so a shared segment
-- a split or join replaced in this language is left out. The source and
-- target texts are read only to find repetitions and to rank the rows
-- alphabetically, and are not sent on. Tenant scoping is structural via
-- files→projects.
SELECT
    s.id                        AS segment_id,
    s.file_id                   AS file_id,
    s.position                  AS position,
    s.sub_position              AS sub_position,
    s.word_count                AS word_count,
    s.source_text               AS source_text,
    t.id                        AS translation_id,
    t.status                    AS status,
    (t.active_text IS NOT NULL)::bool AS has_target,
    COALESCE(t.active_text, '')::text AS target_text,
    COALESCE(t.step_edited, false)::bool AS step_edited,
    t.predict_outcome           AS predict_outcome,
    t.origin                    AS origin,
    t.tm_match_percent          AS tm_match_percent,
    COALESCE(t.locked, false)::bool AS locked,
    t.in_flight_phase           AS in_flight_phase,
    COALESCE(t.confirmed_via, '')::text AS confirmed_via,
    -- Six characters say whether the note is short enough to show whole on
    -- the QE chip (five or fewer) without sending a long vendor note.
    COALESCE(left(t.qe_note, 6), '')::text AS qe_note_head,
    -- Read to tell which rows a join may be offered on; not sent.
    COALESCE(s.export_key, s.segment_key, '')::text AS unit_key,
    -- The notes themselves load with the segment when the grid shows it.
    (cardinality(s.notes) > 0)::bool AS has_notes,
    f.format AS file_format,
    -- The created task of a ready filtered view that holds the row, when the
    -- job's current task is joined in one (0 for none): its row, else the
    -- view's rest task.
    COALESCE(svt.view_task_id, 0)::bigint AS view_task_id
FROM segments s
JOIN files f ON f.id = s.file_id
JOIN projects p ON p.id = f.project_id
JOIN translations t ON t.segment_id = s.id AND t.target_language = sqlc.arg(target_language)::text
LEFT JOIN segment_view_task svt ON svt.segment_id = s.id AND svt.target_language = sqlc.arg(target_language)::text
WHERE s.file_id = ANY(sqlc.arg(file_ids)::bigint[])
  AND p.tenant_id = sqlc.arg(tenant_id)::bigint AND p.deleted_at IS NULL
ORDER BY array_position(sqlc.arg(file_ids)::bigint[], s.file_id), s.position, s.sub_position;

-- name: ListEditorSegmentsByIDs :many
-- @view_task_ids, when set, keeps the rows those filtered view tasks hold.
-- The segments of @ids that belong to the scope's files and language; others
-- are not returned.
SELECT s.* FROM segments s
JOIN files f ON f.id = s.file_id
JOIN projects p ON p.id = f.project_id
WHERE s.file_id = ANY(sqlc.arg(file_ids)::bigint[])
  AND (s.target_language IS NULL OR s.target_language = sqlc.arg(target_language)::text)
  AND p.tenant_id = sqlc.arg(tenant_id)::bigint AND p.deleted_at IS NULL
  AND (sqlc.narg('view_task_ids')::bigint[] IS NULL OR (SELECT x.view_task_id FROM segment_view_task x WHERE x.segment_id = s.id AND x.target_language = sqlc.arg(target_language)::text) = ANY(sqlc.narg('view_task_ids')::bigint[]))
  AND s.id = ANY(sqlc.arg(ids)::bigint[])
ORDER BY array_position(sqlc.arg(file_ids)::bigint[], s.file_id), s.position, s.sub_position;

-- name: ListEditorTranslationsBySegments :many
-- Internal: the translations of @segment_ids in one language. The ids come from
-- ListEditorSegmentsByIDs (tenant-scoped), which is the tenant scope here.
SELECT t.* FROM translations t
WHERE t.segment_id = ANY(sqlc.arg(segment_ids)::bigint[])
  AND t.target_language = sqlc.arg(target_language)::text;

-- name: ListEditorPreviousStepTexts :many
-- For each of @translation_ids, the text it held when its most recently closed
-- step round ended: the newest history text at or before the round's end,
-- skipping `cleared` and the history a join moved here from the rows it
-- removed (details.from_segment), which is another row's text. The step
-- handoff and a reject write the text a person left unconfirmed, so history
-- holds every handed-over version. A translation with no closed round, or no
-- text when it ended, is not returned.
WITH prev AS (
    SELECT DISTINCT ON (tss.translation_id) tss.translation_id, tss.ended_at
    FROM translation_step_statuses tss
    WHERE tss.translation_id = ANY(sqlc.arg(translation_ids)::bigint[])
      AND tss.tenant_id = sqlc.arg(tenant_id)::bigint
      AND tss.ended_at IS NOT NULL
    ORDER BY tss.translation_id, tss.ended_at DESC, tss.id DESC
)
SELECT prev.translation_id, h.text::text AS text
FROM prev
JOIN LATERAL (
    SELECT th.text FROM translation_history th
    WHERE th.translation_id = prev.translation_id
      AND th.text IS NOT NULL
      AND NOT COALESCE(th.details ? 'from_segment', false)
      AND th.created_at <= prev.ended_at
    ORDER BY th.created_at DESC, th.id DESC
    LIMIT 1
) h ON true;

-- name: ListEditorTexts :many
-- @view_task_ids, when set, keeps the rows those filtered view tasks hold.
-- Source and target text of every segment of the scope, for the editor's
-- text search.
SELECT
    s.id          AS segment_id,
    s.source_text AS source_text,
    COALESCE(t.active_text, '')::text AS target_text
FROM segments s
JOIN files f ON f.id = s.file_id
JOIN projects p ON p.id = f.project_id
JOIN translations t ON t.segment_id = s.id AND t.target_language = sqlc.arg(target_language)::text
WHERE s.file_id = ANY(sqlc.arg(file_ids)::bigint[])
  AND p.tenant_id = sqlc.arg(tenant_id)::bigint AND p.deleted_at IS NULL
  AND (sqlc.narg('view_task_ids')::bigint[] IS NULL OR (SELECT x.view_task_id FROM segment_view_task x WHERE x.segment_id = s.id AND x.target_language = sqlc.arg(target_language)::text) = ANY(sqlc.narg('view_task_ids')::bigint[]))
ORDER BY array_position(sqlc.arg(file_ids)::bigint[], s.file_id), s.position, s.sub_position;

-- name: ListEditorRefSources :many
-- @view_task_ids, when set, keeps the rows those filtered view tasks hold.
-- Tagged sources of the scope's segments that carry a cross-reference chip,
-- with their file: a chip points at a key in its own file.
SELECT s.file_id AS file_id, s.source_rich_text::text AS source_rich_text
FROM segments s
JOIN files f ON f.id = s.file_id
JOIN projects p ON p.id = f.project_id
JOIN translations t ON t.segment_id = s.id AND t.target_language = sqlc.arg(target_language)::text
WHERE s.file_id = ANY(sqlc.arg(file_ids)::bigint[])
  AND p.tenant_id = sqlc.arg(tenant_id)::bigint AND p.deleted_at IS NULL
  AND (sqlc.narg('view_task_ids')::bigint[] IS NULL OR (SELECT x.view_task_id FROM segment_view_task x WHERE x.segment_id = s.id AND x.target_language = sqlc.arg(target_language)::text) = ANY(sqlc.narg('view_task_ids')::bigint[]))
  AND s.source_rich_text LIKE '%ref\_key="%';

-- name: ListEditorSegmentsByKeys :many
-- @view_task_ids, when set, keeps the rows those filtered view tasks hold.
-- The scope's segments with these original keys, and their translation. A
-- key a split replaced in this language comes back once per piece, keyed by
-- the original key, in document order. The caller keeps the keys each file's
-- chips name.
SELECT
    s.id          AS segment_id,
    s.file_id     AS file_id,
    COALESCE(s.export_key, s.segment_key)::text AS segment_key,
    s.source_text AS source_text,
    COALESCE(t.active_text, '')::text AS target_text
FROM segments s
JOIN files f ON f.id = s.file_id
JOIN projects p ON p.id = f.project_id
JOIN translations t ON t.segment_id = s.id AND t.target_language = sqlc.arg(target_language)::text
WHERE s.file_id = ANY(sqlc.arg(file_ids)::bigint[])
  AND p.tenant_id = sqlc.arg(tenant_id)::bigint AND p.deleted_at IS NULL
  AND (sqlc.narg('view_task_ids')::bigint[] IS NULL OR (SELECT x.view_task_id FROM segment_view_task x WHERE x.segment_id = s.id AND x.target_language = sqlc.arg(target_language)::text) = ANY(sqlc.narg('view_task_ids')::bigint[]))
  AND COALESCE(s.export_key, s.segment_key) = ANY(sqlc.arg(keys)::text[])
ORDER BY array_position(sqlc.arg(file_ids)::bigint[], s.file_id), s.position, s.sub_position;

-- name: ListEditorWordCandidates :many
-- @view_task_ids, when set, keeps the rows those filtered view tasks hold.
-- Translations of the scope's files whose target contains @word anywhere
-- (case sensitive). The caller narrows to whole words.
SELECT t.id, t.segment_id, t.locked, t.active_text, t.active_rich_text, t.updated_at
FROM translations t
JOIN segments s ON s.id = t.segment_id
JOIN files f ON f.id = s.file_id
JOIN projects p ON p.id = f.project_id
WHERE s.file_id = ANY(sqlc.arg(file_ids)::bigint[])
  AND t.target_language = sqlc.arg(target_language)::text
  AND p.tenant_id = sqlc.arg(tenant_id)::bigint AND p.deleted_at IS NULL
  AND (sqlc.narg('view_task_ids')::bigint[] IS NULL OR (SELECT x.view_task_id FROM segment_view_task x WHERE x.segment_id = s.id AND x.target_language = sqlc.arg(target_language)::text) = ANY(sqlc.narg('view_task_ids')::bigint[]))
  AND strpos(t.active_text, sqlc.arg(word)::text) > 0
ORDER BY array_position(sqlc.arg(file_ids)::bigint[], s.file_id), s.position, s.sub_position;

-- name: GetEditorSourceLanguage :one
-- The source language of a file's project: how the editor reads the
-- numbers and dates of its placeables. Tenant scoping is structural via
-- files→projects.
SELECT p.source_language
FROM files f
JOIN projects p ON p.id = f.project_id AND p.tenant_id = @tenant_id
WHERE f.id = @file_id;

-- name: ListEditorScopeJobs :many
-- The jobs of @job_ids in the caller's tenant, with their file and the step in
-- progress (none: empty name): what an editor scope opens. A job of a deleted
-- project is left out; the caller checks that every id came back. Tenant
-- scoping is structural via files→projects.
SELECT j.id AS job_id, j.file_id, j.target_language, f.project_id,
       f.name AS file_name, f.format AS file_format, f.inline_html,
       COALESCE(cur.name, '')::text AS step_name,
       cur.assigned_to AS step_assignee, cur.vendor_tenant_id AS step_vendor_id,
       COALESCE(cur.id, 0)::bigint AS step_id,
       (cur.vendor_ready_at IS NOT NULL)::bool AS step_handed_in,
       COALESCE((SELECT m.task_view_id FROM task_view_members m WHERE m.job_step_assignment_id = cur.id), 0)::bigint AS step_task_view_id
FROM jobs j
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
LEFT JOIN LATERAL (
    SELECT jsa.id, ws.name, jsa.assigned_to, jsa.vendor_tenant_id, jsa.vendor_ready_at
    FROM job_step_assignments jsa
    JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
    WHERE jsa.job_id = j.id AND jsa.status = 'in_progress'
    ORDER BY ws.step_order
    LIMIT 1
) cur ON true
WHERE j.id = ANY(sqlc.arg(job_ids)::bigint[])
  AND p.tenant_id = sqlc.arg(tenant_id)::bigint AND p.deleted_at IS NULL;

-- name: ListJobsWithPreviousStep :many
-- The jobs of @job_ids with a finished step round on any of their segments:
-- the editor's track changes has a baseline to mark against. Tenant scoping
-- is structural via files→projects.
SELECT j.id AS job_id
FROM jobs j
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
WHERE j.id = ANY(sqlc.arg(job_ids)::bigint[])
  AND p.tenant_id = sqlc.arg(tenant_id)::bigint AND p.deleted_at IS NULL
  AND EXISTS (
    SELECT 1
    FROM job_step_assignments jsa
    JOIN translation_step_statuses tss ON tss.job_step_assignment_id = jsa.id
    WHERE jsa.job_id = j.id AND tss.ended_at IS NOT NULL
  );

-- name: CountEditorComments :many
-- @view_task_ids, when set, keeps the rows those filtered view tasks hold.
-- Open threads per translation of the scope, for the grid's comment marks:
-- counted as CountCommentsByFile does. Translations without one are left out.
SELECT t.id AS translation_id, COUNT(sc.id)::int AS comment_count
FROM translations t
JOIN segment_comments sc ON sc.translation_id = t.id
  AND sc.parent_id IS NULL AND sc.resolved_at IS NULL
  AND (sc.deleted_at IS NULL OR segment_comment_has_live_reply(sc.id, sqlc.narg('viewer_vendor_id')::bigint))
  AND segment_comment_thread_visible(sc.vendor_tenant_id, sc.shared_at, sqlc.narg('viewer_vendor_id')::bigint)
JOIN segments s ON s.id = t.segment_id
JOIN files f ON f.id = s.file_id
JOIN projects p ON p.id = f.project_id
WHERE s.file_id = ANY(sqlc.arg(file_ids)::bigint[])
  AND t.target_language = sqlc.arg(target_language)::text
  AND p.tenant_id = sqlc.arg(tenant_id)::bigint AND p.deleted_at IS NULL
  AND (sqlc.narg('view_task_ids')::bigint[] IS NULL OR (SELECT x.view_task_id FROM segment_view_task x WHERE x.segment_id = s.id AND x.target_language = sqlc.arg(target_language)::text) = ANY(sqlc.narg('view_task_ids')::bigint[]))
GROUP BY t.id;

-- name: ListEditorFuzzyCandidates :many
-- @view_task_ids, when set, keeps the rows those filtered view tasks hold.
-- Internal fuzzy matches: confirmed translations in the scope's files whose
-- source looks like @query, best first. The segment itself and identical
-- sources (repetitions, which propagation fills) are left out. `%` compares
-- against pg_trgm.similarity_threshold: run it through editor.fuzzyCandidates,
-- which sets that first. The caller rescores with the TM scorer.
SELECT s.id AS segment_id, s.file_id, s.source_text, s.source_rich_text,
       t.id AS translation_id,
       COALESCE(t.active_text, '')::text AS target_text, t.active_rich_text AS target_rich_text,
       t.updated_at
FROM segments s
JOIN files f ON f.id = s.file_id
JOIN projects p ON p.id = f.project_id
JOIN translations t ON t.segment_id = s.id AND t.target_language = sqlc.arg(target_language)::text
WHERE s.file_id = ANY(sqlc.arg(file_ids)::bigint[])
  AND p.tenant_id = sqlc.arg(tenant_id)::bigint AND p.deleted_at IS NULL
  AND (sqlc.narg('view_task_ids')::bigint[] IS NULL OR (SELECT x.view_task_id FROM segment_view_task x WHERE x.segment_id = s.id AND x.target_language = sqlc.arg(target_language)::text) = ANY(sqlc.narg('view_task_ids')::bigint[]))
  AND t.status = 'approved'
  AND COALESCE(t.active_text, '') <> ''
  AND s.id <> sqlc.arg(segment_id)::bigint
  AND s.source_text <> sqlc.arg(query)::text
  AND s.source_text % sqlc.arg(query)::text
ORDER BY similarity(s.source_text, sqlc.arg(query)::text) DESC, s.id
LIMIT sqlc.arg(candidate_limit)::int;

-- name: ListEditorEdits :many
-- @view_task_ids, when set, keeps the rows those filtered view tasks hold.
-- The last human edit of each row of the editor's scope that has one: who wrote the
-- text it holds and when. A pending draft (needs_review with an editor set,
-- its text not the last text its history wrote) is that editor's, at its last
-- save; drafts write no history. Otherwise the newest history entry that
-- wrote text decides, and only a person's edit or propagation counts: TM, MT,
-- APE, a file import or a clear after it means a person no longer wrote the
-- text. An AI review that reopens a row leaves its text as history wrote it,
-- so it is no draft. Approvals, splits and joins write no text of their own
-- and are passed over. Tenant scoping is structural via files→projects.
-- An edit a vendor org's member made names that vendor org, never the person,
-- unless the viewer acts for that vendor (viewer_vendor_id), and its user_id
-- is the vendor org's id negated: one key per vendor, never a person's id. A
-- draft's vendor is the editor's vendor membership for this client when they
-- are no member of the client, as the save conflict names them.
SELECT
    s.id AS segment_id,
    (CASE WHEN wv.id IS NULL THEN who.person_id ELSE -wv.id END)::bigint AS user_id,
    (CASE WHEN draft.is_draft THEN t.updated_at ELSE last.created_at END)::timestamptz AS edited_at,
    COALESCE(wv.name, u.name, '')::text AS user_name
FROM segments s
JOIN files f ON f.id = s.file_id
JOIN projects p ON p.id = f.project_id
JOIN translations t ON t.segment_id = s.id AND t.target_language = sqlc.arg(target_language)::text
LEFT JOIN LATERAL (
    SELECT h.kind, h.text, h.created_by, h.created_at, h.vendor_tenant_id
    FROM translation_history h
    WHERE h.translation_id = t.id
      AND h.kind IN ('tm', 'mt', 'ape', 'human', 'propagation', 'file_import', 'cleared')
    ORDER BY h.created_at DESC, h.id DESC
    LIMIT 1
) last ON true
CROSS JOIN LATERAL (
    SELECT t.status = 'needs_review' AND t.edited_by IS NOT NULL
       AND (last.kind IS NULL OR t.active_text IS DISTINCT FROM last.text) AS is_draft
) draft
CROSS JOIN LATERAL (
    SELECT CASE WHEN draft.is_draft THEN t.edited_by ELSE last.created_by END AS person_id,
           CASE WHEN NOT draft.is_draft THEN last.vendor_tenant_id
                WHEN EXISTS (SELECT 1 FROM memberships cm WHERE cm.user_id = t.edited_by AND cm.tenant_id = p.tenant_id) THEN NULL
                ELSE (SELECT v.id FROM memberships vm
                      JOIN tenants v ON v.id = vm.tenant_id AND v.kind = 'vendor'
                      WHERE vm.user_id = t.edited_by AND v.client_tenant_id = p.tenant_id
                      ORDER BY v.id LIMIT 1) END AS vendor_id
) who
LEFT JOIN tenants wv ON wv.id = who.vendor_id AND who.vendor_id IS DISTINCT FROM sqlc.narg('viewer_vendor_id')::bigint
LEFT JOIN users u ON u.id = who.person_id AND wv.id IS NULL
WHERE s.file_id = ANY(sqlc.arg(file_ids)::bigint[])
  AND p.tenant_id = sqlc.arg(tenant_id)::bigint AND p.deleted_at IS NULL
  AND (sqlc.narg('view_task_ids')::bigint[] IS NULL OR (SELECT x.view_task_id FROM segment_view_task x WHERE x.segment_id = s.id AND x.target_language = sqlc.arg(target_language)::text) = ANY(sqlc.narg('view_task_ids')::bigint[]))
  AND (draft.is_draft OR (last.kind IN ('human', 'propagation') AND last.created_by IS NOT NULL))
ORDER BY array_position(sqlc.arg(file_ids)::bigint[], s.file_id), s.position, s.sub_position;

-- name: ListEditorViewTasks :many
-- The created tasks of filtered views among @ids in the tenant's project,
-- with their linguists and their views' states: the tasks an editor request
-- names. An id outside the project is left out.
SELECT vt.id, vt.assigned_to, tv.state
FROM task_view_tasks vt
JOIN task_views tv ON tv.id = vt.task_view_id
WHERE vt.id = ANY(@ids::bigint[]) AND tv.tenant_id = @tenant_id AND tv.project_id = @project_id;

-- name: ListUserOpenViewTasks :many
-- The user's open created tasks of the ready filtered views the jobs' current
-- tasks are joined in.
SELECT DISTINCT vt.id
FROM jobs j
JOIN task_view_members m ON m.job_step_assignment_id = j.current_step_id
JOIN task_views tv ON tv.id = m.task_view_id AND tv.state = 'ready'
JOIN task_view_tasks vt ON vt.task_view_id = tv.id
WHERE j.id = ANY(@job_ids::bigint[]) AND tv.tenant_id = @tenant_id
  AND vt.assigned_to = @user_id AND vt.status = 'open'
ORDER BY vt.id;
