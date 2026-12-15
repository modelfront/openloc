-- name: ListCommentsByTranslation :many
-- LEFT JOIN: a NULL user_id is an AI/system comment — the
-- frontend renders those authored "AI". from_segment is the number of the row
-- a comment was written on, when a join moved it here. An author's email is
-- shown only with @show_emails and only for a member of @tenant_id. A comment
-- written for a vendor names the vendor org (author_vendor_name) and never the
-- person, except to that vendor's own people (@viewer_vendor_id); the same
-- holds for who resolved a thread, and for the reviewer (external_author) of
-- a comment a vendor member imported from a review file.
-- A deleted first comment of a thread with a live reply is listed as a
-- placeholder: deleted, with no content and no author.
-- A thread a vendor started and has not shared is listed only for that
-- vendor's people, marked internal. So is a vendor-only reply in a thread
-- others read: listed for its vendor's people alone, marked internal.
SELECT sc.id, sc.translation_id, sc.parent_id, sc.user_id,
       CASE WHEN sc.deleted_at IS NULL THEN sc.content ELSE '' END::text AS content,
       sc.created_at, sc.updated_at, (sc.deleted_at IS NOT NULL)::bool AS deleted,
       u.name AS author_name, ue.email AS author_email, cv.name AS author_vendor_name, sc.from_segment,
       se.external_author,
       sc.resolved_at, ru.name AS resolved_by_name, rv.name AS resolved_by_vendor_name,
       sc.anchor_side, sc.anchor_start, sc.anchor_end, sc.anchor_quote,
       ((root.vendor_tenant_id IS NOT NULL AND root.shared_at IS NULL) OR sc.vendor_only)::bool AS internal
FROM segment_comments sc
JOIN segment_comments root ON root.id = COALESCE(sc.parent_id, sc.id)
LEFT JOIN users u ON u.id = sc.user_id AND sc.deleted_at IS NULL
  AND (sc.vendor_tenant_id IS NULL OR sc.vendor_tenant_id = sqlc.narg('viewer_vendor_id')::bigint)
LEFT JOIN segment_comments se ON se.id = sc.id AND sc.deleted_at IS NULL
  AND (sc.vendor_tenant_id IS NULL OR sc.vendor_tenant_id = sqlc.narg('viewer_vendor_id')::bigint)
LEFT JOIN users ue ON ue.id = sc.user_id AND @show_emails::bool AND sc.vendor_tenant_id IS NULL
  AND sc.deleted_at IS NULL
  AND EXISTS (SELECT 1 FROM memberships m WHERE m.user_id = sc.user_id AND m.tenant_id = @tenant_id)
LEFT JOIN tenants cv ON cv.id = sc.vendor_tenant_id AND sc.deleted_at IS NULL
  AND sc.vendor_tenant_id IS DISTINCT FROM sqlc.narg('viewer_vendor_id')::bigint
LEFT JOIN users ru ON ru.id = sc.resolved_by
  AND (sc.resolved_by_vendor_tenant_id IS NULL OR sc.resolved_by_vendor_tenant_id = sqlc.narg('viewer_vendor_id')::bigint)
LEFT JOIN tenants rv ON rv.id = sc.resolved_by_vendor_tenant_id
  AND sc.resolved_by_vendor_tenant_id IS DISTINCT FROM sqlc.narg('viewer_vendor_id')::bigint
WHERE sc.translation_id = @translation_id
  AND (sc.deleted_at IS NULL OR (sc.parent_id IS NULL AND segment_comment_has_live_reply(sc.id, sqlc.narg('viewer_vendor_id')::bigint)))
  AND segment_comment_visible(root.vendor_tenant_id, root.shared_at, sc.vendor_tenant_id, sc.vendor_only, sqlc.narg('viewer_vendor_id')::bigint)
ORDER BY sc.created_at ASC, sc.id ASC;

-- name: ListCommentsByTranslationIDs :many
-- Internal: batched comment fetch for the <comments> segment-prompt placeholder.
-- Called only when the tenant's segment prompt uses the
-- token; the translation IDs come from a file the caller already resolved
-- tenant-scoped.
-- Oldest first per translation, so the rendered block reads chronologically.
-- A vendor's internal threads and vendor-only replies are left out: the
-- prompt runs for the client.
SELECT sc.translation_id, sc.content
FROM segment_comments sc
JOIN segment_comments root ON root.id = COALESCE(sc.parent_id, sc.id)
WHERE sc.translation_id = ANY($1::bigint[]) AND sc.deleted_at IS NULL
  AND segment_comment_visible(root.vendor_tenant_id, root.shared_at, sc.vendor_tenant_id, sc.vendor_only, NULL::bigint)
