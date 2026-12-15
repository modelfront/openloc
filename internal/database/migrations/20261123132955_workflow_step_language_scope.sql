-- +goose Up
-- +goose StatementBegin

-- Which target languages a workflow step runs for. A project's jobs are
-- file × target language, and a job gets a task for a step only when the step
-- runs for its language:
--     all    — every target language (scope_languages is empty)
--     only   — the languages in scope_languages and no other
--     except — every target language but the ones in scope_languages
-- A language added to the project later is outside an `only` step and inside
-- an `except` step, which is why the mode is stored and not just a list.
-- Codes are normalized language codes, as jobs.target_language holds them.
ALTER TABLE workflow_steps
    ADD COLUMN language_scope  text   NOT NULL DEFAULT 'all',
    ADD COLUMN scope_languages text[] NOT NULL DEFAULT '{}',
    ADD CONSTRAINT workflow_steps_language_scope_check
        CHECK (language_scope IN ('all', 'only', 'except')),
    ADD CONSTRAINT workflow_steps_scope_languages_check
        CHECK ((language_scope = 'all') = (cardinality(scope_languages) = 0));

-- +goose StatementEnd

-- A job's steps are the project's steps that run for its language, so "the
-- job's first step" and "the last step a clear is allowed in" are read from
-- the job's own tasks.

-- +goose StatementBegin
-- The order of the job's first step (0 for a job without tasks). Apply TM and
-- Apply MT are allowed only in it.
CREATE FUNCTION job_first_step_order(p_job_id bigint) RETURNS int
LANGUAGE sql STABLE PARALLEL SAFE AS $$
    SELECT COALESCE(MIN(ws.step_order), 0)::int
    FROM job_step_assignments jsa
    JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
    WHERE jsa.job_id = p_job_id
$$;
-- +goose StatementEnd

-- +goose StatementBegin
-- The last step a job's translations may still be cleared in: its first human
-- or hybrid step. Automated steps before it (Pre-translation, AI) don't count.
-- A job with no human or hybrid step allows only its first step.
CREATE OR REPLACE FUNCTION job_last_clear_step_order(p_job_id bigint) RETURNS int
LANGUAGE sql STABLE PARALLEL SAFE AS $$
    SELECT COALESCE(MIN(ws.step_order) FILTER (WHERE ws.step_type IN ('human', 'hybrid')),
                    MIN(ws.step_order), 0)::int
    FROM job_step_assignments jsa
    JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
    WHERE jsa.job_id = p_job_id
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION job_last_clear_step_order(p_job_id bigint) RETURNS int
LANGUAGE sql STABLE PARALLEL SAFE AS $$
    SELECT COALESCE((
        SELECT project_last_clear_step_order(f.project_id)
        FROM jobs j
        JOIN files f ON f.id = j.file_id
        WHERE j.id = p_job_id
    ), 0)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DROP FUNCTION job_first_step_order(bigint);
-- +goose StatementEnd

-- +goose StatementBegin

ALTER TABLE workflow_steps
    DROP CONSTRAINT workflow_steps_scope_languages_check,
    DROP CONSTRAINT workflow_steps_language_scope_check,
    DROP COLUMN scope_languages,
    DROP COLUMN language_scope;

-- +goose StatementEnd
