-- ============================================================
-- QA Profiles
-- ============================================================

-- QA profiles are soft-deleted: live reads filter
-- deleted_at IS NULL.

-- name: ListQAProfiles :many
SELECT * FROM qa_profiles
WHERE tenant_id = $1 AND deleted_at IS NULL
ORDER BY name;

-- name: GetQAProfile :one
SELECT * FROM qa_profiles
WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL;

-- name: CreateQAProfile :one
-- A NULL scope is the default one, everything.
INSERT INTO qa_profiles (tenant_id, name, description, scope)
VALUES (@tenant_id, @name, @description, COALESCE(sqlc.narg(scope)::jsonb, '{}'::jsonb))
RETURNING *;

-- name: UpdateQAProfile :one
-- A NULL scope keeps the stored one.
UPDATE qa_profiles
SET name = @name, description = @description,
    scope = COALESCE(sqlc.narg(scope)::jsonb, scope), updated_at = now()
WHERE id = @id AND tenant_id = @tenant_id AND deleted_at IS NULL
RETURNING *;

-- name: GetQAProfileScope :one
-- Internal: @id comes from a tenant-verified settings profile. Read even when
-- the QA profile is soft-deleted, as its rules are (ListQARules).
SELECT scope FROM qa_profiles WHERE id = @id;

-- name: UpdateQAProfileScope :one
UPDATE qa_profiles
SET scope = @scope, updated_at = now()
WHERE id = @id AND tenant_id = @tenant_id AND deleted_at IS NULL
RETURNING *;

-- name: SoftDeleteQAProfile :exec
UPDATE qa_profiles SET deleted_at = now(), updated_at = now()
WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL;

-- ============================================================
-- QA Rules
-- ============================================================

-- name: ListQARules :many
SELECT * FROM qa_rules
WHERE profile_id = $1
ORDER BY check_type, id;

-- name: UpsertQARule :one
-- Built-in check types only: a regex rule has no natural key and is written by
-- CreateQARegexRule / UpdateQARegexRule.
INSERT INTO qa_rules (profile_id, check_type, enabled, severity, config)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (profile_id, check_type) WHERE check_type <> 'regex'
DO UPDATE SET enabled = EXCLUDED.enabled, severity = EXCLUDED.severity, config = EXCLUDED.config
RETURNING *;

-- name: DeleteQARule :exec
DELETE FROM qa_rules WHERE id = $1;

-- name: CreateQARegexRule :one
-- Internal: caller must have tenant-verified the profile (GetQAProfile).
INSERT INTO qa_rules (profile_id, check_type, enabled, severity, config)
VALUES (@profile_id, 'regex', @enabled, @severity, @config)
RETURNING *;

-- name: UpdateQARegexRule :one
UPDATE qa_rules r
SET enabled = @enabled, severity = @severity, config = @config
FROM qa_profiles p
WHERE r.id = @id AND r.profile_id = @profile_id AND r.check_type = 'regex'
  AND p.id = r.profile_id AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL
RETURNING r.*;

-- name: DeleteQARegexRule :execrows
-- A rule is a child row of its profile, so it is deleted outright.
DELETE FROM qa_rules r
USING qa_profiles p
WHERE r.id = @id AND r.profile_id = @profile_id AND r.check_type = 'regex'
  AND p.id = r.profile_id AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL;

-- name: CountQARegexRules :one
-- Internal: caller must have tenant-verified the profile (GetQAProfile).
SELECT count(*) FROM qa_rules WHERE profile_id = $1 AND check_type = 'regex';

-- name: DeleteQARulesForProfile :exec
-- Internal: caller must have tenant-verified the profile (GetQAProfile). Used
-- by an import that replaces every rule of a profile.
DELETE FROM qa_rules WHERE profile_id = $1;

-- ============================================================
-- QA Results
-- ============================================================

