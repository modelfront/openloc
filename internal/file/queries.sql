-- name: CreateFile :one
-- inline_html is nil-keeps-default (on): a struct literal that omits it must
-- not parse a file as plain text. xlsx_layout is NULL for every file but an
-- Excel workbook the uploader laid out (parser.XLSXLayout). xml_limit is NULL
-- for every file but a generic XML file whose uploader said where its
-- character limit is stored (parser.XMLLimit). segmentation is
-- the rule set the file was split with (segmentation.Snapshot); NULL means
-- the conservative built-in set. filter_profile is the filter profile the
-- file was imported with (filterprofile.Snapshot); NULL for a format without
-- filter profiles. count_numbers_as_words is the word-count choice the file
-- was counted with (wordcount.Options); nil keeps the default (on).
-- size_bytes is the uploaded file's size; nil is 0.
INSERT INTO files (project_id, name, format, storage_path, segment_count, inline_html, xlsx_layout, xml_limit, segmentation, filter_profile, count_numbers_as_words, size_bytes)
VALUES ($1, $2, $3, $4, $5, COALESCE(sqlc.narg('inline_html')::bool, true), sqlc.narg('xlsx_layout')::jsonb, sqlc.narg('xml_limit')::jsonb, sqlc.narg('segmentation')::jsonb, sqlc.narg('filter_profile')::jsonb, COALESCE(sqlc.narg('count_numbers_as_words')::bool, true), COALESCE(sqlc.narg('size_bytes')::bigint, 0))
RETURNING *;

-- name: LockFileTenant :one
-- Locks the file row for the rest of the transaction. The layout change and
-- publish both take it, so one waits for the other. Tenant-scoped through the
-- file's project.
SELECT f.* FROM files f
JOIN projects p ON p.id = f.project_id
WHERE f.id = @id AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL
FOR UPDATE OF f;

-- name: FileLayoutEditable :one
-- A file's layout may change while its project is a draft and it has no jobs
-- yet; a publish that failed part-way leaves a draft with some files under
-- jobs. Run after LockFileTenant, so it sees the jobs a publish committed.
SELECT COALESCE(p.status = 'draft' AND NOT EXISTS (SELECT 1 FROM jobs j WHERE j.file_id = f.id), false)::bool AS editable
FROM files f
JOIN projects p ON p.id = f.project_id
WHERE f.id = @id AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL;

-- name: FileHasJobs :one
-- Run after LockFileTenant: a publish that waited on the lock sees the jobs
-- the publish before it committed. Tenant-scoped through the file's project.
SELECT EXISTS (
    SELECT 1 FROM jobs j
    JOIN files f ON f.id = j.file_id
    JOIN projects p ON p.id = f.project_id
    WHERE j.file_id = @id AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL
)::bool AS has_jobs;

-- name: UpdateFileXLSXLayout :one
-- Tenant-scoped through the file's project.
UPDATE files f
SET xlsx_layout = @xlsx_layout::jsonb, updated_at = now()
FROM projects p
WHERE f.id = @id AND p.id = f.project_id AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL
RETURNING f.*;

-- name: UpdateFileXMLLimit :one
-- Tenant-scoped through the file's project.
UPDATE files f
SET xml_limit = @xml_limit::jsonb, updated_at = now()
FROM projects p
WHERE f.id = @id AND p.id = f.project_id AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL
RETURNING f.*;

-- name: UpdateFileSegmentation :one
-- A draft file's segmentation snapshot, resolved again at publish when the
-- draft's source language changed after the upload. Tenant-scoped through the
-- file's project.
UPDATE files f
SET segmentation = @segmentation::jsonb, updated_at = now()
FROM projects p
WHERE f.id = @id AND p.id = f.project_id AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL
RETURNING f.*;

-- name: GetFile :one
-- Internal: used by pipeline. For user-facing handlers, use GetFileTenant.
SELECT * FROM files WHERE id = $1;

-- name: GetFileTenant :one
-- Tenant-scoped: returns file only if it belongs to the caller's tenant.
SELECT f.* FROM files f
JOIN projects p ON p.id = f.project_id
WHERE f.id = $1 AND p.tenant_id = $2 AND p.deleted_at IS NULL;

-- name: ListFilesByProject :many
-- Used internally (pipeline, export). For paginated API responses, use ListFilesPaginated.
SELECT * FROM files WHERE project_id = $1 ORDER BY created_at DESC;

-- name: ListFilesPaginated :many
SELECT * FROM files
WHERE project_id = @project_id AND id > @cursor
ORDER BY id
LIMIT @page_limit;

