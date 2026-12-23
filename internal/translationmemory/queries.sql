-- TM Collection CRUD

-- name: CreateTMCollection :one
INSERT INTO tm_collections (name, tenant_id, source_language, target_languages, customer_id, created_by)
VALUES ($1, $2, $3, $4, $5, $6) RETURNING *;

-- name: ListTMCollections :many
-- created_by_name is the creator's display name, resolved here so a list row
-- arrives ready to render (same idea as customer_name below). Precedence:
--   1. users.name
--   2. users.email  — when the name is blank (the column defaults to an empty
--                     string and signup/SSO paths don't always set one)
--   3. blank        — when there is no user at all: created_by is NULL (row
--                     predates attribution) or the user was deleted
-- entry_count is the memory's size, its confirmed entries: every entry
-- (counted on idx_tm_entries_pagination) less the pending ones beside it
-- (counted on idx_tm_pending), so neither count reads the rows.
SELECT tc.*,
  (n.all_count - n.pending_count)::bigint AS entry_count,
  n.pending_count,
  c.name AS customer_name,
  COALESCE(NULLIF(u.name, ''), u.email, '')::text AS created_by_name
FROM tm_collections tc
JOIN LATERAL (
  SELECT (SELECT count(*) FROM translation_memory tm WHERE tm.tm_id = tc.id) AS all_count,
         (SELECT count(*) FROM translation_memory tm WHERE tm.tm_id = tc.id AND tm.status = 'pending') AS pending_count
) n ON true
LEFT JOIN customers c ON c.id = tc.customer_id AND c.deleted_at IS NULL
LEFT JOIN users u ON u.id = tc.created_by
WHERE tc.tenant_id = $1 AND tc.deleted_at IS NULL ORDER BY tc.created_at DESC;

-- name: GetTMCollection :one
SELECT * FROM tm_collections WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL;

-- name: RenameTMCollection :one
UPDATE tm_collections SET name = $2, updated_at = now() WHERE id = $1 AND tenant_id = $3 AND deleted_at IS NULL RETURNING *;

-- name: SoftDeleteTMCollection :execrows
-- The entries stay with the tombstoned TM. Callers refuse first while any
-- settings_tm_assignments row still points at it (CountTMReferences). Its
-- imports that wait to start fail with import_error; a running one goes on.
WITH deleted AS (
    UPDATE tm_collections tc SET deleted_at = now(), updated_at = now()
    WHERE tc.id = @id AND tc.tenant_id = @tenant_id AND tc.deleted_at IS NULL
    RETURNING tc.id
), ended AS (
    UPDATE tm_imports i SET status = 'failed', error_message = @import_error, updated_at = now()
    FROM deleted
    WHERE i.tm_id = deleted.id AND i.tenant_id = @tenant_id AND i.status = 'pending'
)
SELECT deleted.id FROM deleted;

-- TM Entry queries

-- name: InsertTM :one
-- Plain insert — no deduplication.
-- source_rich_text / target_rich_text are nullable: pass empty string to
-- store NULL (the parser-on-plain-text fallback covers older entries).
INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text,
  source_hash, target_hash, created_by, updated_by, tu_id,
  source_rich_text, target_rich_text)
VALUES ($1, $2, $3, $4, $5, md5($4), md5($5), $6, $6, $7,
  NULLIF(@source_rich_text::text, ''), NULLIF(@target_rich_text::text, ''))
RETURNING *;

-- name: TMExactMatchExists :one
-- Check if an exact match (same source + same target) exists in a TM.
-- DEPRECATED for pipeline write-back: use UpsertTMPipelineEntry instead to
-- avoid the check-then-insert race (Section 5.2). Kept for other callers
-- that need a boolean existence check.
SELECT count(*) FROM translation_memory
WHERE tm_id = @tm_id AND source_language = @source_language AND target_language = @target_language
  AND source_hash = md5(@source_text::text) AND target_hash = md5(@target_text::text);

-- name: TMUpdateExactMatch :exec
-- DEPRECATED: superseded by UpsertTMPipelineEntry. Kept for callers that
-- want to bump metadata without caring about inserting.
-- Update metadata on all exact matches (same source + same target). Used by TM write-back.
UPDATE translation_memory SET updated_at = now(), updated_by = @updated_by, usage_count = usage_count + 1
WHERE tm_id = @tm_id AND source_language = @source_language AND target_language = @target_language
  AND source_hash = md5(@source_text::text) AND target_hash = md5(@target_text::text);

-- name: AcquireTMSourceLock :exec
-- Serialize concurrent SaveSegmentToTM
-- calls for the same (tm_id, source_lang, target_lang, source_text) tuple
-- so prev_entry_id resolution in UpsertTMPipelineEntry sees a stable view.
--
-- Without this lock, two parallel saves with different targets both snapshot
-- an empty `prev` CTE before either inserts; the loser's UPSERT overwrites
-- the winner's target but the loser's outer LEFT JOIN against its own empty
-- prev returns NULL, so the caller skips the history insert. Net effect:
-- the winner's target is silently lost from BOTH the live row AND the audit
-- log — real data loss, not just "misleading sequence."
--
-- pg_advisory_xact_lock holds the lock until the surrounding transaction
-- commits or rolls back. Concurrent calls for the same source queue;
-- different sources don't interfere. Released automatically — no manual
-- unlock needed.
SELECT pg_advisory_xact_lock(hashtextextended(
  format('%s|%s|%s|%s', @tm_id::bigint, @source_language::text, @target_language::text, @source_text::text), 0
));