ORDER BY sc.translation_id, sc.created_at ASC;

-- name: ListCommentsForReviewExport :many
-- Internal: the translation ids come from a file the caller resolved
-- tenant-scoped (the review-file export of one job).
-- The live comments of a job's translations in threads that are not
-- resolved, oldest first, a reply as a comment of its own, with what names
-- their author as ListCommentsByTranslation does: a reviewer without an
-- account (external_author), else the person, or the vendor org for a
-- comment written for a vendor other than the viewer's (@viewer_vendor_id),
-- whose reviewer is masked too. No emails: the file leaves OpenLoc. A
-- vendor's internal threads and vendor-only replies go only into a file that
-- vendor's people export.
SELECT sc.translation_id, sc.content, sc.created_at, sc.user_id,
       se.external_author,
       u.name AS author_name, cv.name AS author_vendor_name
FROM segment_comments sc
JOIN segment_comments root ON root.id = COALESCE(sc.parent_id, sc.id)
LEFT JOIN users u ON u.id = sc.user_id
  AND (sc.vendor_tenant_id IS NULL OR sc.vendor_tenant_id = sqlc.narg('viewer_vendor_id')::bigint)
LEFT JOIN segment_comments se ON se.id = sc.id
  AND (sc.vendor_tenant_id IS NULL OR sc.vendor_tenant_id = sqlc.narg('viewer_vendor_id')::bigint)
LEFT JOIN tenants cv ON cv.id = sc.vendor_tenant_id
  AND sc.vendor_tenant_id IS DISTINCT FROM sqlc.narg('viewer_vendor_id')::bigint
WHERE sc.translation_id = ANY(@translation_ids::bigint[]) AND sc.deleted_at IS NULL
  AND root.resolved_at IS NULL
  AND segment_comment_visible(root.vendor_tenant_id, root.shared_at, sc.vendor_tenant_id, sc.vendor_only, sqlc.narg('viewer_vendor_id')::bigint)
ORDER BY sc.translation_id, sc.created_at ASC, sc.id ASC;

-- name: CreateComment :one
-- @vendor_tenant_id is the vendor the author acts for, if any. A reply names
-- the first comment of its thread (@parent_id), which must be on the same
-- translation, still shown and one the author may read; else nothing is
-- inserted (pgx.ErrNoRows). A reply reopens a resolved thread.
-- A thread a vendor's member starts is internal to the vendor unless @shared.
-- A vendor member's reply with @vendor_only is read by that vendor alone, in
-- a thread others read too; it does not reopen the thread, so nobody sees a
-- thread reopen for a reply they cannot read.
WITH parent AS (
  SELECT p.id FROM segment_comments p
  WHERE p.id = sqlc.narg('parent_id')::bigint AND p.translation_id = @translation_id::bigint
    AND p.parent_id IS NULL
    AND (p.deleted_at IS NULL OR segment_comment_has_live_reply(p.id, sqlc.narg('vendor_tenant_id')::bigint))
    AND segment_comment_thread_visible(p.vendor_tenant_id, p.shared_at, sqlc.narg('vendor_tenant_id')::bigint)
), reopened AS (
  UPDATE segment_comments rc
  SET resolved_at = NULL, resolved_by = NULL, resolved_by_vendor_tenant_id = NULL, updated_at = now()
  WHERE rc.id = (SELECT id FROM parent) AND rc.resolved_at IS NOT NULL AND NOT @vendor_only::bool
)
INSERT INTO segment_comments (translation_id, user_id, content, vendor_tenant_id, parent_id,
                              anchor_side, anchor_start, anchor_end, anchor_quote, shared_at, vendor_only)
SELECT @translation_id::bigint, sqlc.narg('user_id')::bigint, @content::text,
       sqlc.narg('vendor_tenant_id')::bigint, sqlc.narg('parent_id')::bigint,
       sqlc.narg('anchor_side')::text, sqlc.narg('anchor_start')::int, sqlc.narg('anchor_end')::int,
       sqlc.narg('anchor_quote')::text,
       CASE WHEN @shared::bool AND sqlc.narg('vendor_tenant_id')::bigint IS NOT NULL
                 AND sqlc.narg('parent_id')::bigint IS NULL THEN now() END,
       @vendor_only::bool AND sqlc.narg('vendor_tenant_id')::bigint IS NOT NULL
         AND sqlc.narg('parent_id')::bigint IS NOT NULL