-- name: ListFilesWithoutJobs :many
-- Files uploaded while the project was a draft: stored and segmented, but
-- their translations and jobs are created at publish.
SELECT f.* FROM files f
JOIN projects p ON p.id = f.project_id
WHERE f.project_id = $1 AND p.tenant_id = $2 AND p.deleted_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM jobs j WHERE j.file_id = f.id)
ORDER BY f.created_at, f.id;

-- name: CountFilesByProject :one
SELECT count(*) FROM files WHERE project_id = $1;

-- name: UpdateFileSegmentCount :exec
UPDATE files SET segment_count = $2, updated_at = now() WHERE id = $1;

-- name: RenameFile :one
UPDATE files
SET name = $2, original_name = COALESCE(original_name, name), updated_at = now()
WHERE id = $1
RETURNING *;

-- name: RenameFileTenant :one
-- Tenant-scoped rename: only if file belongs to caller's tenant.
UPDATE files
SET name = @name, original_name = COALESCE(original_name, name), updated_at = now()
WHERE files.id = @id AND project_id IN (SELECT projects.id FROM projects WHERE projects.tenant_id = @tenant_id AND projects.deleted_at IS NULL)
RETURNING *;

-- name: DeleteFile :exec
DELETE FROM files WHERE id = $1;

-- name: DeleteFileTenant :exec
-- Tenant-scoped delete: only if file belongs to caller's tenant.
DELETE FROM files
WHERE files.id = $1 AND project_id IN (SELECT projects.id FROM projects WHERE projects.tenant_id = $2 AND projects.deleted_at IS NULL);

-- name: ListTranslationsByFileForReimport :many
-- Returns the projection the re-import diff needs: segment_key (the match
-- key against incoming trans-unit IDs or review rows), translation
-- id/locked/status + the currently-active rendered target (used to detect
-- "no change" against the incoming target), and the segment's source text,
-- which tells an export of this file from another file's and which the
-- preview and a review file's tag check read, and its position, which
-- gives the editor's segment number, and the row's fill (origin and TM
-- match), which a file's other match replaces. Tenant scoping is enforced by
-- the caller via GetFileTenant before invoking this. held_by_other: a user
-- other than @actor_id (the importer) has the row open.
SELECT t.id AS translation_id,
       s.id AS segment_id,
       s.segment_key AS segment_key,
       s.source_text AS source_text,
       t.locked AS locked,
       t.status AS status,
       t.confirmed_via AS confirmed_via,
       t.active_text AS active_text,
       t.active_rich_text AS active_rich_text,
       s.source_rich_text AS source_rich_text,
       s.position AS position,
       s.sub_position AS sub_position,
       t.origin AS origin,
       t.tm_match_percent AS tm_match_percent,
       translation_held_by_other(t.id, sqlc.narg('actor_id')::bigint) AS held_by_other
FROM translations t
JOIN segments s ON s.id = t.segment_id
WHERE s.file_id = @file_id
  AND t.target_language = @target_language
ORDER BY s.position, s.sub_position;

