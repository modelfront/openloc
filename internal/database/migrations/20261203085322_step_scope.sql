-- +goose Up
-- +goose StatementBegin

-- A step's scope: which segment types its AI run takes, and which types it
-- approves or locks when it starts. A jsonb object
--   {"exclude_types": [..], "approve_types": [..], "lock_types": [..]}
-- where {} takes every type and approves or locks nothing. A library
-- definition holds the scope; a project or template step copies it. An insert
-- that sets no scope gets the default (step_scope_fill below).
ALTER TABLE step_definitions ADD COLUMN scope jsonb;
ALTER TABLE workflow_steps ADD COLUMN scope jsonb;

-- A saved analysis's words per AI step: [{workflow_step_id, name,
-- step_order, words}], the source words each AI or hybrid step of the job's
-- workflow would send to the AI. NULL on analyses saved before it existed.
ALTER TABLE job_analysis ADD COLUMN ai_step_words jsonb;

-- A step that approves a segment when it starts records 'step': the row is
-- approved, but it is not a person's confirmation, so it is not written to
-- the TM.
ALTER TABLE translations DROP CONSTRAINT IF EXISTS translations_confirmed_via_check;
ALTER TABLE translations
    ADD CONSTRAINT translations_confirmed_via_check CHECK (confirmed_via IN ('user', 'assistant', 'file_import', 'step')) NOT VALID;
ALTER TABLE translations VALIDATE CONSTRAINT translations_confirmed_via_check;

-- The scope type of a row: untranslated (no target text), human (a person
-- wrote, edited or confirmed it), file_import (target text or a match a
-- bilingual file brought, unedited), else its QA scope origin: ice, exact_tm,
-- fuzzy_tm or mt.
CREATE OR REPLACE FUNCTION step_scope_type(p_origin text, p_match smallint, p_origin_edited boolean,
                                           p_edited_by bigint, p_text text, p_match_from_file boolean) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT CASE
        WHEN p_text IS NULL THEN 'untranslated'
        WHEN p_edited_by IS NOT NULL THEN 'human'
        WHEN p_match_from_file AND NOT p_origin_edited THEN 'file_import'
        ELSE qa_scope_origin(p_origin, p_match, p_origin_edited)
    END
$$;

-- The scope a step gets when none is chosen: an AI step skips people's text;
-- the step a job starts on approves clean ICE and 100% matches.
CREATE OR REPLACE FUNCTION step_scope_default(p_step_type text, p_first boolean) RETURNS jsonb
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT CASE WHEN p_step_type IN ('ai', 'hybrid')
                THEN '{"exclude_types": ["human"]}'::jsonb ELSE '{}'::jsonb END
        || CASE WHEN p_first THEN '{"approve_types": ["exact_tm", "ice"]}'::jsonb ELSE '{}'::jsonb END
$$;

UPDATE workflow_steps ws
SET scope = step_scope_default(ws.step_type,
    ws.step_order = (SELECT min(w2.step_order) FROM workflow_steps w2
                     WHERE w2.settings_profile_id = ws.settings_profile_id));

-- A definition can be a first step: the built-in Pre-translation step, the
-- default Translation step, and any step first in a library workflow.
UPDATE step_definitions sd
SET scope = step_scope_default(sd.step_type,
    sd.system_key = 'pretranslate'
    OR (sd.system_key IS NULL AND lower(sd.name) = 'translation')
    OR EXISTS (
        SELECT 1 FROM workflow_definition_steps wds
        WHERE wds.step_definition_id = sd.id
          AND wds.step_order = (SELECT min(w2.step_order) FROM workflow_definition_steps w2
                                WHERE w2.workflow_id = wds.workflow_id)
    ));

-- An insert with no scope takes the default: a workflow step by its place, a
-- definition as a first step when it is the built-in Pre-translation or the
-- default Translation step, which code from before this migration inserts
-- with no scope. Library steps people create always carry their scope
-- (stepdef.Create).
CREATE OR REPLACE FUNCTION step_scope_fill() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.scope IS NULL THEN
        IF TG_TABLE_NAME = 'workflow_steps' THEN
            NEW.scope := step_scope_default(NEW.step_type, NEW.step_order = 0);
        ELSE
            NEW.scope := step_scope_default(NEW.step_type,
                NEW.system_key = 'pretranslate' OR (NEW.system_key IS NULL AND lower(NEW.name) = 'translation'));
        END IF;
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER workflow_steps_scope_fill BEFORE INSERT ON workflow_steps
    FOR EACH ROW EXECUTE FUNCTION step_scope_fill();
CREATE TRIGGER step_definitions_scope_fill BEFORE INSERT ON step_definitions
    FOR EACH ROW EXECUTE FUNCTION step_scope_fill();

-- deploy-safe: every row is filled above, and the trigger fills inserts that
-- set no scope, the old code's included.
ALTER TABLE workflow_steps ALTER COLUMN scope SET NOT NULL;
ALTER TABLE step_definitions ALTER COLUMN scope SET NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TRIGGER IF EXISTS step_definitions_scope_fill ON step_definitions;
DROP TRIGGER IF EXISTS workflow_steps_scope_fill ON workflow_steps;
DROP FUNCTION IF EXISTS step_scope_fill();
DROP FUNCTION IF EXISTS step_scope_default(text, boolean);
DROP FUNCTION IF EXISTS step_scope_type(text, smallint, boolean, bigint, text, boolean);
-- 'file_import' is the old value that also stays out of TM write-back.
UPDATE translations SET confirmed_via = 'file_import' WHERE confirmed_via = 'step';
ALTER TABLE translations DROP CONSTRAINT IF EXISTS translations_confirmed_via_check;
ALTER TABLE translations
    ADD CONSTRAINT translations_confirmed_via_check CHECK (confirmed_via IN ('user', 'assistant', 'file_import')) NOT VALID;
ALTER TABLE translations VALIDATE CONSTRAINT translations_confirmed_via_check;
ALTER TABLE job_analysis DROP COLUMN IF EXISTS ai_step_words;
ALTER TABLE workflow_steps DROP COLUMN IF EXISTS scope;
ALTER TABLE step_definitions DROP COLUMN IF EXISTS scope;
-- +goose StatementEnd