-- name: UpsertQAResult :exec
-- Internal: caller must have tenant-verified the translation (GetTranslationTenant / GetJobTenant).
-- A QA run upserts in place so the per-finding ignore state survives it. The
-- ignore is kept only while the finding is unchanged: a different message means
-- a different problem, which must show up as new.
INSERT INTO qa_results (translation_id, check_type, severity, message)
VALUES ($1, $2, $3, $4)
ON CONFLICT (translation_id, check_type)
DO UPDATE SET
    severity      = EXCLUDED.severity,
    message       = EXCLUDED.message,
    created_at    = now(),
    ignored       = qa_results.ignored AND qa_results.message = EXCLUDED.message,
    ignored_by    = CASE WHEN qa_results.message = EXCLUDED.message THEN qa_results.ignored_by END,
    ignored_at    = CASE WHEN qa_results.message = EXCLUDED.message THEN qa_results.ignored_at END;

-- name: PruneQAResultsForTranslation :exec
-- Internal: caller must have tenant-verified the translation (GetTranslationTenant / GetJobTenant).
-- Removes the rows for checks that did not fire in the run that just upserted
-- keep_check_types. Pass an empty array to clear every finding of the segment.
DELETE FROM qa_results
WHERE translation_id = @translation_id
  AND NOT (check_type = ANY(@keep_check_types::text[]));

-- name: DeleteQAResultsForJob :exec
-- @view_task_ids, when set, keeps the rows those filtered view tasks hold.
-- Internal: caller must have tenant-verified the job (GetJobTenant).
-- Only for the "no enabled rules" path: with no rules there are no findings,
-- so there is no ignore state worth preserving. Rows outside @scope were not
-- part of the run and keep theirs.
DELETE FROM qa_results
WHERE translation_id IN (
    SELECT t.id FROM translations t
    JOIN segments s ON s.id = t.segment_id
    JOIN files f ON f.id = s.file_id
    WHERE f.id = @file_id AND t.target_language = @target_language
      AND (sqlc.narg('view_task_ids')::bigint[] IS NULL OR (SELECT x.view_task_id FROM segment_view_task x WHERE x.segment_id = s.id AND x.target_language = t.target_language) = ANY(sqlc.narg('view_task_ids')::bigint[]))
      AND qa_in_scope(@scope::jsonb, t.locked, t.origin::text, t.tm_match_percent, t.origin_edited, t.status::text, t.active_text)
);

-- name: DeleteQAResultsForTranslations :exec
-- Internal: caller must have tenant-verified the translations (the clear
-- handlers verify the file / job / project first).
-- For writes that replace a target outside a QA run — Clear, and the TM/MT
-- pre-translate phases. Every finding was computed against text that is gone,
-- so the ignore state goes with it: an ignore says "this text is acceptable",
-- which claims nothing about whatever replaces it.
DELETE FROM qa_results
WHERE translation_id = ANY(@translation_ids::bigint[]);

-- name: SetQAResultIgnored :one
-- Tenant-scoped through the translation → project chain. Un-ignoring clears
-- by/at so a later ignore starts clean. @vendor_tenant_id is the vendor the
-- caller acts for, if any.
UPDATE qa_results qr
SET ignored       = @ignored::boolean,
    ignored_by    = CASE WHEN @ignored::boolean THEN @user_id::bigint ELSE NULL END,
    ignored_by_vendor_tenant_id = CASE WHEN @ignored::boolean THEN sqlc.narg('vendor_tenant_id')::bigint ELSE NULL END,
    ignored_at    = CASE WHEN @ignored::boolean THEN now() ELSE NULL END
FROM translations t
JOIN segments s ON s.id = t.segment_id
JOIN files f ON f.id = s.file_id
JOIN projects p ON p.id = f.project_id
WHERE qr.translation_id = t.id
  AND qr.translation_id = @translation_id
  AND qr.check_type = @check_type
  AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL
RETURNING qr.*;

-- name: ListQAResultsForTranslation :many
-- Internal: caller must have tenant-verified the translation (GetTranslationTenant).
-- A finding a vendor's member ignored names the vendor org, never the person;
-- so do the two lists below.
SELECT qr.*, u.name AS ignored_by_name, iv.name AS ignored_by_vendor_name
FROM qa_results qr
LEFT JOIN users u ON u.id = qr.ignored_by AND qr.ignored_by_vendor_tenant_id IS NULL
LEFT JOIN tenants iv ON iv.id = qr.ignored_by_vendor_tenant_id
WHERE qr.translation_id = $1
ORDER BY qr.severity, qr.check_type;