-- name: UpsertTMPipelineEntry :one
-- Atomic upsert for pipeline-written TM entries.
-- Dedupes editor entries on source only, so re-confirming a segment with a
-- new target overwrites the existing row's target_text + target_hash
-- instead of stacking duplicates. The conflict target must match the
-- partial unique index translation_memory_editor_dedupe: one confirmed
-- editor entry per source, plus one pending entry per source in each
-- project. The index's predicate also names created_by = 'human', which no
-- row holds; WHERE origin = 'editor' implies that predicate, so Postgres
-- still infers the index. This write marks the entry it updates as origin
-- 'editor'.
--
-- @updated_by is the last editor, and the creator of an entry this inserts;
-- an update keeps the creator.
--
-- @status 'pending' writes the project's pending entry. 'confirmed' writes
-- the shared entry, links it to the project, and deletes that project's
-- pending entry for the same source (promotion at job completion). A shared
-- entry the promotion inserts keeps the pending entry's creator but is
-- created now: the Store usage report counts confirmed entries by
-- created_at.
--
-- Returns the previous row's columns (prev_*) alongside the new ones via
-- LEFT JOIN. prev_entry_id is NULL when this was an INSERT (no row existed),
-- non-NULL when DO UPDATE fired. The caller (SaveSegmentToTM) uses prev_*
-- to decide whether to write a translation_memory_history snapshot in the
-- same transaction — only when prev_target_text differs from the new target
-- so re-confirms with no semantic change don't spam history.
--
-- Imported entries have origin 'import' and the file's creator, outside the
-- partial predicate: an import can keep several targets for one source.
WITH prev AS (
  SELECT id, target_text, source_rich_text, target_rich_text
    FROM translation_memory tm
   WHERE tm.tm_id = @tm_id
     AND tm.source_language = @source_language
     AND tm.target_language = @target_language
     AND tm.source_hash = md5(@source_text::text)
     AND tm.origin = 'editor'
     AND (CASE WHEN tm.status = 'pending' THEN tm.project_id ELSE 0 END) = (CASE WHEN @status::tm_entry_status = 'pending' THEN sqlc.narg(project_id)::bigint ELSE 0 END)
),
promoted AS (
  DELETE FROM translation_memory tm
   WHERE @status::tm_entry_status = 'confirmed'
     AND tm.status = 'pending'
     AND tm.origin = 'editor'
     AND tm.project_id = sqlc.narg(project_id)::bigint
     AND tm.tm_id = @tm_id
     AND tm.source_language = @source_language
     AND tm.target_language = @target_language
     AND tm.source_hash = md5(@source_text::text)
  RETURNING tm.created_by
),
upserted AS (
  INSERT INTO translation_memory (
    tm_id, source_language, target_language,
    source_text, target_text,
    source_hash, target_hash,
    created_by, updated_by, tu_id,
    source_rich_text, target_rich_text,
    prev_source_hash, next_source_hash,
    status, project_id, origin
  )
  VALUES (
    @tm_id, @source_language, @target_language,
    @source_text, @target_text,
    md5(@source_text::text), md5(@target_text::text),
    COALESCE((SELECT pr.created_by FROM promoted pr), @updated_by),
    @updated_by, '',
    NULLIF(@source_rich_text::text, ''), NULLIF(@target_rich_text::text, ''),
    NULLIF(@prev_source_hash::text, ''), NULLIF(@next_source_hash::text, ''),
    @status::tm_entry_status, sqlc.narg(project_id)::bigint, 'editor'
  )
  ON CONFLICT (tm_id, source_language, target_language, source_hash,
               (CASE WHEN status = 'pending' THEN project_id ELSE 0 END))
    WHERE origin = 'editor'
  DO UPDATE SET
    target_text       = EXCLUDED.target_text,
    target_hash       = EXCLUDED.target_hash,
    updated_at        = now(),
    updated_by        = @updated_by,
    usage_count       = translation_memory.usage_count + 1,
    source_rich_text  = COALESCE(NULLIF(EXCLUDED.source_rich_text, ''), translation_memory.source_rich_text),
    target_rich_text  = COALESCE(NULLIF(EXCLUDED.target_rich_text, ''), translation_memory.target_rich_text),
    -- Last-write-wins context. A confirm that resolved neighbor
    -- context overwrites; one that couldn't (NULL/'') keeps the prior context.
    prev_source_hash  = COALESCE(NULLIF(EXCLUDED.prev_source_hash, ''), translation_memory.prev_source_hash),
    next_source_hash  = COALESCE(NULLIF(EXCLUDED.next_source_hash, ''), translation_memory.next_source_hash),
    project_id        = COALESCE(EXCLUDED.project_id, translation_memory.project_id),
    origin            = 'editor'
  RETURNING id, target_text, source_rich_text, target_rich_text, usage_count
)
SELECT
  u.id,
  u.target_text,
  u.source_rich_text,
  u.target_rich_text,
  u.usage_count,
  p.id               AS prev_entry_id,
  p.target_text      AS prev_target_text,
  p.source_rich_text AS prev_source_rich_text,
  p.target_rich_text AS prev_target_rich_text
FROM upserted u
LEFT JOIN prev p ON p.id = u.id;

-- name: ListSegmentNeighborSourcesByIDs :many
-- Internal: not tenant-scoped; callers pass segment ids taken from
-- tenant-scoped rows (ListApprovedForTMByIDs, or ListApprovedForTM after
-- GetFileTenant).
-- GetSegmentNeighborSources for many segments in one statement: each listed
-- segment's previous/next source text among its job's rows (same file, a
-- translation in @target_languages at the same index), '' at a boundary,
-- with the language it was read for.
SELECT s.id, k.lang::text AS target_language,
  COALESCE((SELECT prev.source_text FROM segments prev
     WHERE prev.file_id = s.file_id
       AND (prev."position", prev.sub_position) < (s."position", s.sub_position)
       AND EXISTS (SELECT 1 FROM translations pt
                   WHERE pt.segment_id = prev.id AND pt.target_language = k.lang)
     ORDER BY prev."position" DESC, prev.sub_position DESC LIMIT 1), '')::text AS prev_source,
  COALESCE((SELECT nxt.source_text FROM segments nxt
     WHERE nxt.file_id = s.file_id
       AND (nxt."position", nxt.sub_position) > (s."position", s.sub_position)
       AND EXISTS (SELECT 1 FROM translations nt
                   WHERE nt.segment_id = nxt.id AND nt.target_language = k.lang)
     ORDER BY nxt."position" ASC, nxt.sub_position ASC LIMIT 1), '')::text AS next_source
FROM (SELECT unnest(@segment_ids::bigint[]) AS segment_id,
             unnest(@target_languages::text[]) AS lang) k
JOIN segments s ON s.id = k.segment_id;

-- name: AcquireTMSourceLocks :exec
-- AcquireTMSourceLock for many sources of ONE TM in one statement, taken in
-- lock-key order so two writers sharing sources cannot deadlock. Held until
-- the transaction ends.
SELECT pg_advisory_xact_lock(l.k)
FROM (
  SELECT DISTINCT hashtextextended(
    format('%s|%s|%s|%s', @tm_id::bigint, @source_language::text, @target_language::text, src.t), 0) AS k
  FROM unnest(@source_texts::text[]) AS src(t)
) l
ORDER BY l.k;

-- name: ListConfirmedTMEntryHashes :many
-- Internal: @tm_ids come from LookupSettingsWriteTMs for a settings profile
-- the caller read with its tenant. The confirmed person-written entries of
-- those TMs for @source_hashes, as TM + source and target hash and the
-- target's tags, so Save to TM can tell a segment already up to date in every
-- TM from one it changes.
SELECT tm_id, source_hash, target_hash, target_rich_text
FROM translation_memory
WHERE tm_id = ANY(@tm_ids::bigint[])
  AND source_language = @source_language
  AND target_language = @target_language
  AND origin = 'editor' AND status = 'confirmed'
  AND source_hash = ANY(@source_hashes::text[]);

