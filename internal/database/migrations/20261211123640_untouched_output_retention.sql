-- +goose NO TRANSACTION
-- +goose Up
-- Machine output nobody touched is deleted some days after its job closes
-- (internal/retention).
--
-- translations.text_deleted_at: when the sweep blanked the row's text. A
-- deleted text is active_text '' with text_deleted_at set; a person's later
-- write puts text back, and the pair no longer holds.
--
-- Each statement commits on its own, so the CHECK is replaced without a long
-- lock: the NOT VALID check touches only the catalog (a brief ACCESS
-- EXCLUSIVE lock), and VALIDATE scans under SHARE UPDATE EXCLUSIVE, which
-- lets reads and writes through. The IF EXISTS / IF NOT EXISTS guards make a
-- re-run after a partial failure safe.
ALTER TABLE translations ADD COLUMN IF NOT EXISTS text_deleted_at timestamptz;

-- The new check allows everything the old one did, and a deleted text.
ALTER TABLE translations DROP CONSTRAINT IF EXISTS translations_empty_target_has_tags;
-- deploy-safe: allows more than the constraint it replaces, so every write of the code on master passes
ALTER TABLE translations
    ADD CONSTRAINT translations_empty_target_has_tags
    CHECK (active_text IS NULL OR active_text <> '' OR coalesce(active_rich_text, '') <> ''
           OR text_deleted_at IS NOT NULL) NOT VALID;
ALTER TABLE translations VALIDATE CONSTRAINT translations_empty_target_has_tags;

-- jobs.completed_at: when the job last became completed (UpdateJobStatus).
-- A completed job's last change is never earlier than its close, so
-- updated_at is a safe stand-in for the jobs completed before this column.
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS completed_at timestamptz;
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS untouched_swept_at timestamptz;
-- deploy-safe: the default fills it for the code on master, which never names it
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS untouched_deleted_segments integer NOT NULL DEFAULT 0;
UPDATE jobs SET completed_at = updated_at WHERE status = 'completed' AND completed_at IS NULL;
-- The jobs the sweep has not finished since they closed, in id order: the
-- predicate is ListUntouchedOutputDueJobs's own, so its scan reads only them.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_jobs_untouched_due ON jobs (id)
    WHERE status = 'completed' AND (untouched_swept_at IS NULL OR untouched_swept_at < completed_at);

-- tenants.untouched_output_days: NULL = the server's number, 0 = never.
-- tenants.untouched_output_from: when the rule began for the organization.
ALTER TABLE tenants ADD COLUMN IF NOT EXISTS untouched_output_days integer;
ALTER TABLE tenants ADD COLUMN IF NOT EXISTS untouched_output_from timestamptz;
ALTER TABLE tenants DROP CONSTRAINT IF EXISTS tenants_untouched_output_days_check;
-- deploy-safe: on a new column that only the new code writes
ALTER TABLE tenants ADD CONSTRAINT tenants_untouched_output_days_check CHECK (untouched_output_days >= 0);

-- A person approved text that stays machine-approved (bulk Confirm, Approve
-- all, a lock). Nothing here uses the value.
ALTER TYPE translation_history_kind ADD VALUE IF NOT EXISTS 'reapproved';

-- The rule's own state on this server, one row.
-- signals_since: the oldest a translation (and its job) may be to be deleted.
-- The code that writes the `reapproved` trace starts with this migration, and
-- the old pods serve until the rollout ends, so it is a day after the
-- migration ran; an older row may miss a person's touch and is kept.
-- server_days: the server's days the sweep last ran with; when they go down,
-- every started organization's period starts again.
-- dry_run_after_job_id: where a dry run cut short goes on.
-- floor_job_id: the highest job id when the migration ran. Every job up to it
-- was made before signals_since, so the sweep lists only the jobs after it.
CREATE TABLE IF NOT EXISTS untouched_output_state (
    id boolean PRIMARY KEY DEFAULT true CHECK (id),
    signals_since timestamptz NOT NULL,
    server_days integer,
    dry_run_after_job_id bigint NOT NULL DEFAULT 0,
    floor_job_id bigint NOT NULL DEFAULT 0
);
INSERT INTO untouched_output_state (signals_since, floor_job_id)
VALUES (now() + interval '1 day', (SELECT COALESCE(max(id), 0) FROM jobs))
ON CONFLICT (id) DO NOTHING;

-- The sweep deleted the text: an empty text with text_deleted_at set. A
-- person's later write puts text back, and the pair no longer holds.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION translation_text_deleted(p_text_deleted_at timestamptz, p_active_text text)
RETURNS boolean LANGUAGE sql IMMUTABLE PARALLEL SAFE
AS $$ SELECT COALESCE(p_text_deleted_at IS NOT NULL AND p_active_text = '', false) $$;
-- +goose StatementEnd