-- name: UpdateTranslationsFromReimport :many
-- Re-import (XLIFF or review file) of new targets, one statement for all of them. @rows is a
-- JSON array of reimportTextRow (internal/file/reimport.go): each translation
-- takes its incoming text, an edit from outside OpenLoc, with what the file
-- says about it (importState): needs_review when the file says nothing,
-- 'approved' with confirmed_via 'file_import' when the file confirms it, so it
-- stays out of TM; the file's origin and score. A row's locked adds a lock;
-- its unlock removes one where the file unlocks the segment, and no other
-- import removes a lock. status_from_file is set when the file states the
-- status; match_from_file when it records a TM match or an MT fill. A
-- target with neither text nor tags (a segment the translator emptied) clears the
-- row, which takes no text and a 'cleared' history row instead; a tag-only
-- target keeps its empty text. Each other row gets a file_import history row: details holds the file's
-- attributes, @source ('xliff_reimport', 'review_docx' or 'review_xlsx'), and whether the
-- import locked (adds_lock) or unlocked the row. edited_by and the history record the user
-- who ran the import: the text came from outside OpenLoc, the operation from
-- a known user. @vendor_tenant_id is the vendor org the user acts for, if any.
-- A row a user other than @edited_by holds is not written; the ids written
-- are returned. Internal: the ids come from ListTranslationsByFileForReimport
-- on a file the caller resolved tenant-scoped, in the re-import transaction.
WITH input AS (
    SELECT (r->>'id')::bigint                    AS id,
           CASE WHEN r->>'text' = '' AND coalesce(r->>'rich_text', '') = '' THEN NULL
                ELSE r->>'text' END             AS text,
           r->>'rich_text'                       AS rich_text,
           (r->>'status')::translation_status    AS status,
           r->>'confirmed_via'                   AS confirmed_via,
           (r->>'origin')::translation_origin    AS origin,
           (r->>'tm_match_percent')::smallint    AS tm_match_percent,
           COALESCE((r->>'origin_edited')::boolean, false) AS origin_edited,
           (r->>'locked')::boolean               AS locked,
           (r->>'unlock')::boolean               AS unlock,
           (r->>'adds_lock')::boolean            AS adds_lock,
           (r->>'status_from_file')::boolean     AS status_from_file,
           r->'details'                          AS details
    FROM jsonb_array_elements(@rows::jsonb) AS r
), written AS (
    UPDATE translations t
    SET step_edited      = t.step_edited OR t.active_text IS DISTINCT FROM i.text,
        qe_note          = CASE WHEN t.active_text IS DISTINCT FROM i.text THEN NULL ELSE t.qe_note END,
        predict_outcome  = CASE WHEN i.text IS NULL THEN NULL ELSE t.predict_outcome END,
        active_text      = i.text,
        active_rich_text = i.rich_text,
        status           = i.status,
        locked           = CASE WHEN i.unlock THEN false ELSE t.locked OR i.locked END,
        confirmed_via    = CASE WHEN i.status = 'approved' THEN i.confirmed_via ELSE t.confirmed_via END,
        status_from_file = t.status_from_file OR i.status_from_file,
        edited_by        = sqlc.narg('edited_by')::bigint,
        origin           = i.origin,
        tm_match_percent = i.tm_match_percent,
        tm_placeables_replaced = NULL,
        match_from_file  = i.tm_match_percent IS NOT NULL OR i.origin IS NOT DISTINCT FROM 'mt',
        origin_edited    = i.origin_edited,
        updated_at       = now()
    FROM input i
    WHERE t.id = i.id
      AND NOT translation_held_by_other(t.id, sqlc.narg('edited_by')::bigint)
    RETURNING t.id, i.text, i.rich_text, i.tm_match_percent, i.details, i.adds_lock, i.unlock
)
INSERT INTO translation_history (translation_id, kind, text, rich_text, created_by, tm_match_percent,
                                 vendor_tenant_id, details)
SELECT w.id, CASE WHEN w.text IS NULL THEN 'cleared' ELSE 'file_import' END::translation_history_kind,
       w.text, w.rich_text, sqlc.narg('edited_by')::bigint, w.tm_match_percent,
       sqlc.narg('vendor_tenant_id')::bigint,
       coalesce(w.details, '{}'::jsonb)
         || jsonb_build_object('source', @source::text, 'locked', w.adds_lock, 'unlocked', w.unlock)
FROM written w
ORDER BY w.id
RETURNING translation_id;