-- name: UpsertTMPipelineEntries :one
-- UpsertTMPipelineEntry for many entries of ONE TM in one statement, plus
-- the history snapshot of every entry whose target it changes (what
-- InsertTMHistory does per entry). The source texts must be distinct: ON
-- CONFLICT cannot touch one row twice. The arrays are parallel. Returns the
-- entries written.
WITH input AS (
  SELECT unnest(@source_texts::text[]) AS source_text,
         unnest(@target_texts::text[]) AS target_text,
         unnest(@source_rich_texts::text[]) AS source_rich_text,
         unnest(@target_rich_texts::text[]) AS target_rich_text,
         unnest(@prev_source_hashes::text[]) AS prev_source_hash,
         unnest(@next_source_hashes::text[]) AS next_source_hash
),
prev AS (
  SELECT tm.id, tm.source_hash, tm.target_text, tm.source_rich_text, tm.target_rich_text
    FROM translation_memory tm
   WHERE tm.tm_id = @tm_id
     AND tm.source_language = @source_language
     AND tm.target_language = @target_language
     AND tm.origin = 'editor'
     AND (CASE WHEN tm.status = 'pending' THEN tm.project_id ELSE 0 END) = (CASE WHEN @status::tm_entry_status = 'pending' THEN sqlc.narg(project_id)::bigint ELSE 0 END)
     AND tm.source_hash IN (SELECT md5(i.source_text) FROM input i)
),
promoted AS (
  DELETE FROM translation_memory tm
   WHERE @status::tm_entry_status = 'confirmed'
     AND tm.status = 'pending'
     AND tm.origin = 'editor'
     AND tm.project_id = sqlc.narg(project_id)::bigint
     AND tm.tm_id = @tm_id
     AND tm.source_language = @source_language
     AND tm.target_language = @target_language
     AND tm.source_hash IN (SELECT md5(i.source_text) FROM input i)
  RETURNING tm.source_hash, tm.created_by
),
upserted AS (
  INSERT INTO translation_memory (
    tm_id, source_language, target_language,
    source_text, target_text,
    source_hash, target_hash,
    created_by, updated_by, tu_id,
    source_rich_text, target_rich_text,
    prev_source_hash, next_source_hash,
    status, project_id, origin
  )
  SELECT @tm_id, @source_language, @target_language,
         i.source_text, i.target_text,
         md5(i.source_text), md5(i.target_text),
         COALESCE(pr.created_by, @updated_by),
         @updated_by, '',
         NULLIF(i.source_rich_text, ''), NULLIF(i.target_rich_text, ''),
         NULLIF(i.prev_source_hash, ''), NULLIF(i.next_source_hash, ''),
         @status::tm_entry_status, sqlc.narg(project_id)::bigint, 'editor'
  FROM input i
  LEFT JOIN promoted pr ON pr.source_hash = md5(i.source_text)
  ON CONFLICT (tm_id, source_language, target_language, source_hash,
               (CASE WHEN status = 'pending' THEN project_id ELSE 0 END))
    WHERE origin = 'editor'
  DO UPDATE SET
    target_text       = EXCLUDED.target_text,
    target_hash       = EXCLUDED.target_hash,
    updated_at        = now(),
    updated_by        = @updated_by,
    usage_count       = translation_memory.usage_count + 1,
    source_rich_text  = COALESCE(NULLIF(EXCLUDED.source_rich_text, ''), translation_memory.source_rich_text),
    target_rich_text  = COALESCE(NULLIF(EXCLUDED.target_rich_text, ''), translation_memory.target_rich_text),
    prev_source_hash  = COALESCE(NULLIF(EXCLUDED.prev_source_hash, ''), translation_memory.prev_source_hash),
    next_source_hash  = COALESCE(NULLIF(EXCLUDED.next_source_hash, ''), translation_memory.next_source_hash),
    project_id        = COALESCE(EXCLUDED.project_id, translation_memory.project_id),
    origin            = 'editor'
  RETURNING id
),
history AS (
  INSERT INTO translation_memory_history (
    entry_id, source_text, target_text, source_rich_text, target_rich_text,
    changed_by_user_id, change_reason
  )
  SELECT p.id, i.source_text, p.target_text, p.source_rich_text, p.target_rich_text,
         sqlc.narg('changed_by_user_id')::bigint, @change_reason::text
  FROM prev p
  JOIN input i ON md5(i.source_text) = p.source_hash
  WHERE p.target_text IS DISTINCT FROM i.target_text
  RETURNING entry_id
)
SELECT count(*)::int AS written FROM upserted;

-- name: LookupTM :one
-- Sublanguage-aware on BOTH sides: es-mx matches es-mx entries AND es entries,
-- and an es entry is reachable from an es-mx project. Exact locale wins via the
-- ORDER BY; callers charge translationmemory.SublanguagePenalty when they land
-- on a variant, so a variant never reads as a true exact match.
--
-- Plain equality on SPLIT_PART rather than `col = $n OR SPLIT_PART(...)`: the
-- OR form can't use a btree index, and idx_tm_exact_match_base exists purely to
-- keep this lookup off a sequential scan (unindexed exact lookups take
-- minutes on 12K segments). The OR was also redundant, since an
-- exact match implies a base match.
SELECT * FROM translation_memory
WHERE tm_id = @tm_id
  AND SPLIT_PART(source_language, '-', 1) = SPLIT_PART(@source_language::text, '-', 1)
  AND source_text = @source_text
  AND SPLIT_PART(target_language, '-', 1) = SPLIT_PART(@target_language::text, '-', 1)
ORDER BY (target_language = @target_language) DESC, (source_language = @source_language) DESC
LIMIT 1;

-- name: LookupTMBatch :many
-- Batch exact lookup: finds TM matches for multiple source texts in one query.
-- Returns one row per matched source text (the best-locale match per text).
-- Used by the pipeline to replace 12K individual LookupTM queries with ~24 batch queries.
-- Returns the entry's stored neighbor-context hashes so the pipeline
-- can promote a byte-exact hit to 101% when both neighbors also match.
--
-- Sublanguage-aware on both sides — see LookupTM for the SPLIT_PART rationale.
-- Target locale is the stronger preference: it's the text actually delivered to
-- the reader, whereas a source-locale difference only affects what matched.
-- Also returns source_language/target_language so the caller can tell an exact
-- hit from a penalized variant.
--
-- Pending entries count only for their own project (@project_id), and there
-- they come before a confirmed entry of the same locale: they are that
-- project's latest decision.
SELECT DISTINCT ON (source_text)
  id, tm_id, source_language, target_language, source_text, target_text,
  source_rich_text, target_rich_text, created_at,
  prev_source_hash, next_source_hash, status
FROM translation_memory
WHERE tm_id = @tm_id
  AND SPLIT_PART(source_language, '-', 1) = SPLIT_PART(@source_language::text, '-', 1)
  AND source_text = ANY(@source_texts::text[])
  AND SPLIT_PART(target_language, '-', 1) = SPLIT_PART(@target_language::text, '-', 1)
  AND (status = 'confirmed' OR project_id = sqlc.narg(project_id)::bigint)
ORDER BY source_text, (target_language = @target_language) DESC, (source_language = @source_language) DESC,
         (status = 'pending') DESC, id;

-- name: LookupTMBatchReversed :many
-- LookupTMBatch for a TM used in the reverse pair (an en→it TM on an it→en
-- job): the job's source texts are matched against the entries' target text,
-- found through idx_tm_exact_match_target by the md5 the caller passes per
-- text (@target_hashes); comparing the full text after it keeps a hash
-- collision out. The rows come back as stored: the caller swaps the sides.
-- No neighbour hashes: a reversed match is never in context. Tenant-scoped
-- through the TM.
SELECT DISTINCT ON (tm.target_text)
  tm.id, tm.tm_id, tm.source_language, tm.target_language, tm.source_text, tm.target_text,
  tm.source_rich_text, tm.target_rich_text, tm.created_at, tm.status
FROM translation_memory tm
JOIN tm_collections tc ON tc.id = tm.tm_id AND tc.tenant_id = @tenant_id
WHERE tm.tm_id = @tm_id
  AND SPLIT_PART(tm.target_language, '-', 1) = SPLIT_PART(@source_language::text, '-', 1)
  AND md5(tm.target_text) = ANY(@target_hashes::text[])
  AND tm.target_text = ANY(@source_texts::text[])
  AND SPLIT_PART(tm.source_language, '-', 1) = SPLIT_PART(@target_language::text, '-', 1)
  AND (tm.status = 'confirmed' OR tm.project_id = sqlc.narg(project_id)::bigint)