-- name: ListQAResultsForJob :many
-- Internal: caller must have tenant-verified the job (GetJobTenant).
-- Findings of rows outside the job's QA scope (qa_job_scopes) are kept but
-- left out; so do the two queries below.
SELECT qr.*, t.segment_id, s.position AS segment_position, u.name AS ignored_by_name, iv.name AS ignored_by_vendor_name
FROM qa_results qr
JOIN translations t ON t.id = qr.translation_id
JOIN segments s ON s.id = t.segment_id
JOIN files f ON f.id = s.file_id
LEFT JOIN users u ON u.id = qr.ignored_by AND qr.ignored_by_vendor_tenant_id IS NULL
LEFT JOIN tenants iv ON iv.id = qr.ignored_by_vendor_tenant_id
LEFT JOIN qa_job_scopes qs ON qs.file_id = f.id AND qs.target_language = t.target_language
WHERE f.id = @file_id AND t.target_language = @target_language
  AND qa_in_scope(COALESCE(qs.scope, '{}'::jsonb), t.locked, t.origin::text, t.tm_match_percent, t.origin_edited, t.status::text, t.active_text)
ORDER BY s.position, s.sub_position, qr.severity, qr.check_type;

-- name: ListQAResultsForFiles :many
-- @view_task_ids, when set, keeps the rows those filtered view tasks hold.
-- The findings of the files of @file_ids in one target language, file by file
-- in the order given: a multi-file editor's QA report. Tenant scoping is
-- structural via files→projects.
SELECT qr.*, t.segment_id, s.position AS segment_position, u.name AS ignored_by_name, iv.name AS ignored_by_vendor_name
FROM qa_results qr
JOIN translations t ON t.id = qr.translation_id
JOIN segments s ON s.id = t.segment_id
JOIN files f ON f.id = s.file_id
JOIN projects p ON p.id = f.project_id
LEFT JOIN users u ON u.id = qr.ignored_by AND qr.ignored_by_vendor_tenant_id IS NULL
LEFT JOIN tenants iv ON iv.id = qr.ignored_by_vendor_tenant_id
LEFT JOIN qa_job_scopes qs ON qs.file_id = f.id AND qs.target_language = t.target_language
WHERE f.id = ANY(@file_ids::bigint[]) AND t.target_language = @target_language
  AND p.tenant_id = @tenant_id
  AND (sqlc.narg('view_task_ids')::bigint[] IS NULL OR (SELECT x.view_task_id FROM segment_view_task x WHERE x.segment_id = s.id AND x.target_language = t.target_language) = ANY(sqlc.narg('view_task_ids')::bigint[]))
  AND qa_in_scope(COALESCE(qs.scope, '{}'::jsonb), t.locked, t.origin::text, t.tm_match_percent, t.origin_edited, t.status::text, t.active_text)
ORDER BY array_position(@file_ids::bigint[], f.id), s.position, s.sub_position, qr.severity, qr.check_type;

-- name: ListTranslationIDsWithQAResults :many
-- Internal: caller must have tenant-verified the job (GetJobTenant) and pass
-- ids of its rows. Lets a QA run skip the write for segments that have no
-- findings now and had none before — on a large file that is most segments.
SELECT DISTINCT qr.translation_id
FROM qa_results qr
WHERE qr.translation_id = ANY(@ids::bigint[]);

-- name: CountQAIssuesByJob :many
-- Internal: caller must have tenant-verified the job (GetJobTenant).
-- Ignored findings leave their severity bucket and land in 'ignored', so the
-- summary counts only what still needs attention.
SELECT (CASE WHEN qr.ignored THEN 'ignored' ELSE qr.severity END)::text AS bucket,
       count(*)::int AS count