WHERE sqlc.narg('parent_id')::bigint IS NULL OR EXISTS (SELECT 1 FROM parent)
RETURNING *;

-- name: GetCommentThreadRoot :one
-- The first comment of the thread a comment is in (itself, or its parent),
-- and whether the thread is internal to the viewer's vendor. Scoped to the
-- translation the caller resolved tenant-scoped; a thread the viewer may not
-- read is not found.
SELECT root.id AS root_id, (root.vendor_tenant_id IS NOT NULL AND root.shared_at IS NULL)::bool AS internal
FROM segment_comments c
JOIN segment_comments root ON root.id = COALESCE(c.parent_id, c.id)
WHERE c.id = @id AND c.translation_id = @translation_id
  AND segment_comment_visible(root.vendor_tenant_id, root.shared_at, c.vendor_tenant_id, c.vendor_only, sqlc.narg('viewer_vendor_id')::bigint);

-- name: ResolveCommentThread :execrows
-- Anyone who may open the segment may resolve a thread they may read. @id
-- must be the first comment of a thread that is still shown, on the caller's
-- translation. @vendor_tenant_id is the vendor the caller acts for, if any.
UPDATE segment_comments
SET resolved_at = now(), resolved_by = @user_id,
    resolved_by_vendor_tenant_id = sqlc.narg('vendor_tenant_id')::bigint, updated_at = now()
WHERE id = @id AND translation_id = @translation_id AND parent_id IS NULL
  AND (deleted_at IS NULL OR segment_comment_has_live_reply(id, sqlc.narg('vendor_tenant_id')::bigint))
  AND segment_comment_thread_visible(vendor_tenant_id, shared_at, sqlc.narg('vendor_tenant_id')::bigint);

-- name: ReopenCommentThread :execrows
UPDATE segment_comments
SET resolved_at = NULL, resolved_by = NULL, resolved_by_vendor_tenant_id = NULL, updated_at = now()
WHERE id = @id AND translation_id = @translation_id AND parent_id IS NULL
  AND (deleted_at IS NULL OR segment_comment_has_live_reply(id, sqlc.narg('viewer_vendor_id')::bigint))
  AND segment_comment_thread_visible(vendor_tenant_id, shared_at, sqlc.narg('viewer_vendor_id')::bigint);

-- name: ShareCommentThread :execrows
-- A vendor's member shares a thread of their vendor with the client, for
-- good. @id must be the first comment of an internal thread of
-- @vendor_tenant_id that is still shown, on the caller's translation.
UPDATE segment_comments
SET shared_at = now(), updated_at = now()
WHERE id = @id AND translation_id = @translation_id AND parent_id IS NULL
  AND vendor_tenant_id = @vendor_tenant_id::bigint AND shared_at IS NULL
  AND (deleted_at IS NULL OR segment_comment_has_live_reply(id));

-- name: ShareVendorThreadsOfJob :execrows
-- Internal: NOT tenant-scoped. @job_id is the job whose step the vendor
-- delivers, resolved tenant-scoped by the caller, in the delivery's
-- transaction.
-- Shares the vendor's open internal threads of the job with the client. A
-- resolved thread stays internal: the vendor settled it among its people.
-- Starts from the vendor's open internal threads, which are few, not from
-- the job's segments.
UPDATE segment_comments sc
SET shared_at = now(), updated_at = now()
WHERE sc.vendor_tenant_id = @vendor_tenant_id::bigint AND sc.parent_id IS NULL AND sc.shared_at IS NULL
  AND sc.resolved_at IS NULL
  AND (sc.deleted_at IS NULL OR segment_comment_has_live_reply(sc.id))
  AND EXISTS (
    SELECT 1 FROM translations t
    JOIN segments s ON s.id = t.segment_id
    JOIN jobs j ON j.file_id = s.file_id AND j.target_language = t.target_language
    WHERE t.id = sc.translation_id AND j.id = @job_id);