ORDER BY tm.target_text, (tm.source_language = @target_language) DESC, (tm.target_language = @source_language) DESC,
         (tm.status = 'pending') DESC, tm.id;

-- name: LookupTMAll :many
-- Sublanguage-aware version of LookupTM. Returns every matching row, exact
-- locale first, then sublanguage variants.
SELECT * FROM translation_memory
WHERE tm_id = @tm_id
  AND SPLIT_PART(source_language, '-', 1) = SPLIT_PART(@source_language::text, '-', 1)
  AND source_text = @source_text
  AND SPLIT_PART(target_language, '-', 1) = SPLIT_PART(@target_language::text, '-', 1)
ORDER BY (target_language = @target_language) DESC, (source_language = @source_language) DESC, id;

-- name: GetTMEntriesByIDs :many
-- The rows behind the search index's fuzzy candidates. tm_id and tenant_id
-- re-check what the index answered, so a wrong hit can never produce a row of
-- another TM or tenant. The created/updated stamps are what the editor's match
-- card shows; prev/next_source_hash let an exact hit score 101% in context.
-- status and project_id let the caller keep a pending entry only for the
-- project that wrote it.
SELECT tm.id, tm.tm_id, tm.source_language, tm.target_language, tm.source_text, tm.target_text,
       tm.source_rich_text, tm.target_rich_text, tm.created_at, tm.updated_at, tm.created_by, tm.updated_by,
       tm.prev_source_hash, tm.next_source_hash, tm.status, tm.project_id
FROM translation_memory tm
JOIN tm_collections tc ON tc.id = tm.tm_id
WHERE tm.id = ANY(@ids::bigint[])
  AND tm.tm_id = @tm_id
  AND tc.tenant_id = @tenant_id;

-- name: SetTrgmSimilarityThreshold :exec
-- Sets the threshold of pg_trgm's `%` operator until the transaction ends.
SELECT set_config('pg_trgm.similarity_threshold', (@threshold::real)::text, true);

-- name: ListTMEntries :many
SELECT * FROM translation_memory
WHERE tm_id = $1
ORDER BY created_at DESC
LIMIT $2;

-- name: ListTMLanguagePairs :many
SELECT DISTINCT source_language, target_language
FROM translation_memory WHERE tm_id = $1
ORDER BY source_language, target_language;

-- name: ListTMEditors :many
-- The labels entries were last edited under, for the TM browser filter.
-- An empty label (no person recorded) is left out, since the entry filter
-- reads '' as "no filter".
SELECT DISTINCT updated_by FROM translation_memory
WHERE tm_id = $1
AND updated_by <> ''
ORDER BY updated_by;

-- name: ListTMEntriesFiltered :many
SELECT * FROM translation_memory
WHERE tm_id = @tm_id
  AND (@source_language::text = '' OR source_language = @source_language)
  AND (@target_language::text = '' OR target_language = @target_language)
ORDER BY created_at DESC
LIMIT @entry_limit;

-- name: ListTMEntriesCursor :many
-- project_name names the project that wrote the entry, while it exists in
-- the TM's tenant. @status NULL lists every entry.
SELECT sqlc.embed(tm), p.name AS project_name
FROM translation_memory tm
LEFT JOIN projects p ON p.id = tm.project_id AND p.deleted_at IS NULL
  AND p.tenant_id = (SELECT tc.tenant_id FROM tm_collections tc WHERE tc.id = tm.tm_id)
WHERE tm.tm_id = @tm_id
  AND (@source_language::text = '' OR tm.source_language = @source_language)
  AND (@target_language::text = '' OR tm.target_language = @target_language)
  AND (@updated_by::text = '' OR tm.updated_by = @updated_by)
  AND (sqlc.narg(status)::tm_entry_status IS NULL OR tm.status = sqlc.narg(status))
  AND tm.id > @cursor
ORDER BY tm.id
LIMIT @entry_limit;

-- name: CountTMEntries :one
-- @status NULL counts every entry; the size of a TM is its confirmed entries.
-- The pending count names its status literally so idx_tm_pending serves it,
-- and the confirmed count is every entry less the pending ones: neither
-- tests the status of each row. Only the counts the branch reads run.
WITH every_entry AS (
  SELECT count(*) AS n FROM translation_memory a
  WHERE a.tm_id = @tm_id
    AND (@source_language::text = '' OR a.source_language = @source_language)
    AND (@target_language::text = '' OR a.target_language = @target_language)
    AND (@updated_by::text = '' OR a.updated_by = @updated_by)
), pending_entry AS (
  SELECT count(*) AS n FROM translation_memory p
  WHERE p.tm_id = @tm_id AND p.status = 'pending'
    AND (@source_language::text = '' OR p.source_language = @source_language)
    AND (@target_language::text = '' OR p.target_language = @target_language)
    AND (@updated_by::text = '' OR p.updated_by = @updated_by)
)
SELECT (CASE sqlc.narg(status)::tm_entry_status
  WHEN 'pending' THEN (SELECT n FROM pending_entry)
  WHEN 'confirmed' THEN (SELECT n FROM every_entry) - (SELECT n FROM pending_entry)
  ELSE (SELECT n FROM every_entry)
END)::bigint AS count;

-- name: ListTMPendingEntriesCursor :many
-- ListTMEntriesCursor for the pending entries: the literal status lets
-- idx_tm_pending serve it, which the optional @status filter cannot.
SELECT sqlc.embed(tm), p.name AS project_name
FROM translation_memory tm
LEFT JOIN projects p ON p.id = tm.project_id AND p.deleted_at IS NULL
  AND p.tenant_id = (SELECT tc.tenant_id FROM tm_collections tc WHERE tc.id = tm.tm_id)
WHERE tm.tm_id = @tm_id
  AND tm.status = 'pending'
  AND (@source_language::text = '' OR tm.source_language = @source_language)
  AND (@target_language::text = '' OR tm.target_language = @target_language)
  AND (@updated_by::text = '' OR tm.updated_by = @updated_by)
  AND tm.id > @cursor
ORDER BY tm.id
LIMIT @entry_limit;

-- name: CountTMEntriesSearch :one
-- @pattern is a Postgres regex built by the service (entry_search.go); plain
-- text arrives escaped, so every search mode is one regex test per field.
SELECT count(*) FROM translation_memory
WHERE tm_id = @tm_id
  AND (@source_language::text = '' OR source_language = @source_language)
  AND (@target_language::text = '' OR target_language = @target_language)
  AND (@updated_by::text = '' OR updated_by = @updated_by)
  AND (sqlc.narg(status)::tm_entry_status IS NULL OR status = sqlc.narg(status))
  AND ((@in_source::bool AND CASE WHEN @case_sensitive::bool THEN source_text ~ @pattern::text ELSE source_text ~* @pattern::text END)
    OR (@in_target::bool AND CASE WHEN @case_sensitive::bool THEN target_text ~ @pattern::text ELSE target_text ~* @pattern::text END));

-- name: SearchTMEntries :many
SELECT id, tm_id, source_language, target_language, source_text, target_text,
       source_rich_text, target_rich_text, created_at,
       GREATEST(similarity(source_text, @query::text), similarity(target_text, @query::text)) AS score