FROM qa_results qr
JOIN translations t ON t.id = qr.translation_id
JOIN segments s ON s.id = t.segment_id
JOIN files f ON f.id = s.file_id
LEFT JOIN qa_job_scopes qs ON qs.file_id = f.id AND qs.target_language = t.target_language
WHERE f.id = @file_id AND t.target_language = @target_language
  AND qa_in_scope(COALESCE(qs.scope, '{}'::jsonb), t.locked, t.origin::text, t.tm_match_percent, t.origin_edited, t.status::text, t.active_text)
GROUP BY 1;

-- ============================================================
-- Segments + translations for QA batch processing
-- (loads all translations for a job to run QA checks)
-- ============================================================

-- name: ListOtherTargetsForSource :many
-- For consistency check: find other translations of the same source text in this job.
-- ORDER BY is load-bearing: CheckConsistency quotes the first differing row, and
-- a finding's message is its identity for the per-finding ignore.
SELECT COALESCE(t2.active_text, '') AS target_text
FROM translations t2
JOIN segments s2 ON s2.id = t2.segment_id
JOIN files f2 ON f2.id = s2.file_id
WHERE f2.id = @file_id
  AND t2.target_language = @target_language
  AND md5(s2.source_text) = md5(@source_text::text)
  AND s2.source_text = @source_text
  AND t2.id != @exclude_translation_id
ORDER BY t2.id
LIMIT 10;

-- name: ListTargetsForSources :many
-- Internal: caller must have tenant-verified the job (GetJobTenant).
-- ListOtherTargetsForSource for a batch of a job run: for each of @sources
-- (with @hashes = md5 of each, for idx_segments_file_source_md5), the first 11
-- rows in t2.id order. The caller drops the segment's own row and keeps 10,
-- which is exactly the per-segment query's answer.
SELECT ranked.source_text, ranked.translation_id, ranked.target_text
FROM (
    SELECT s2.source_text, t2.id AS translation_id,
           COALESCE(t2.active_text, '') AS target_text,
           row_number() OVER (PARTITION BY s2.source_text ORDER BY t2.id) AS rn
    FROM segments s2
    JOIN translations t2 ON t2.segment_id = s2.id AND t2.target_language = @target_language
    WHERE s2.file_id = @file_id
      AND md5(s2.source_text) = ANY(@hashes::text[])
      AND s2.source_text = ANY(@sources::text[])
) ranked
WHERE ranked.rn <= 11
ORDER BY ranked.source_text, ranked.translation_id;

-- name: ListTranslationsForQAPage :many
-- Internal: caller must have tenant-verified the job (GetJobTenant).
-- One page of the job's rows in segment order. A position holds a row and the
-- pieces of its split, whose ids need not follow their order, so the page key
-- is the whole sort key (position, sub-position, segment id). Rows outside
-- @scope are not checked. The page is chosen with no regard to view tasks;
-- `held` says whether a row is one of @view_task_ids' (every row when unset),
-- probed for the page's rows only, so a run kept to tasks costs no more per
-- page than one that is not.
WITH page AS (
    SELECT t.id AS translation_id, s.id AS segment_id, s.position, s.sub_position, s.source_text,
           COALESCE(t.active_text, '') AS target_text,
           COALESCE(s.source_rich_text, '') AS source_rich_text,
           COALESCE(t.active_rich_text, '') AS target_rich_text,
           s.max_length
    FROM segments s
    JOIN translations t ON t.segment_id = s.id AND t.target_language = @target_language
    WHERE s.file_id = @file_id
      AND (s.position, s.sub_position, s.id) > (@after_position::int, @after_sub_position::int, @after_segment_id::bigint)
      AND qa_in_scope(@scope::jsonb, t.locked, t.origin::text, t.tm_match_percent, t.origin_edited, t.status::text, t.active_text)
    ORDER BY s.position, s.sub_position, s.id
    LIMIT @page_size
)
SELECT page.translation_id, page.segment_id, page.position, page.sub_position, page.source_text,
       page.target_text, page.source_rich_text, page.target_rich_text, page.max_length,
       -- A row no task of a ready view holds probes NULL: not held.
       COALESCE(sqlc.narg('view_task_ids')::bigint[] IS NULL OR (SELECT x.view_task_id FROM segment_view_task x
            WHERE x.segment_id = page.segment_id AND x.target_language = @target_language) = ANY(sqlc.narg('view_task_ids')::bigint[]), false)::bool AS held
