-- +goose Up
-- +goose StatementBegin

-- The step task whose AI run last sent this row: a re-run of that task leaves
-- a confirmed row out, a later AI step's task sends it. No foreign key: it is
-- only ever compared with the running task's id.
-- deploy-safe: a new nullable column; the old code never reads or writes it.
ALTER TABLE translations ADD COLUMN ai_sent_step_id bigint;
-- A filtered view's copy of each translation keeps it, so a cancel puts it back.
-- deploy-safe: a new nullable column; the old code names the columns it writes.
ALTER TABLE task_view_snapshots ADD COLUMN ai_sent_step_id bigint;

-- Why an AI step run leaves a row out, or NULL when it sends the row. The one
-- rule both the run's list of rows and its skip counts use, checked in order:
--   empty           no target text, or a tag-only source
--   approved        no longer waiting for review (approved or auto-approved),
--                   unless the scope's "confirmed" is score or rewrite
--   already_scored  this task's run already sent it (p_sent_here); waiting for
--                   review: an AI step already gave it a verdict, unless the
--                   scope's "confirmed" is score or rewrite and another task's
--                   step gave it (a step start puts an earlier AI step's
--                   approvals back to waiting, with their verdict)
--   locked          locked
--   out_of_scope    its scope type (p_type, step_scope_type) is one the
--                   step's scope excludes; a NULL scope is the default AI scope
-- p_every (a comment-only review) takes every row with text; p_review_all (a
-- round that re-runs its AI after a rollback) ignores the scope.
-- The nine-argument form stays for servers that still call it.
CREATE OR REPLACE FUNCTION ai_step_skip_reason(p_source text, p_text text, p_status text,
                                               p_predicted boolean, p_locked boolean, p_type text,
                                               p_scope jsonb, p_review_all boolean, p_every boolean,
                                               p_sent_here boolean) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT CASE
        WHEN p_text IS NULL OR p_source = '' THEN 'empty'
        WHEN p_every THEN NULL
        WHEN p_status <> 'needs_review' AND COALESCE(p_scope ->> 'confirmed', '') NOT IN ('score', 'rewrite')
            THEN 'approved'
        WHEN p_sent_here AND (p_status <> 'needs_review' OR p_predicted) THEN 'already_scored'
        WHEN p_status = 'needs_review' AND p_predicted
             AND COALESCE(p_scope ->> 'confirmed', '') NOT IN ('score', 'rewrite') THEN 'already_scored'
        WHEN p_locked THEN 'locked'
        WHEN p_review_all THEN NULL
        WHEN COALESCE(COALESCE(p_scope, step_scope_default('ai', false)) -> 'exclude_types' ? p_type, false)
            THEN 'out_of_scope'
    END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP FUNCTION IF EXISTS ai_step_skip_reason(text, text, text, boolean, boolean, text, jsonb, boolean, boolean, boolean);
ALTER TABLE task_view_snapshots DROP COLUMN IF EXISTS ai_sent_step_id;
ALTER TABLE translations DROP COLUMN IF EXISTS ai_sent_step_id;
-- +goose StatementEnd