FROM translation_memory
WHERE tm_id = @tm_id
  AND (@source_language::text = '' OR source_language = @source_language)
  AND (@target_language::text = '' OR target_language = @target_language)
  AND (source_text ILIKE '%' || @query || '%' OR target_text ILIKE '%' || @query || '%')
ORDER BY score DESC
LIMIT @entry_limit;

-- name: SearchTMEntriesCursor :many
-- Same filter as CountTMEntriesSearch; @query only feeds the score.
-- project_name as in ListTMEntriesCursor.
SELECT tm.id, tm.tm_id, tm.source_language, tm.target_language, tm.source_text, tm.target_text,
       tm.source_rich_text, tm.target_rich_text, tm.created_at, tm.updated_at, tm.created_by, tm.updated_by,
       tm.origin, tm.status, tm.project_id, p.name AS project_name,
       GREATEST(similarity(tm.source_text, @query::text), similarity(tm.target_text, @query::text)) AS score
FROM translation_memory tm
LEFT JOIN projects p ON p.id = tm.project_id AND p.deleted_at IS NULL
  AND p.tenant_id = (SELECT tc.tenant_id FROM tm_collections tc WHERE tc.id = tm.tm_id)
WHERE tm.tm_id = @tm_id
  AND (@source_language::text = '' OR tm.source_language = @source_language)
  AND (@target_language::text = '' OR tm.target_language = @target_language)
  AND (@updated_by::text = '' OR tm.updated_by = @updated_by)
  AND (sqlc.narg(status)::tm_entry_status IS NULL OR tm.status = sqlc.narg(status))
  AND ((@in_source::bool AND CASE WHEN @case_sensitive::bool THEN tm.source_text ~ @pattern::text ELSE tm.source_text ~* @pattern::text END)
    OR (@in_target::bool AND CASE WHEN @case_sensitive::bool THEN tm.target_text ~ @pattern::text ELSE tm.target_text ~* @pattern::text END))
  AND tm.id > @cursor
ORDER BY tm.id
LIMIT @entry_limit;

-- name: DeleteTMEntry :execrows
-- TM-scoped delete. Tenant scoping is required: `WHERE id = $1` alone
-- would let any admin/owner DELETE entries from any other tenant by
-- guessing IDs (cross-tenant data destruction).
--
-- Adding `tm_id = $2` is sufficient for both invariants because the parent
-- route's RequireTMOwnership middleware already validates the URL's tmID
-- belongs to the caller's tenant. So:
--   - cross-tenant attack: tenant-2's URL passes, but their tmID won't
--     match a tenant-1 entry's tm_id → 0 rows affected → 404.
--   - cross-TM (same tenant): wrong URL tmID → entry's tm_id doesn't match
--     → 0 rows affected → 404.
-- :execrows so the handler can distinguish "deleted" (1) from "not in this
-- TM / not found" (0) and return 204 vs 404 accordingly.
DELETE FROM translation_memory WHERE id = $1 AND tm_id = $2;

-- name: GetTMEntryTenant :one
-- Tenant-scoped fetch of a single TM entry. Used by the inline-edit handler
-- to (a) verify ownership before any mutation and (b) re-check existence
-- when sqlc returns ErrNoRows from UpdateTMEntry — that distinguishes
-- "stale optimistic-lock baseline → 409" from "entry was deleted → 404",
-- the same disambiguation translations use.
SELECT tm.*
FROM translation_memory tm
JOIN tm_collections tc ON tc.id = tm.tm_id
WHERE tm.id = $1 AND tc.tenant_id = $2 AND tc.deleted_at IS NULL;

-- name: GetTMEntryScoped :one
-- TM-scoped + tenant-scoped fetch. Used instead of
-- GetTMEntryTenant on every code path that has the URL's tmID in context.
-- Closes the cross-TM URL-tampering hygiene gap the original PATCH handler
-- comment flagged as "cheap to close" but didn't:
--   1. tm.id = $1            — entry exists
--   2. tm.tm_id = $2         — entry actually belongs to the URL's TM
--   3. tc.tenant_id = $3     — TM belongs to caller's tenant (defense-in-depth
--                              alongside RequireTMOwnership)
SELECT tm.*
FROM translation_memory tm
JOIN tm_collections tc ON tc.id = tm.tm_id
WHERE tm.id = $1 AND tm.tm_id = $2 AND tc.tenant_id = $3 AND tc.deleted_at IS NULL;

-- name: GetTMEntryConflictDetails :one
-- Tenant-scoped + TM-scoped lookup for the 409 conflict-response payload.
-- Returns the current state of the entry plus the editor's resolved user
-- record (id + display name) so the frontend can render the side-by-side
-- conflict banner with the right same-user-vs-different-user heading.
--
-- `updated_by` is a TEXT label (the handler stamps it to
-- auth.UserLabel = "Name <email>", or a bare email for legacy rows). The LEFT
-- JOIN resolves it back to a user record so the banner gets a numeric id for
-- safe identity comparison. We extract the email from the "<...>" form when
-- present and fall back to the whole label otherwise — this keeps working for
-- legacy bare-email rows and yields NULL for non-user labels (the empty
-- label, "tmx-import" from bulk imports).
--
-- Tenant scope is required even though callers already pre-checked via
-- GetTMEntryScoped — every user-data query carries its own scope
-- (CONTRIBUTING.md, "Tenant isolation").
SELECT tm.id, tm.source_text, tm.target_text, tm.source_rich_text, tm.target_rich_text,
       tm.updated_at, tm.updated_by,
       u.id AS updated_by_user_id, COALESCE(u.name, '') AS updated_by_name
FROM translation_memory tm
JOIN tm_collections tc ON tc.id = tm.tm_id
LEFT JOIN users u ON u.email = CASE
        -- UserLabel appends the email as the LAST "<...>" group, so anchor the
        -- extraction to end-of-string — a display name that itself contains
        -- angle brackets ("Ops <Team> <a@b>") must not shadow the email.
        WHEN tm.updated_by LIKE '%<%>' THEN substring(tm.updated_by from '<([^>]*)>$')
        ELSE tm.updated_by END
    AND EXISTS (SELECT 1 FROM memberships m WHERE m.user_id = u.id AND m.tenant_id = tc.tenant_id)
WHERE tm.id = $1 AND tm.tm_id = $2 AND tc.tenant_id = $3 AND tc.deleted_at IS NULL;

-- name: UpdateTMEntry :one
-- Inline edit from the TM browser. Updates plain text + rich text + recomputes
-- both hashes (the editor dedupe index keys on source_hash, and the
-- duplicate checks on both — keeping them consistent prevents post-edit
-- duplicate detection from misfiring).
--
-- Optimistic locking: if @expected_updated_at is non-null, the row only
-- updates when the current updated_at matches. A mismatch returns zero rows,
-- which sqlc surfaces as pgx.ErrNoRows — the handler maps that to 409
-- Conflict (mirroring the UpdateTranslationHuman pattern). Passing
-- NULL preserves the legacy "last writer wins" semantics for callers that
-- don't track version (background workers, scripted fix-ups, tests).
--
-- `updated_by` is the editing user's display label (email or name); the
-- handler resolves it from the authenticated context. NULLIF on rich_text
-- mirrors the InsertTM contract — empty string means "no rich text"
-- (column should be NULL), non-empty means "store this rich form."
UPDATE translation_memory
SET source_text       = @source_text,
    target_text       = @target_text,
    source_hash       = md5(@source_text::text),
    target_hash       = md5(@target_text::text),
    source_rich_text  = NULLIF(@source_rich_text::text, ''),
    target_rich_text  = NULLIF(@target_rich_text::text, ''),
    updated_at        = now(),
    updated_by        = @updated_by