FROM page
ORDER BY page.position, page.sub_position, page.segment_id;

-- name: UpsertQAResults :exec
-- Internal: caller must have tenant-verified the translations (GetJobTenant).
-- UpsertQAResult for many rows at once; (translation_id, check_type) pairs
-- must be unique within one call.
INSERT INTO qa_results (translation_id, check_type, severity, message)
SELECT unnest(@translation_ids::bigint[]), unnest(@check_types::text[]), unnest(@severities::text[]), unnest(@messages::text[])
ON CONFLICT (translation_id, check_type)
DO UPDATE SET
    severity      = EXCLUDED.severity,
    message       = EXCLUDED.message,
    created_at    = now(),
    ignored       = qa_results.ignored AND qa_results.message = EXCLUDED.message,
    ignored_by    = CASE WHEN qa_results.message = EXCLUDED.message THEN qa_results.ignored_by END,
    ignored_at    = CASE WHEN qa_results.message = EXCLUDED.message THEN qa_results.ignored_at END;

-- name: PruneQAResultsForTranslations :exec
-- Internal: caller must have tenant-verified the translations (GetJobTenant).
-- PruneQAResultsForTranslation for many rows: removes each row's findings
-- whose check is not among its (keep_ids, keep_check_types) pairs.
DELETE FROM qa_results qr
WHERE qr.translation_id = ANY(@translation_ids::bigint[])
  AND NOT EXISTS (
      SELECT 1
      FROM (SELECT unnest(@keep_ids::bigint[]) AS id, unnest(@keep_check_types::text[]) AS check_type) k
      WHERE k.id = qr.translation_id AND k.check_type = qr.check_type
  );

-- name: CountQAProfileReferences :one
-- Count how many settings profiles reference this QA profile.
-- Used to warn before deletion.
SELECT count(*)::int AS count
FROM settings_profiles
WHERE qa_profile_id = $1
  AND settings_profile_live(settings_profiles.id);


-- name: ListIgnoredQAResultsForTranslations :many
-- Internal: caller must have tenant-verified the job (GetJobTenant) and pass
-- ids of its rows. The ignored findings of those rows, for the per-finding
-- ignore of a batch check.
SELECT translation_id, check_type, message
FROM qa_results
WHERE translation_id = ANY(@ids::bigint[]) AND ignored;

-- name: ListTranslationFilesForQA :many
-- @view_task_ids, when set, keeps the rows those filtered view tasks hold.
-- The file of each translation of @ids among the files of @file_ids in one
-- target language: a multi-file QA run on a selection sends each job only
-- its own rows. Tenant scoping is structural via files→projects.
SELECT t.id AS translation_id, s.file_id
FROM translations t
JOIN segments s ON s.id = t.segment_id
JOIN files f ON f.id = s.file_id
JOIN projects p ON p.id = f.project_id
WHERE t.id = ANY(@ids::bigint[]) AND s.file_id = ANY(@file_ids::bigint[])
  AND t.target_language = @target_language AND p.tenant_id = @tenant_id
  AND (sqlc.narg('view_task_ids')::bigint[] IS NULL OR (SELECT x.view_task_id FROM segment_view_task x WHERE x.segment_id = s.id AND x.target_language = t.target_language) = ANY(sqlc.narg('view_task_ids')::bigint[]));

-- ============================================================
-- HTML QA report
-- ============================================================

-- name: GetQAReportHeader :one
-- The project, source language and QA profile name of an HTML QA report on
-- @file_id's project.
SELECT p.name AS project_name, p.source_language, qp.name AS qa_profile_name
FROM files f
JOIN projects p ON p.id = f.project_id
JOIN settings_profiles sp ON sp.id = p.settings_profile_id
LEFT JOIN qa_profiles qp ON qp.id = sp.qa_profile_id
WHERE f.id = @file_id AND p.tenant_id = @tenant_id;

