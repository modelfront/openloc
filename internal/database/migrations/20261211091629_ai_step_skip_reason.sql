-- +goose Up
-- +goose StatementBegin

-- Why an AI step run leaves a row out, or NULL when it sends the row. The one
-- rule both the run's list of rows and its skip counts use, checked in order:
--   empty           no target text, or a tag-only source
--   approved        no longer waiting for review (approved or auto-approved)
--   already_scored  an AI step already gave it a verdict
--   locked          locked
--   out_of_scope    its scope type (p_type, step_scope_type) is one the
--                   step's scope excludes; a NULL scope is the default AI scope
-- p_every (a comment-only review) takes every row with text; p_review_all (a
-- round that re-runs its AI after a rollback) ignores the scope.
CREATE OR REPLACE FUNCTION ai_step_skip_reason(p_source text, p_text text, p_status text,
                                               p_predicted boolean, p_locked boolean, p_type text,
                                               p_scope jsonb, p_review_all boolean, p_every boolean) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT CASE
        WHEN p_text IS NULL OR p_source = '' THEN 'empty'
        WHEN p_every THEN NULL
        WHEN p_status <> 'needs_review' THEN 'approved'
        WHEN p_predicted THEN 'already_scored'
        WHEN p_locked THEN 'locked'
        WHEN p_review_all THEN NULL
        WHEN COALESCE(COALESCE(p_scope, step_scope_default('ai', false)) -> 'exclude_types' ? p_type, false)
            THEN 'out_of_scope'
    END
$$;

-- The last AI run of a step's task: {sent, skipped: [{reason, type, count}]},
-- what the task shows until the next run. NULL before its first run.
ALTER TABLE job_step_assignments ADD COLUMN ai_last_run jsonb;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE job_step_assignments DROP COLUMN IF EXISTS ai_last_run;
DROP FUNCTION IF EXISTS ai_step_skip_reason(text, text, text, boolean, boolean, text, jsonb, boolean, boolean);
-- +goose StatementEnd