-- The whole test of machine output nobody touched, on a translation's own
-- columns (pass the row being locked, so a re-check reads its latest
-- version). On the row: MT, AI translation or AI post-edit output (never a TM
-- fill or a file import), not approved, never written, edited, step-edited or
-- locked by a person, with text not yet deleted, created since
-- signals_since. Around it, none of: a history row of a person's kind
-- (anything but the machine fills, auto-approval and Clear), an approved or
-- edited step round, a comment (deleted and AI ones too), an ignored QA
-- finding, a filtered view's copy, a live hold.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION translation_untouched_output(
    p_id bigint, p_origin text, p_status text, p_edited_by bigint, p_origin_edited boolean,
    p_step_edited boolean, p_locked boolean, p_active_text text, p_created_at timestamptz)
RETURNS boolean LANGUAGE sql STABLE
AS $$
SELECT COALESCE(
    p_origin IN ('mt', 'ape')
    AND p_status IN ('needs_review', 'auto_approved')
    AND p_edited_by IS NULL
    AND NOT p_origin_edited
    AND NOT p_step_edited
    AND NOT p_locked
    AND p_active_text <> ''
    AND p_created_at >= (SELECT signals_since FROM untouched_output_state)
    AND NOT EXISTS (
        SELECT 1 FROM translation_history h
        WHERE h.translation_id = p_id AND h.kind NOT IN ('mt', 'ape', 'tm', 'auto_approved', 'cleared'))
    AND NOT EXISTS (
        SELECT 1 FROM translation_step_statuses ss
        WHERE ss.translation_id = p_id AND (ss.status = 'approved' OR ss.human_edited))
    AND NOT EXISTS (SELECT 1 FROM segment_comments c WHERE c.translation_id = p_id)
    AND NOT EXISTS (SELECT 1 FROM qa_results q WHERE q.translation_id = p_id AND q.ignored)
    AND NOT EXISTS (SELECT 1 FROM task_view_snapshots v WHERE v.translation_id = p_id)
    AND NOT EXISTS (SELECT 1 FROM translation_holds th WHERE th.translation_id = p_id AND th.expires_at > now()),
    false)
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION IF EXISTS translation_untouched_output(bigint, text, text, bigint, boolean, boolean, boolean, text, timestamptz);
DROP FUNCTION IF EXISTS translation_text_deleted(timestamptz, text);
DROP TABLE IF EXISTS untouched_output_state;

-- Blanked rows become no target (NULL), which the old check allows. Enum
-- values cannot be dropped, so the type is rebuilt; the `reapproved` rows go
-- with it (status events: no state derives from them).
UPDATE translations SET active_text = NULL, active_rich_text = NULL
WHERE text_deleted_at IS NOT NULL AND active_text = '';
ALTER TABLE translations DROP CONSTRAINT IF EXISTS translations_empty_target_has_tags;
ALTER TABLE translations
    ADD CONSTRAINT translations_empty_target_has_tags
    CHECK (active_text IS NULL OR active_text <> '' OR coalesce(active_rich_text, '') <> '') NOT VALID;
ALTER TABLE translations VALIDATE CONSTRAINT translations_empty_target_has_tags;
ALTER TABLE translations DROP COLUMN IF EXISTS text_deleted_at;

DROP INDEX CONCURRENTLY IF EXISTS idx_jobs_untouched_due;
ALTER TABLE jobs DROP COLUMN IF EXISTS completed_at;
ALTER TABLE jobs DROP COLUMN IF EXISTS untouched_swept_at;
ALTER TABLE jobs DROP COLUMN IF EXISTS untouched_deleted_segments;

ALTER TABLE tenants DROP CONSTRAINT IF EXISTS tenants_untouched_output_days_check;
ALTER TABLE tenants DROP COLUMN IF EXISTS untouched_output_days;
ALTER TABLE tenants DROP COLUMN IF EXISTS untouched_output_from;

DELETE FROM translation_history WHERE kind = 'reapproved';
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_enum e JOIN pg_type t ON t.oid = e.enumtypid
               WHERE t.typname = 'translation_history_kind' AND e.enumlabel = 'reapproved') THEN
        CREATE TYPE translation_history_kind_old AS ENUM (
            'tm', 'mt', 'ape', 'human', 'propagation', 'file_import', 'cleared',
            'approved', 'auto_approved', 'unconfirmed', 'split', 'joined'
        );
        ALTER TABLE translation_history
            ALTER COLUMN kind TYPE translation_history_kind_old
            USING kind::text::translation_history_kind_old;
        DROP TYPE translation_history_kind;
        ALTER TYPE translation_history_kind_old RENAME TO translation_history_kind;
    END IF;
END $$;
-- +goose StatementEnd