WHERE id = @id
  AND tm_id = @tm_id
  AND (sqlc.narg('expected_updated_at')::timestamptz IS NULL
       OR updated_at = sqlc.narg('expected_updated_at')::timestamptz)
RETURNING *;

-- name: InsertTMHistory :exec
-- Append a snapshot of the entry's fields BEFORE a change. Called in the
-- same transaction as UpdateTMEntry so the history row + the update either
-- both land or neither does.
INSERT INTO translation_memory_history (
  entry_id, source_text, target_text, source_rich_text, target_rich_text,
  changed_by_user_id, change_reason
)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: ListTMEntryHistory :many
-- Returns the change history for a TM entry, newest first. Drives the
-- future history-viewer UI. Tenant scoping is enforced by the caller via
-- the parent translation_memory → tm_collections join (the entry's
-- existence in the caller's tenant must be verified before this is invoked).
SELECT h.*, u.email AS changed_by_email
FROM translation_memory_history h
LEFT JOIN users u ON u.id = h.changed_by_user_id
WHERE h.entry_id = $1
ORDER BY h.created_at DESC;

-- name: FindTMEntriesForFR :many
-- One page of the entries of ONE TM whose source (@in_source) or target
-- (@in_target) contains @pattern, a LIKE pattern ('%term%', wildcards
-- escaped), in id order after @after_id. The route has already checked the TM
-- belongs to the caller's tenant. Empty language filters match any language.
-- LIKE and ILIKE are what idx_tm_source_trgm and idx_tm_target_trgm can serve.
SELECT * FROM translation_memory
WHERE tm_id = @tm_id
  AND (@source_language::text = '' OR source_language = @source_language)
  AND (@target_language::text = '' OR target_language = @target_language)
  AND id > @after_id::bigint
  AND (
    (@in_source::bool AND CASE WHEN @case_sensitive::bool THEN source_text LIKE @pattern::text
                               ELSE source_text ILIKE @pattern::text END)
    OR (@in_target::bool AND CASE WHEN @case_sensitive::bool THEN target_text LIKE @pattern::text
                                  ELSE target_text ILIKE @pattern::text END)
  )
ORDER BY id
LIMIT @page_limit::int;

-- name: CountTMFRMatches :one
-- Totals of FindTMEntriesForFR over the whole TM: matching entries and
-- occurrences of @find in the searched fields (case-folded with lower() when
-- not @case_sensitive).
WITH m AS (
  SELECT
    CASE WHEN @case_sensitive::bool THEN source_text ELSE lower(source_text) END AS src,
    CASE WHEN @case_sensitive::bool THEN target_text ELSE lower(target_text) END AS tgt,
    CASE WHEN @case_sensitive::bool THEN @find::text ELSE lower(@find::text) END AS f
  FROM translation_memory
  WHERE tm_id = @tm_id
    AND (@source_language::text = '' OR source_language = @source_language)
    AND (@target_language::text = '' OR target_language = @target_language)
    AND (
      (@in_source::bool AND CASE WHEN @case_sensitive::bool THEN source_text LIKE @pattern::text
                                 ELSE source_text ILIKE @pattern::text END)
      OR (@in_target::bool AND CASE WHEN @case_sensitive::bool THEN target_text LIKE @pattern::text
                                    ELSE target_text ILIKE @pattern::text END)
    )
)
SELECT count(*)::bigint AS entries,
       coalesce(sum(
         CASE WHEN @in_source::bool THEN (length(src) - length(replace(src, f, ''))) / length(f) ELSE 0 END
         + CASE WHEN @in_target::bool THEN (length(tgt) - length(replace(tgt, f, ''))) / length(f) ELSE 0 END
       ), 0)::bigint AS replacements
FROM m;

-- name: InsertTMHistoryFromEntries :exec
-- Snapshots the listed entries of ONE TM to history as they are now, in one
-- statement. Runs in the transaction that then updates them.
INSERT INTO translation_memory_history (
  entry_id, source_text, target_text, source_rich_text, target_rich_text,
  changed_by_user_id, change_reason
)
SELECT id, source_text, target_text, source_rich_text, target_rich_text,
       sqlc.narg('changed_by_user_id')::bigint, @change_reason::text
FROM translation_memory
WHERE tm_id = @tm_id AND id = ANY(@ids::bigint[]);

-- name: BulkUpdateTMEntryTexts :execrows
-- UpdateTMEntry for many entries of ONE TM in one statement, without the
-- optimistic lock. The arrays are parallel; an empty rich text stores NULL.
UPDATE translation_memory tm
SET source_text      = u.source_text,
    target_text      = u.target_text,
    source_hash      = md5(u.source_text),
    target_hash      = md5(u.target_text),
    source_rich_text = NULLIF(u.source_rich_text, ''),
    target_rich_text = NULLIF(u.target_rich_text, ''),
    updated_at       = now(),
    updated_by       = @updated_by
FROM (
  SELECT unnest(@ids::bigint[]) AS id,
         unnest(@source_texts::text[]) AS source_text,
         unnest(@target_texts::text[]) AS target_text,
         unnest(@source_rich_texts::text[]) AS source_rich_text,
         unnest(@target_rich_texts::text[]) AS target_rich_text
) u
WHERE tm.id = u.id AND tm.tm_id = @tm_id;

-- TMX Import/Export queries

-- name: ListAllTMEntries :many
SELECT * FROM translation_memory WHERE tm_id = $1
ORDER BY source_language, target_language, source_text;

-- name: ListTMEntriesBatch :many
-- TMX export, in id order. @status NULL exports every entry.
SELECT * FROM translation_memory
WHERE tm_id = @tm_id
  AND (sqlc.narg(status)::tm_entry_status IS NULL OR status = sqlc.narg(status))
  AND id > @cursor
ORDER BY id
LIMIT @batch_limit;

-- name: ListTMPendingEntriesBatch :many
-- ListTMEntriesBatch for the pending entries, served by idx_tm_pending.
SELECT * FROM translation_memory
WHERE tm_id = @tm_id
  AND status = 'pending'
  AND id > @cursor
ORDER BY id
LIMIT @batch_limit;

-- name: CreateTMImport :one
INSERT INTO tm_imports (tm_id, tenant_id, file_name, on_conflict) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: GetTMImport :one
SELECT * FROM tm_imports WHERE id = $1;

-- name: GetTMImportOfTM :one
SELECT * FROM tm_imports WHERE id = @id AND tm_id = @tm_id AND tenant_id = @tenant_id;

-- name: UpdateTMImportProgress :exec
UPDATE tm_imports SET status = $2, total_units = $3, imported = $4, skipped = $5, breakdown = $6, updated_at = now() WHERE id = $1;

-- name: AcquireTMImportLock :exec
-- Imports into one TM write their batches one at a time, so each one's
-- duplicate check sees the entries the other has written. Held until the
-- surrounding transaction ends.
SELECT pg_advisory_xact_lock(hashtextextended(format('tm-import|%s', @tm_id::bigint), 0));

-- name: FindSameTextTMEntries :many
-- For the texts of an import batch, the confirmed entries of the tenant's TM
-- with the same languages, source text and target text. Inline tags are not
-- compared here: an entry can hold a unit's tags in another form (XLIFF or
-- TMX), so the caller compares the rich texts. A project's pending entry is
-- not part of the memory yet, so it is not returned. The four text arrays
-- are parallel, one place per text; ord is the text's place in them, from 1.
-- Entries with the same rich texts come as one row, entry_id the oldest of
-- them. At most @max_rows rows come back. Entries whose rich texts the batch
-- itself holds (@rich_texts) come first, so a cut still finds an entry
-- stored in a unit's own form. The join starts from idx_tm_exact_match_base.
SELECT u.ord::int AS ord, min(tm.id)::bigint AS entry_id,
       COALESCE(tm.source_rich_text, '')::text AS source_rich_text,
       COALESCE(tm.target_rich_text, '')::text AS target_rich_text