-- name: ListQAReportFiles :many
-- The files of @file_ids, in the order given, with their counts in one target
-- language: rows in the job's QA scope, rows it leaves out, rows with an open
-- finding, and open findings by severity and ignored ones, all of rows in
-- scope. @view_task_ids, when set, counts the rows those filtered view tasks
-- hold. Tenant scoping is structural via files→projects.
SELECT f.id AS file_id, f.name AS file_name,
       COALESCE(qs.scope, '{}'::jsonb)::jsonb AS scope,
       COALESCE(rc.segments, 0)::int AS segments,
       COALESCE(rc.excluded, 0)::int AS excluded,
       COALESCE(rc.open_segments, 0)::int AS open_segments,
       COALESCE(fc.errors, 0)::int AS errors,
       COALESCE(fc.warnings, 0)::int AS warnings,
       COALESCE(fc.infos, 0)::int AS infos,
       COALESCE(fc.ignored, 0)::int AS ignored
FROM files f
JOIN projects p ON p.id = f.project_id
LEFT JOIN qa_job_scopes qs ON qs.file_id = f.id AND qs.target_language = @target_language
LEFT JOIN LATERAL (
    SELECT count(*) FILTER (WHERE r.in_scope) AS segments,
           count(*) FILTER (WHERE NOT r.in_scope) AS excluded,
           count(*) FILTER (WHERE r.in_scope AND EXISTS (
               SELECT 1 FROM qa_results q WHERE q.translation_id = r.id AND NOT q.ignored
           )) AS open_segments
    FROM (
        SELECT t.id, qa_in_scope(COALESCE(qs.scope, '{}'::jsonb), t.locked, t.origin::text, t.tm_match_percent, t.origin_edited, t.status::text, t.active_text) AS in_scope
        FROM segments s
        JOIN translations t ON t.segment_id = s.id AND t.target_language = @target_language
        WHERE s.file_id = f.id
          AND (sqlc.narg('view_task_ids')::bigint[] IS NULL OR (SELECT x.view_task_id FROM segment_view_task x WHERE x.segment_id = s.id AND x.target_language = t.target_language) = ANY(sqlc.narg('view_task_ids')::bigint[]))
    ) r
) rc ON true
LEFT JOIN LATERAL (
    SELECT count(*) FILTER (WHERE NOT qr.ignored AND qr.severity = 'error') AS errors,
           count(*) FILTER (WHERE NOT qr.ignored AND qr.severity = 'warning') AS warnings,
           count(*) FILTER (WHERE NOT qr.ignored AND qr.severity = 'info') AS infos,
           count(*) FILTER (WHERE qr.ignored) AS ignored
    FROM qa_results qr
    JOIN translations t ON t.id = qr.translation_id AND t.target_language = @target_language
    JOIN segments s ON s.id = t.segment_id
    WHERE s.file_id = f.id
      AND (sqlc.narg('view_task_ids')::bigint[] IS NULL OR (SELECT x.view_task_id FROM segment_view_task x WHERE x.segment_id = s.id AND x.target_language = t.target_language) = ANY(sqlc.narg('view_task_ids')::bigint[]))
      AND qa_in_scope(COALESCE(qs.scope, '{}'::jsonb), t.locked, t.origin::text, t.tm_match_percent, t.origin_edited, t.status::text, t.active_text)
) fc ON true
WHERE f.id = ANY(@file_ids::bigint[]) AND p.tenant_id = @tenant_id
ORDER BY array_position(@file_ids::bigint[], f.id);

