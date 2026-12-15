-- +goose Up
-- QA scope: which segments a QA run checks. A scope is a jsonb object
--   {"exclude_locked": bool, "exclude_origins": [..], "exclude_statuses": [..]}
-- and {} is everything. qa_profiles.scope is the profile's default;
-- jobs.qa_run_scope is the one-off scope of the job's last run when it
-- overrode the profile's (NULL: the profile's scope applies).
ALTER TABLE qa_profiles ADD COLUMN scope jsonb NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE jobs ADD COLUMN qa_run_scope jsonb;

-- The QA scope origin of a row: one of ice, exact_tm, fuzzy_tm, mt, human,
-- file_import. A row with no automation origin, or one a person edited after
-- the automation fill, is human.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION qa_scope_origin(p_origin text, p_match smallint, p_origin_edited boolean) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT CASE
        WHEN p_origin IS NULL OR p_origin_edited THEN 'human'
        WHEN p_origin = 'tm' AND p_match >= 101 THEN 'ice'
        WHEN p_origin = 'tm' AND p_match = 100 THEN 'exact_tm'
        WHEN p_origin = 'tm' THEN 'fuzzy_tm'
        WHEN p_origin IN ('mt', 'ape') THEN 'mt'
        ELSE 'file_import'
    END
$$;
-- +goose StatementEnd

-- The QA scope status of a row: untranslated (no target text), confirmed
-- (approved or auto-approved) or draft.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION qa_scope_status(p_status text, p_text text) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT CASE
        WHEN p_text IS NULL THEN 'untranslated'
        WHEN p_status IN ('approved', 'auto_approved') THEN 'confirmed'
        ELSE 'draft'
    END
$$;
-- +goose StatementEnd

-- Whether a row is inside a QA scope. The single definition every QA run and
-- every QA findings read uses.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION qa_in_scope(p_scope jsonb, p_locked boolean, p_origin text, p_match smallint,
                                       p_origin_edited boolean, p_status text, p_text text) RETURNS boolean
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT NOT (COALESCE((p_scope ->> 'exclude_locked')::boolean, false) AND p_locked)
       AND NOT COALESCE(p_scope -> 'exclude_origins' ? qa_scope_origin(p_origin, p_match, p_origin_edited), false)
       AND NOT COALESCE(p_scope -> 'exclude_statuses' ? qa_scope_status(p_status, p_text), false)
$$;
-- +goose StatementEnd

-- The scope a job's QA findings are shown in: its last run's one-off scope,
-- else its project's QA profile scope, else everything. Findings of rows
-- outside it are kept but not shown.
CREATE VIEW qa_job_scopes AS
SELECT j.file_id, j.target_language,
       COALESCE(j.qa_run_scope, qp.scope, '{}'::jsonb) AS scope
FROM jobs j
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
JOIN settings_profiles sp ON sp.id = p.settings_profile_id
LEFT JOIN qa_profiles qp ON qp.id = sp.qa_profile_id;

-- +goose Down
DROP VIEW IF EXISTS qa_job_scopes;
DROP FUNCTION IF EXISTS qa_in_scope(jsonb, boolean, text, smallint, boolean, text, text);
DROP FUNCTION IF EXISTS qa_scope_status(text, text);
DROP FUNCTION IF EXISTS qa_scope_origin(text, smallint, boolean);
ALTER TABLE jobs DROP COLUMN IF EXISTS qa_run_scope;
ALTER TABLE qa_profiles DROP COLUMN IF EXISTS scope;