-- name: CountVendorInternalThreads :many
-- The open internal threads @vendor_tenant_id has on each of @job_ids, the
-- ones a delivery may share: what ShareVendorThreadsOfJob would share. Scoped
-- to the vendor's client; a job with none is left out. Starts from the
-- vendor's open internal threads, which are few, not from the jobs' segments.
SELECT j.id AS job_id, COUNT(sc.id)::int AS open_threads
FROM segment_comments sc
JOIN translations t ON t.id = sc.translation_id
JOIN segments s ON s.id = t.segment_id
JOIN jobs j ON j.file_id = s.file_id AND j.target_language = t.target_language
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
WHERE sc.vendor_tenant_id = @vendor_tenant_id::bigint AND sc.parent_id IS NULL AND sc.shared_at IS NULL
  AND sc.resolved_at IS NULL
  AND (sc.deleted_at IS NULL OR segment_comment_has_live_reply(sc.id))
  AND j.id = ANY(@job_ids::bigint[])
  AND p.tenant_id = @client_tenant_id AND p.deleted_at IS NULL
GROUP BY j.id
ORDER BY j.id;

-- name: InsertImportedComments :execrows
-- Internal: NOT tenant-scoped. The translation ids come from
-- ListTranslationsByFileForReimport on a file the caller resolved
-- tenant-scoped, in the import transaction.
-- Comments from an imported review file, one statement for all of them.
-- @rows is a JSON array of {translation_id, content, external_author}: the
-- comment is the importer's (@user_id, @vendor_tenant_id), external_author
-- names the reviewer who wrote it. A comment whose wording, spacing aside, is
-- any comment the translation has or had is skipped: the export carries the
-- segment's own comments, so they never come back as the reviewer's, nor
-- after someone deleted them, and importing a file twice adds nothing. A
-- stored comment with a mention never equals its text in the file, which
-- holds the name: the caller leaves those out of @rows
-- (ListMentionCommentsByTranslationIDs).
-- Comments a vendor's member imports are that vendor's internal threads, like
-- the ones its people write in the editor: shared_at NULL.
-- Returns the number added.
INSERT INTO segment_comments (translation_id, user_id, content, vendor_tenant_id, external_author, shared_at)
SELECT DISTINCT ON (i.translation_id, i.content)
       i.translation_id, @user_id::bigint, i.content, sqlc.narg('vendor_tenant_id')::bigint, i.external_author,
       CASE WHEN sqlc.narg('vendor_tenant_id')::bigint IS NULL THEN now() END
FROM (
    SELECT (r->>'translation_id')::bigint AS translation_id,
           r->>'content'                  AS content,
           nullif(r->>'external_author', '') AS external_author
    FROM jsonb_array_elements(@rows::jsonb) AS r
) i
WHERE NOT EXISTS (
    SELECT 1 FROM segment_comments c
    WHERE c.translation_id = i.translation_id
      AND btrim(regexp_replace(c.content, '\s+', ' ', 'g')) = btrim(regexp_replace(i.content, '\s+', ' ', 'g'))
)
ORDER BY i.translation_id, i.content;

-- name: ListMentionCommentsByTranslationIDs :many
-- Internal: NOT tenant-scoped. The translation ids come from
-- ListTranslationsByFileForReimport on a file the caller resolved
-- tenant-scoped.
-- The comments these translations have or had whose text holds a mention
-- token: what a review file shows by name, so the import knows them again.
SELECT translation_id, content
FROM segment_comments
WHERE translation_id = ANY(@translation_ids::bigint[])
  AND content ~ '@\[(user|vendor):\d+\]';

-- name: CreateAIComment :one
-- AI/system-authored comment (user_id NULL) — written by the QE+APE step for
-- the LLM's `comment` output field.
INSERT INTO segment_comments (translation_id, user_id, content)
VALUES ($1, NULL, $2)
RETURNING *;

-- name: CreateAICommentUnlessDuplicate :execrows
-- Internal: NOT tenant-scoped. The translation id must come from a
-- tenant-resolved AI step run (rows listed from a file loaded with
-- GetFileTenant); never call it with an id straight off a request.
-- The AI step's comment write: an AI comment, unless the translation already
-- carries a live AI comment with exactly this wording. A comment-only review
-- runs over the same segments on every re-run, so without the check each run
-- would repeat the remarks of the last. Returns 0 when it was a duplicate.
-- A remark the system resolved when its translation was cleared is about the
-- old text, so it does not count; one a person resolved does, and stays settled.
INSERT INTO segment_comments (translation_id, user_id, content)
SELECT @translation_id, NULL, @content::text
WHERE NOT EXISTS (
  SELECT 1 FROM segment_comments c
  WHERE c.translation_id = @translation_id
    AND c.user_id IS NULL
    AND c.deleted_at IS NULL
    AND NOT (c.resolved_at IS NOT NULL AND c.resolved_by IS NULL)
    AND c.content = @content::text
);