FROM (
  SELECT generate_subscripts(@source_texts::text[], 1) AS ord,
         unnest(@source_languages::text[]) AS source_language,
         unnest(@target_languages::text[]) AS target_language,
         unnest(@source_texts::text[]) AS source_text,
         unnest(@target_texts::text[]) AS target_text
) u
JOIN tm_collections tc ON tc.id = @tm_id AND tc.tenant_id = @tenant_id
JOIN translation_memory tm
  ON tm.tm_id = tc.id
 AND SPLIT_PART(tm.source_language, '-', 1) = SPLIT_PART(u.source_language, '-', 1)
 AND tm.source_text = u.source_text
 AND tm.source_language = u.source_language
 AND tm.target_language = u.target_language
 AND tm.target_hash = md5(u.target_text)
 AND tm.target_text = u.target_text
 AND tm.status = 'confirmed'
GROUP BY u.ord, tm.source_rich_text, tm.target_rich_text
ORDER BY (COALESCE(tm.source_rich_text, '') = ANY(@rich_texts::text[])
          AND COALESCE(tm.target_rich_text, '') = ANY(@rich_texts::text[])) DESC,
         u.ord, min(tm.id)
LIMIT @max_rows::int;

-- name: InsertTMImportUnits :exec
-- Internal: the units a running import did not add, written by the import
-- itself. The arrays are parallel.
INSERT INTO tm_import_units (import_id, position, unit_id, reason, file_status,
                             source_language, target_language, source_text, target_text,
                             source_rich_text, target_rich_text)
SELECT @import_id::bigint,
       unnest(@positions::int[]),
       unnest(@unit_ids::text[]),
       unnest(@reasons::text[]),
       unnest(@file_statuses::text[]),
       unnest(@source_languages::text[]),
       unnest(@target_languages::text[]),
       unnest(@source_texts::text[]),
       unnest(@target_texts::text[]),
       unnest(@source_rich_texts::text[]),
       unnest(@target_rich_texts::text[]);

-- name: ListTMImportUnitsBatch :many
-- An import's report, in file order, for the tenant the import belongs to.
SELECT u.* FROM tm_import_units u
JOIN tm_imports i ON i.id = u.import_id AND i.tenant_id = @tenant_id
WHERE u.import_id = @import_id
  AND (u.position, u.id) > (@after_position::int, @after_id::bigint)
ORDER BY u.position, u.id
LIMIT @batch_limit;

-- name: DeleteOldTMImportUnits :exec
-- Internal: cleanup. A TM keeps the reports of the imports ListTMImports
-- shows; the units of older imports go when a new import starts.
DELETE FROM tm_import_units u
USING tm_imports i
WHERE i.id = u.import_id
  AND i.tm_id = @tm_id
  AND i.id NOT IN (
    SELECT recent.id FROM tm_imports recent
    WHERE recent.tm_id = @tm_id
    ORDER BY recent.created_at DESC LIMIT 10
  );

-- name: FindSameSourceTMEntries :many
-- For the sources of an import batch, the newest confirmed entries of the
-- tenant's TM with the same languages and source text, whatever their
-- target: the entries a unit with another target conflicts with. Source tags
-- are compared by the caller (tmx.TagForm). The three arrays are parallel,
-- one place per source; ord is the source's place in them, from 1. At most
-- @per_source entries per source, newest first (updated_at, then id). Each
-- source is read through idx_tm_exact_match_base.
SELECT u.ord::int AS ord, e.id AS entry_id, e.target_text,
       COALESCE(e.source_rich_text, '')::text AS source_rich_text,
       COALESCE(e.target_rich_text, '')::text AS target_rich_text,
       e.updated_at
FROM (
  SELECT generate_subscripts(@source_texts::text[], 1) AS ord,
         unnest(@source_languages::text[]) AS source_language,
         unnest(@target_languages::text[]) AS target_language,
         unnest(@source_texts::text[]) AS source_text
) u
JOIN tm_collections tc ON tc.id = @tm_id AND tc.tenant_id = @tenant_id
CROSS JOIN LATERAL (
  SELECT tm.id, tm.target_text, tm.source_rich_text, tm.target_rich_text, tm.updated_at
  FROM translation_memory tm
  WHERE tm.tm_id = tc.id
    AND SPLIT_PART(tm.source_language, '-', 1) = SPLIT_PART(u.source_language, '-', 1)
    AND tm.source_text = u.source_text
    AND tm.source_language = u.source_language
    AND tm.target_language = u.target_language
    AND tm.status = 'confirmed'
  ORDER BY tm.updated_at DESC, tm.id DESC
  LIMIT @per_source::int
) e
ORDER BY u.ord, e.updated_at DESC, e.id DESC;

-- name: OverwriteTMEntryTargets :many
-- An import's overwrite of confirmed entries of the tenant's TM: each listed
-- entry takes the unit's target, editor and date. The arrays are parallel; an
-- empty rich text stores NULL. Returns the entries it changed: one that is
-- gone or no longer confirmed is not.
UPDATE translation_memory tm
SET target_text      = u.target_text,
    target_hash      = md5(u.target_text),
    target_rich_text = NULLIF(u.target_rich_text, ''),
    updated_at       = u.updated_at,
    updated_by       = u.updated_by
FROM (
  SELECT unnest(@ids::bigint[]) AS id,
         unnest(@target_texts::text[]) AS target_text,
         unnest(@target_rich_texts::text[]) AS target_rich_text,
         unnest(@updated_ats::timestamptz[]) AS updated_at,
         unnest(@updated_bys::text[]) AS updated_by
) u, tm_collections tc
WHERE tm.id = u.id
  AND tm.tm_id = @tm_id
  AND tc.id = tm.tm_id AND tc.tenant_id = @tenant_id
  AND tm.status = 'confirmed'
RETURNING tm.id;

-- name: InsertTMImportConflicts :exec
-- Internal: the units a running import holds for review, written by the
-- import itself. The arrays are parallel. A unit the TM already holds open
-- (the same unit_key) is not held twice.
INSERT INTO tm_import_conflicts (tenant_id, tm_id, import_id, entry_id, position, unit_id,
                                 source_language, target_language, source_text, target_text,
                                 source_rich_text, target_rich_text, tu_id, creator, change_user,
                                 file_created_at, file_changed_at, unit_key)
