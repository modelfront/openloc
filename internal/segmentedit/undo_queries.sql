-- name: JoinSnapshot :one
-- Internal: the caller has checked the job in the tenant. What a join of the
-- translations @translation_ids (on segments @segment_ids) is about to change,
-- read before it changes anything: the translations, the language rows among
-- the segments, and the numbering of the job's language rows at @positions.
-- The join keeps it in its history entry, for its undo.
SELECT jsonb_build_object(
    'positions', to_jsonb(@positions::int[]),
    'translations', COALESCE((SELECT jsonb_agg(to_jsonb(t)) FROM translations t
        WHERE t.id = ANY(@translation_ids::bigint[])), '[]'::jsonb),
    'segments', COALESCE((SELECT jsonb_agg(to_jsonb(s)) FROM segments s
        WHERE s.id = ANY(@segment_ids::bigint[]) AND s.target_language IS NOT NULL), '[]'::jsonb),
    'numbering', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', s.id, 'sub_position', s.sub_position)) FROM segments s
        WHERE s.file_id = @file_id AND s.target_language = @target_language::text
          AND s.position = ANY(@positions::int[])), '[]'::jsonb)
)::jsonb AS snapshot;

-- name: GetJoinUndo :one
-- Internal: the join that made translation @translation_id, with what it
-- saved for its undo, when that join is still the row's last change: its
-- history entry is the newest, the row has not changed since, the job's step
-- in progress is the one of the join, no step round started or ended on the
-- row after it, and it is under 30 days old. ListTranslationHistory's
-- `undoable` repeats these rules; change both together. Locks the row, so no
-- save slips in before the undo writes it. The caller has checked the job in
-- the tenant.
SELECT h.id, (h.details->'undo')::jsonb AS undo, t.segment_id
FROM translation_history h
JOIN translations t ON t.id = h.translation_id
WHERE h.translation_id = @translation_id AND h.kind = 'joined'
  AND h.id = (SELECT max(x.id) FROM translation_history x WHERE x.translation_id = h.translation_id)
  AND t.updated_at = (h.details->'undo'->>'version')::timestamptz
  AND h.job_step_assignment_id IS NOT DISTINCT FROM sqlc.narg(job_step_assignment_id)::bigint
  AND NOT EXISTS (SELECT 1 FROM translation_step_statuses ss
                  WHERE ss.translation_id = h.translation_id
                    AND GREATEST(ss.started_at, ss.ended_at) > h.created_at)
  AND h.created_at > now() - interval '30 days'
FOR UPDATE OF t;

-- name: RestoreJoinSegments :exec
-- Internal: puts back the language rows a join removed, with their ids.
INSERT INTO segments OVERRIDING SYSTEM VALUE
SELECT (r).* FROM jsonb_populate_recordset(NULL::segments, @segments::jsonb) AS r;

-- name: RestoreJoinKeptTranslation :exec
-- Internal: the columns a join changes on the row it keeps (the segment it
-- moves to, the joined text and what a new source clears), back as they were.
UPDATE translations t
SET segment_id = r.segment_id,
    step_edited = r.step_edited,
    origin_edited = r.origin_edited,
    active_text = r.active_text,
    active_rich_text = r.active_rich_text,
    status = r.status,
    predict_outcome = r.predict_outcome,
    qe_note = r.qe_note,
    tm_match_percent = r.tm_match_percent,
    tm_placeables_replaced = r.tm_placeables_replaced,
    match_from_file = r.match_from_file,
    edited_by = r.edited_by,
    updated_at = r.updated_at
FROM jsonb_populate_record(NULL::translations, @translation::jsonb) r
WHERE t.id = r.id;

-- name: RestoreJoinTranslations :exec
-- Internal: puts back the translations a join removed, with their ids.
INSERT INTO translations OVERRIDING SYSTEM VALUE
SELECT (r).* FROM jsonb_populate_recordset(NULL::translations, @translations::jsonb) AS r;

-- name: DeleteHistoryEntry :exec
-- Internal: the join's own history entry, which its undo takes back.
DELETE FROM translation_history WHERE id = @id;

-- name: RestoreJoinNumbering :exec
-- Internal: the numbering of the job's language rows at the join's positions,
-- back as it was.
UPDATE segments s
SET sub_position = (x->>'sub_position')::int
FROM jsonb_array_elements(@numbering::jsonb) x
WHERE s.id = (x->>'id')::bigint AND s.sub_position <> (x->>'sub_position')::int;