-- name: DeleteAICommentsForTranslations :exec
-- Internal: NOT tenant-scoped. The translation ids must already come from a
-- tenant-resolved clear (the three callers pass ids RETURNed by their own
-- ClearTranslations* query, or one id that passed GetTranslationTenant).
-- Never call it with ids straight off a request.
-- Drop the AI-authored remarks on a set of translations (the QE+APE step
-- writes them from its `comment` field).
--
-- Called wherever a translation's text is thrown away: the remark describes a
-- specific translation, so once that text is gone the remark points at nothing.
--
-- `user_id IS NULL` is the AI marker, and the reason this is not a blanket
-- delete: a person's comment is about the SEGMENT and outlives any one
-- translation of it. Removing it would destroy their work with no undo.
-- For the same reason an AI remark people replied to stays, resolved by the
-- system (resolved_by NULL, also when a person had resolved it): deleting it
-- would cascade to their replies, and it is about text that is gone.
-- AI comments are always the first comment of a thread.
WITH discussed AS (
  UPDATE segment_comments d
  SET resolved_at = COALESCE(d.resolved_at, now()), resolved_by = NULL,
      resolved_by_vendor_tenant_id = NULL, updated_at = now()
  WHERE d.translation_id = ANY(@translation_ids::bigint[]) AND d.user_id IS NULL
    AND segment_comment_has_live_reply(d.id)
  RETURNING d.id
)
DELETE FROM segment_comments c
WHERE c.translation_id = ANY(@translation_ids::bigint[]) AND c.user_id IS NULL
  AND c.id NOT IN (SELECT id FROM discussed);

-- name: GetCommentOnTranslation :one
-- One live comment on one translation, in a thread the viewer may read. The
-- caller has already resolved the translation tenant-scoped; the
-- translation_id match keeps a comment id from another translation (or
-- tenant) out.
SELECT sc.id, sc.translation_id, sc.user_id, sc.content, sc.created_at,
       u.name AS author_name
FROM segment_comments sc
JOIN segment_comments root ON root.id = COALESCE(sc.parent_id, sc.id)
LEFT JOIN users u ON u.id = sc.user_id
WHERE sc.id = @id AND sc.translation_id = @translation_id AND sc.deleted_at IS NULL
  AND segment_comment_visible(root.vendor_tenant_id, root.shared_at, sc.vendor_tenant_id, sc.vendor_only, sqlc.narg('viewer_vendor_id')::bigint);

-- name: SoftDeleteComment :execrows
-- Soft delete. A user deletes their own comments; AI
-- comments (user_id IS NULL) are deletable by any user with access — without
-- this they'd be permanent. Scoped to the translation the caller resolved
-- tenant-scoped, so a comment id alone reaches nothing.
UPDATE segment_comments SET deleted_at = now(), updated_at = now()
WHERE id = @id AND translation_id = @translation_id AND deleted_at IS NULL
  AND (user_id = @user_id OR user_id IS NULL);

-- name: CountCommentsByFile :many
-- Open threads per translation, as the viewer reads them: a first comment
-- that is not resolved and is still shown. Replies, resolved threads and
-- another organization's internal threads are not counted.
SELECT t.id AS translation_id, COUNT(sc.id)::int AS comment_count
FROM translations t
JOIN segment_comments sc ON sc.translation_id = t.id
JOIN segments s ON s.id = t.segment_id
WHERE s.file_id = @file_id AND t.target_language = @target_language
  AND sc.parent_id IS NULL AND sc.resolved_at IS NULL
  AND (sc.deleted_at IS NULL OR segment_comment_has_live_reply(sc.id, sqlc.narg('viewer_vendor_id')::bigint))
  AND segment_comment_thread_visible(sc.vendor_tenant_id, sc.shared_at, sqlc.narg('viewer_vendor_id')::bigint)
GROUP BY t.id;