SELECT @tenant_id::bigint, @tm_id::bigint, @import_id::bigint,
       unnest(@entry_ids::bigint[]),
       unnest(@positions::int[]),
       unnest(@unit_ids::text[]),
       unnest(@source_languages::text[]),
       unnest(@target_languages::text[]),
       unnest(@source_texts::text[]),
       unnest(@target_texts::text[]),
       unnest(@source_rich_texts::text[]),
       unnest(@target_rich_texts::text[]),
       unnest(@tu_ids::text[]),
       unnest(@creators::text[]),
       unnest(@change_users::text[]),
       unnest(@file_created_ats::timestamptz[]),
       unnest(@file_changed_ats::timestamptz[]),
       unnest(@unit_keys::text[])
ON CONFLICT (tm_id, unit_key) WHERE resolved_at IS NULL DO NOTHING;

-- name: ListOpenTMImportConflicts :many
-- One page of the conflicts of the tenant's TM that wait for a decision, in
-- id order after @after_id, with the entry each one conflicts with as it is
-- now (NULL columns when the entry is gone) and the file it came from.
SELECT c.id, c.import_id, c.position, c.unit_id, c.source_language, c.target_language,
       c.source_text, c.target_text, c.source_rich_text, c.target_rich_text,
       c.creator, c.change_user, c.file_created_at, c.file_changed_at, c.created_at,
       e.id AS entry_id, e.target_text AS entry_target_text,
       COALESCE(e.target_rich_text, '')::text AS entry_target_rich_text,
       e.updated_at AS entry_updated_at, COALESCE(e.updated_by, '')::text AS entry_updated_by,
       COALESCE(i.file_name, '')::text AS file_name
FROM tm_import_conflicts c
LEFT JOIN translation_memory e ON e.id = c.entry_id AND e.tm_id = c.tm_id
LEFT JOIN tm_imports i ON i.id = c.import_id AND i.tenant_id = c.tenant_id
WHERE c.tm_id = @tm_id AND c.tenant_id = @tenant_id
  AND c.resolved_at IS NULL
  AND c.id > @after_id::bigint
ORDER BY c.id
LIMIT @page_limit::int;

-- name: CountOpenTMImportConflicts :one
-- How many conflicts of the tenant's TM wait for a decision.
SELECT count(*)::bigint FROM tm_import_conflicts
WHERE tm_id = @tm_id AND tenant_id = @tenant_id AND resolved_at IS NULL;

-- name: LockOpenTMImportConflicts :many
-- Up to @lim conflicts of the tenant's TM that wait for a decision, locked
-- for it: the listed ones, or with @every_one the first in id order. One
-- another decision took meanwhile is not returned.
SELECT * FROM tm_import_conflicts
WHERE tm_id = @tm_id AND tenant_id = @tenant_id
  AND resolved_at IS NULL
  AND (@every_one::bool OR id = ANY(@ids::bigint[]))
ORDER BY id
LIMIT @lim::int
FOR UPDATE;

-- name: ResolveTMImportConflicts :exec
-- Records the decision on conflicts of the tenant's TM.
UPDATE tm_import_conflicts
SET resolution = @resolution::text, resolved_at = now(), resolved_by = sqlc.narg('resolved_by')::bigint
WHERE tm_id = @tm_id AND tenant_id = @tenant_id
  AND id = ANY(@ids::bigint[])
  AND resolved_at IS NULL;

-- name: DeleteOldResolvedTMImportConflicts :exec
-- Internal: cleanup. A decided conflict goes with its import's report, when
-- the import leaves the TM's latest 10. A conflict that waits stays.
DELETE FROM tm_import_conflicts c
WHERE c.tm_id = @tm_id
  AND c.resolved_at IS NOT NULL
  AND (c.import_id IS NULL OR c.import_id NOT IN (
    SELECT recent.id FROM tm_imports recent
    WHERE recent.tm_id = @tm_id
    ORDER BY recent.created_at DESC LIMIT 10
  ));

-- name: StartTMImport :execrows
-- The import got its slot. No row means it must not start: its row was marked
-- failed or is gone, or its TM was deleted.
UPDATE tm_imports i SET status = 'processing', updated_at = now()
FROM tm_collections tc
WHERE i.id = @id AND i.tenant_id = @tenant_id AND i.status = 'pending'
  AND tc.id = i.tm_id AND tc.deleted_at IS NULL;

-- name: TouchPendingTMImport :execrows
-- An import that waits to start is alive: FailStaleTMImports leaves its row
-- alone. No row means the same as in StartTMImport.
UPDATE tm_imports i SET updated_at = now()
FROM tm_collections tc
WHERE i.id = @id AND i.tenant_id = @tenant_id AND i.status = 'pending'
  AND tc.id = i.tm_id AND tc.deleted_at IS NULL;

-- name: FailPendingTMImport :execrows
-- An import that ended without a start. A row that says something else
-- already keeps it.
UPDATE tm_imports SET status = 'failed', error_message = @error_message, updated_at = now()
WHERE id = @id AND tenant_id = @tenant_id AND status = 'pending';

-- name: UpdateTMImportError :exec
UPDATE tm_imports SET status = 'failed', error_message = $2, updated_at = now() WHERE id = $1;

-- name: FailStaleTMImports :execrows
-- Internal: the scheduled sweep, across tenants. An import updates its row
-- after every batch, and every few minutes while it waits to start, so one
-- idle since stale_before lost its process (a restart or a crash) and is
-- marked failed.
UPDATE tm_imports SET status = 'failed', error_message = @error_message, updated_at = now()
WHERE status IN ('pending', 'processing') AND updated_at < @stale_before;

-- name: ListTMImports :many
SELECT * FROM tm_imports WHERE tm_id = $1 ORDER BY created_at DESC LIMIT 10;

-- name: CountTMReferences :one
-- Count how many settings TM assignments reference this TM collection.
-- Used to warn before deletion.
SELECT count(*)::int AS count
FROM settings_tm_assignments
WHERE tm_id = $1
  AND settings_profile_live(settings_tm_assignments.settings_profile_id);


-- name: DeleteProjectPendingTMBatch :execrows
-- Up to @lim of the project's pending entries in the tenant's TMs, deleted
-- when the project completes. Pending entries are working copies: what lasts
-- is the confirmed entry that job completion writes.
DELETE FROM translation_memory
WHERE id = ANY(ARRAY(
    SELECT tm.id FROM translation_memory tm
    JOIN tm_collections c ON c.id = tm.tm_id AND c.tenant_id = @tenant_id
    WHERE tm.project_id = @project_id::bigint AND tm.status = 'pending'
    LIMIT @lim
));

-- name: DeleteCompletedProjectPendingTMBatch :execrows
-- Internal: the pending sweep. Up to @lim pending entries of completed
-- projects, in every tenant: what a completion left (a large project, or a
-- cleanup that failed). The project is the entry's own, so no tenant mixes.
DELETE FROM translation_memory
WHERE id = ANY(ARRAY(
    SELECT tm.id FROM translation_memory tm
    JOIN projects p ON p.id = tm.project_id AND p.status = 'completed'
    WHERE tm.status = 'pending'
    LIMIT @lim
));