-- name: ListQAReportRowsPage :many
-- One page of a file's segments that have findings in one target language,
-- each with its source and target text and every finding, for an HTML QA
-- report. The page key is on segments alone (position, sub-position, id),
-- which idx_segments_file_position seeks; a segment's findings are never
-- split across two pages. The page is chosen with no regard to view tasks;
-- `held` says whether a segment is one of @view_task_ids' (every one when
-- unset), probed for the page's segments only.
WITH page AS (
    SELECT s.id AS segment_id, s.position, s.sub_position, s.source_text,
           t.id AS translation_id, COALESCE(t.active_text, '') AS target_text
    FROM segments s
    JOIN translations t ON t.segment_id = s.id AND t.target_language = @target_language
    JOIN files f ON f.id = s.file_id
    JOIN projects p ON p.id = f.project_id
    LEFT JOIN qa_job_scopes qs ON qs.file_id = f.id AND qs.target_language = t.target_language
    WHERE s.file_id = @file_id AND p.tenant_id = @tenant_id
      AND (s.position, s.sub_position, s.id) > (@after_position::int, @after_sub_position::int, @after_segment_id::bigint)
      AND EXISTS (SELECT 1 FROM qa_results q WHERE q.translation_id = t.id)
      AND qa_in_scope(COALESCE(qs.scope, '{}'::jsonb), t.locked, t.origin::text, t.tm_match_percent, t.origin_edited, t.status::text, t.active_text)
    ORDER BY s.position, s.sub_position, s.id
    LIMIT @page_size
)
SELECT page.segment_id, page.position, page.sub_position, page.source_text, page.target_text,
       qr.severity, qr.check_type, qr.message, qr.ignored,
       -- A row no task of a ready view holds probes NULL: not held.
       COALESCE(sqlc.narg('view_task_ids')::bigint[] IS NULL OR (SELECT x.view_task_id FROM segment_view_task x
            WHERE x.segment_id = page.segment_id AND x.target_language = @target_language) = ANY(sqlc.narg('view_task_ids')::bigint[]), false)::bool AS held
FROM page
JOIN qa_results qr ON qr.translation_id = page.translation_id
ORDER BY page.position, page.sub_position, page.segment_id, qr.severity, qr.check_type;

-- ============================================================
-- QA scope
-- ============================================================

-- name: FilterTranslationIDsInQAScope :many
-- Internal: caller must have tenant-verified the translations (rows of a
-- GetJobTenant job). The ids of @ids inside @scope.
SELECT t.id
FROM translations t
WHERE t.id = ANY(@ids::bigint[])
  AND qa_in_scope(@scope::jsonb, t.locked, t.origin::text, t.tm_match_percent, t.origin_edited, t.status::text, t.active_text);

-- name: CountTranslationsOutOfQAScope :one
-- @view_task_ids, when set, keeps the rows those filtered view tasks hold.
-- Internal: caller must have tenant-verified the job (GetJobTenant).
-- How many of the job's rows @scope leaves out.
SELECT count(*)::int
FROM translations t
JOIN segments s ON s.id = t.segment_id
WHERE s.file_id = @file_id AND t.target_language = @target_language
  AND (sqlc.narg('view_task_ids')::bigint[] IS NULL OR (SELECT x.view_task_id FROM segment_view_task x WHERE x.segment_id = s.id AND x.target_language = t.target_language) = ANY(sqlc.narg('view_task_ids')::bigint[]))
  AND NOT qa_in_scope(@scope::jsonb, t.locked, t.origin::text, t.tm_match_percent, t.origin_edited, t.status::text, t.active_text);

-- name: SetJobQARunScope :exec
-- Internal: caller must have tenant-verified the job (GetJobTenant).
-- The one-off scope of the job's last QA run; NULL when it ran in the QA
-- profile's scope.
UPDATE jobs SET qa_run_scope = sqlc.narg(scope)::jsonb WHERE id = @id;

-- name: ListFilesHeldByViewTasks :many
-- Internal: the files in which these created tasks of ready filtered views
-- hold a row, read from the view's membership, not its segments: the rest
-- task where a joined task kept rest segments, a filtered task where a row
-- of the joined task is its. The caller resolved the tasks for its tenant.
SELECT DISTINCT j.file_id
FROM task_view_tasks vt
JOIN task_views v ON v.id = vt.task_view_id AND v.state = 'ready'
JOIN task_view_members m ON m.task_view_id = v.id
JOIN jobs j ON j.current_step_id = m.job_step_assignment_id
WHERE vt.id = ANY(@view_task_ids::bigint[])
  AND ((vt.kind = 'rest' AND m.rest_segments > 0)
    OR (vt.kind <> 'rest' AND EXISTS (SELECT 1 FROM task_view_rows r
                                      WHERE r.job_step_assignment_id = m.job_step_assignment_id AND r.task_view_task_id = vt.id)));