-- name: ListMentionCandidates :many
-- Who a comment on @translation_id may mention: the org's active owners,
-- admins and project managers; its in-house members holding a task of the
-- segment's job; and each vendor org that accepted an open task of it, as
-- the org. A vendor's people are never listed: the client sees a vendor as
-- the org.
-- @tenant_id is the org the caller resolved the translation in.
WITH job AS (
  SELECT j.id FROM translations t
  JOIN segments s ON s.id = t.segment_id
  JOIN files f ON f.id = s.file_id
  JOIN projects p ON p.id = f.project_id AND p.tenant_id = @tenant_id
  JOIN jobs j ON j.file_id = s.file_id AND j.target_language = t.target_language
  WHERE t.id = @translation_id
)
SELECT kind, id, name FROM (
  SELECT 'user'::text AS kind, u.id, u.name
  FROM memberships m
  JOIN users u ON u.id = m.user_id
  WHERE m.tenant_id = @tenant_id AND m.disabled_at IS NULL AND u.is_active
    AND (m.role IN ('owner', 'admin', 'project_manager') OR EXISTS (
      SELECT 1 FROM job_step_assignments jsa
      WHERE jsa.job_id IN (SELECT id FROM job) AND task_held_by(jsa.id, jsa.assigned_to, u.id) AND jsa.vendor_tenant_id IS NULL))
  UNION
  SELECT 'vendor'::text, v.id, v.name
  FROM job_step_assignments jsa
  JOIN tenants v ON v.id = jsa.vendor_tenant_id AND v.client_tenant_id = @tenant_id
  WHERE jsa.job_id IN (SELECT id FROM job) AND jsa.status IN ('pending', 'in_progress')
    AND jsa.vendor_answer = 'accepted'
) c
ORDER BY kind, name, id;

-- name: ListMentionNames :many
-- The names the mentions in a segment's comments show: a person who is a
-- member of @tenant_id, and a vendor org of @tenant_id. Any other id shows
-- no name.
SELECT 'user'::text AS kind, u.id, u.name
FROM users u
WHERE u.id = ANY(@user_ids::bigint[])
  AND EXISTS (SELECT 1 FROM memberships m WHERE m.user_id = u.id AND m.tenant_id = @tenant_id)
UNION ALL
SELECT 'vendor'::text, v.id, v.name
FROM tenants v
WHERE v.id = ANY(@vendor_ids::bigint[]) AND v.client_tenant_id = @tenant_id;

-- name: GetCommentNoticeContext :one
-- Internal: @translation_id is the translation a comment was just written on,
-- already resolved tenant-scoped. What a mention or reply notice names: the
-- segment's job, project, file and language, and the author.
SELECT j.id AS job_id, p.id AS project_id, p.name AS project_name, f.name AS file_name,
       t.target_language, s.id AS segment_id, u.name AS author_name, av.name AS author_vendor_name
FROM translations t
JOIN segments s ON s.id = t.segment_id
JOIN files f ON f.id = s.file_id
JOIN projects p ON p.id = f.project_id
JOIN jobs j ON j.file_id = s.file_id AND j.target_language = t.target_language
JOIN users u ON u.id = @author_id
LEFT JOIN tenants av ON av.id = sqlc.narg('author_vendor_id')::bigint
WHERE t.id = @translation_id;

-- name: ListVendorCommentRecipients :many
-- Internal: @job_id comes from GetCommentNoticeContext. The people of vendor
-- @vendor_tenant_id a comment notice reaches while the vendor holds an open,
-- accepted task of the job: its members holding one they have not handed in, and its
-- active admins and project managers — the people the editor's linguist gate
-- (IsUserAssignedToTranslation) lets open the segment.
SELECT m.user_id
FROM memberships m
JOIN users u ON u.id = m.user_id
WHERE m.tenant_id = @vendor_tenant_id AND m.disabled_at IS NULL AND u.is_active
  AND EXISTS (
    SELECT 1 FROM job_step_assignments jsa
    WHERE jsa.job_id = @job_id AND jsa.vendor_tenant_id = @vendor_tenant_id
      AND jsa.status IN ('pending', 'in_progress') AND jsa.vendor_answer = 'accepted'
      AND (m.role IN ('admin', 'project_manager') OR (jsa.assigned_to = m.user_id AND jsa.vendor_ready_at IS NULL)))
ORDER BY m.user_id;

-- name: ListCommentThreadParticipants :many
-- Internal: @root_id is the thread of a reply just written on a
-- tenant-resolved translation. The people who wrote in the thread, each with
-- the vendor they acted for.
SELECT DISTINCT user_id::bigint AS user_id, vendor_tenant_id
FROM segment_comments
WHERE (id = @root_id OR parent_id = @root_id) AND user_id IS NOT NULL AND deleted_at IS NULL;