-- name: UpdateTranslationStatusesFromReimport :many
-- XLIFF re-import of targets whose text is unchanged but whose status in the
-- file differs, one statement for all of them: each translation of @ids takes
-- its status. 'approved' is recorded with its confirmed_via ('file_import',
-- or 'assistant' for the AI assistant's approval; both stay out of TM),
-- except that a person's approval stays a person's, as a lock keeps it.
-- The import writes no text, so @edited_by becomes the editor only of a row it
-- approves; every other row keeps its editor (a draft stays its author's, a
-- pre-translated row the machine's), except an approval without one that the
-- import sends back to review (a propagated copy of a person's text), which
-- gets @edited_by so MT, TM and the AI step never take it for machine text.
-- @locked adds a lock; @unlocks
-- removes one where the file unlocks the segment, and no other import removes
-- a lock. status_from_file is set when the file states the status. A
-- @tm_match_percents entry of 0 or more is the file's TM match for a row
-- OpenLoc filled: the row becomes that match, marked as the file's
-- (match_from_file); -1 keeps the row's fill. A row a
-- user other than @edited_by holds is not written; the ids written are
-- returned. Internal: @ids come from
-- ListTranslationsByFileForReimport on a file the caller resolved
-- tenant-scoped, in the re-import transaction.
UPDATE translations t
SET status        = i.status::translation_status,
    locked        = CASE WHEN i.unlock THEN false ELSE t.locked OR i.locked END,
    confirmed_via = CASE
        WHEN i.status <> 'approved' THEN t.confirmed_via
        WHEN t.status = 'approved' AND t.confirmed_via = 'user' THEN 'user'
        ELSE i.confirmed_via
    END,
    edited_by     = CASE
        WHEN i.status = 'approved' AND t.status <> 'approved' THEN sqlc.narg('edited_by')::bigint
        WHEN i.status = 'needs_review' AND t.status = 'approved' THEN coalesce(t.edited_by, sqlc.narg('edited_by')::bigint)
        ELSE t.edited_by
    END,
    status_from_file = t.status_from_file OR i.status_from_file,
    origin           = CASE WHEN i.tm_match_percent >= 0 THEN 'tm'::translation_origin ELSE t.origin END,
    tm_match_percent = CASE WHEN i.tm_match_percent >= 0 THEN i.tm_match_percent ELSE t.tm_match_percent END,
    origin_edited    = CASE WHEN i.tm_match_percent >= 0 THEN false ELSE t.origin_edited END,
    match_from_file  = CASE WHEN i.tm_match_percent >= 0 THEN true ELSE t.match_from_file END,
    updated_at    = now()
FROM (
    SELECT unnest(@ids::bigint[])               AS id,
           unnest(@statuses::text[])            AS status,
           unnest(@confirmed_vias::text[])      AS confirmed_via,
           unnest(@locked::bool[])              AS locked,
           unnest(@unlocks::bool[])             AS unlock,
           unnest(@status_from_file::bool[])    AS status_from_file,
           unnest(@tm_match_percents::smallint[]) AS tm_match_percent
) i
WHERE t.id = i.id
  AND NOT translation_held_by_other(t.id, sqlc.narg('edited_by')::bigint)
RETURNING t.id;

-- name: InsertImportStatusHistory :exec
-- One text-less history row per status a re-import set (approved,
-- auto_approved or unconfirmed). @rows is a JSON array of
-- reimportStatusRow (internal/file/reimport.go). details holds the file's
-- attributes, @source ('xliff_reimport', 'review_docx' or 'review_xlsx'), whether the import locked or
-- unlocked the row, and lock_only when the status stayed and only the lock
-- changed. @vendor_tenant_id is the vendor org the importer acts for, if any.
-- Internal: the ids are translations the caller's re-import wrote, in its
-- transaction.
INSERT INTO translation_history (translation_id, kind, created_by, vendor_tenant_id, details)
SELECT (r->>'id')::bigint, (r->>'kind')::translation_history_kind, sqlc.narg('created_by')::bigint,
       sqlc.narg('vendor_tenant_id')::bigint,
       coalesce(r->'details', '{}'::jsonb)
         || jsonb_build_object('source', @source::text,
                               'locked', (r->>'locked')::boolean,
                               'unlocked', (r->>'unlocked')::boolean,
                               'lock_only', (r->>'lock_only')::boolean)
FROM jsonb_array_elements(@rows::jsonb) AS r;

-- name: ImportBilingualTargets :execrows
-- Bilingual import (XLIFF, PO, XLSX), one target language in one statement:
-- stamps each (segment, @target_language) translation with the imported
-- text and what the file says about it, and records the file_import history
-- row. @rows is a JSON array of importRow (internal/file/bilingual_import.go):
-- status, origin, tm_match_percent, locked and confirmed_via come from the
-- file, status_from_file says the file had a status to read,
-- match_from_file that it recorded a TM match or an MT fill, details holds
-- its raw attributes. Internal: the segment ids are the
-- segments the upload just created, in its transaction.
WITH input AS (
    SELECT (r->>'segment_id')::bigint                AS segment_id,
           r->>'text'                                AS text,
           r->>'rich_text'                           AS rich_text,
           (r->>'status')::translation_status        AS status,
           (r->>'origin')::translation_origin        AS origin,
           (r->>'tm_match_percent')::smallint        AS tm_match_percent,
           COALESCE((r->>'origin_edited')::boolean, false) AS origin_edited,
           (r->>'locked')::boolean                   AS locked,
           r->>'confirmed_via'                       AS confirmed_via,
           (r->>'status_from_file')::boolean        AS status_from_file,
           r->'details'                              AS details
    FROM jsonb_array_elements(@rows::jsonb) AS r
), stamped AS (
    UPDATE translations t
    SET active_text      = i.text,
        active_rich_text = i.rich_text,
        status           = i.status,
        origin           = i.origin,
        tm_match_percent = i.tm_match_percent,
        tm_placeables_replaced = NULL,
        match_from_file  = i.tm_match_percent IS NOT NULL OR i.origin IS NOT DISTINCT FROM 'mt',
        origin_edited    = i.origin_edited,
        locked           = i.locked,
        confirmed_via    = i.confirmed_via,
        status_from_file = i.status_from_file,
        updated_at       = now()
    FROM input i
    WHERE t.segment_id = i.segment_id AND t.target_language = @target_language
    RETURNING t.id, i.text, i.rich_text, i.tm_match_percent, i.details
)
INSERT INTO translation_history (translation_id, kind, text, rich_text, created_by, tm_match_percent, details)
SELECT stamped.id, 'file_import', stamped.text, stamped.rich_text, @created_by::bigint,
       stamped.tm_match_percent, stamped.details
FROM stamped;

-- name: LockProjectStatusForIngest :one
-- An upload reads the project's status and archive state under a share lock,
-- so neither can change until the file and its jobs commit.
SELECT status, (archived_at IS NOT NULL)::bool AS archived FROM projects
WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL
FOR SHARE;
