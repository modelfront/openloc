-- +goose NO TRANSACTION
-- +goose Up
-- Each step commits on its own, so the CHECK is replaced without a long lock
-- on translations: the NOT VALID check takes a brief ACCESS EXCLUSIVE lock,
-- and VALIDATE scans under SHARE UPDATE EXCLUSIVE, which lets reads and
-- writes through. Every step waits at most 10s for its lock: waiting longer
-- behind a long transaction would hold up every read and write queued behind
-- it, so the migration fails instead and the deploy stops before the rollout.
-- Each step is one string between StatementBegin and StatementEnd, which the
-- driver sends as one simple query: Postgres runs it as one transaction, so
-- SET LOCAL holds for the step only, and a failed step rolls back whole. No
-- BEGIN/COMMIT: a failure would leave the session inside an aborted
-- transaction. The DDL stays plain SQL so sqlc reads the schema from it. The
-- guards make a re-run after a partial failure safe. The functions and the
-- table the old code calls go last, so old pods keep working through the
-- scans of translations.

-- An empty text with text_deleted_at set becomes no target (NULL), which the
-- check below allows. Skipped on a re-run that finds the column gone.
-- +goose StatementBegin
DO $$
BEGIN
    SET LOCAL lock_timeout = '10s';
    IF EXISTS (SELECT 1 FROM information_schema.columns
               WHERE table_schema = current_schema() AND table_name = 'translations'
                 AND column_name = 'text_deleted_at') THEN
        UPDATE translations SET active_text = NULL, active_rich_text = NULL
        WHERE text_deleted_at IS NOT NULL AND active_text = '';
    END IF;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
SET LOCAL lock_timeout = '10s';
ALTER TABLE translations DROP CONSTRAINT IF EXISTS translations_empty_target_has_tags;
-- deploy-safe: NOT safe for the old code, which may still store an empty text with text_deleted_at: that write fails until the rollout ends. The owner accepted that short outage.
ALTER TABLE translations
    ADD CONSTRAINT translations_empty_target_has_tags
    CHECK (active_text IS NULL OR active_text <> '' OR coalesce(active_rich_text, '') <> '') NOT VALID;
-- +goose StatementEnd

-- +goose StatementBegin
SET LOCAL lock_timeout = '10s';
ALTER TABLE translations VALIDATE CONSTRAINT translations_empty_target_has_tags;
-- +goose StatementEnd

-- +goose StatementBegin
SET LOCAL lock_timeout = '10s';
-- deploy-safe: NOT safe for the old code, which still reads this column: old pods fail until the rollout ends. The owner accepted that short outage.
ALTER TABLE translations DROP COLUMN IF EXISTS text_deleted_at;
-- +goose StatementEnd

-- +goose StatementBegin
SET LOCAL lock_timeout = '10s';
DROP INDEX IF EXISTS idx_jobs_untouched_due;
-- deploy-safe: same short outage as above.
ALTER TABLE jobs DROP COLUMN IF EXISTS completed_at;
-- deploy-safe: same short outage as above.
ALTER TABLE jobs DROP COLUMN IF EXISTS untouched_swept_at;
-- deploy-safe: same short outage as above.
ALTER TABLE jobs DROP COLUMN IF EXISTS untouched_deleted_segments;
-- +goose StatementEnd

-- +goose StatementBegin
SET LOCAL lock_timeout = '10s';
ALTER TABLE tenants DROP CONSTRAINT IF EXISTS tenants_untouched_output_days_check;
-- deploy-safe: same short outage as above.
ALTER TABLE tenants DROP COLUMN IF EXISTS untouched_output_days;
-- deploy-safe: same short outage as above.
ALTER TABLE tenants DROP COLUMN IF EXISTS untouched_output_from;
-- +goose StatementEnd

-- +goose StatementBegin
SET LOCAL lock_timeout = '10s';
DROP FUNCTION IF EXISTS translation_untouched_output(bigint, text, text, bigint, boolean, boolean, boolean, text, timestamptz);
DROP FUNCTION IF EXISTS translation_text_deleted(timestamptz, text);
-- deploy-safe: same short outage as above.
DROP TABLE IF EXISTS untouched_output_state;
-- +goose StatementEnd

-- +goose Down
-- Down restores the objects empty, in the reverse order of Up, each step with
-- the same 10s lock wait. A function body is checked against the tables it
-- reads, which takes their locks, so the functions sit in a bounded step too,
-- after the table they read.
-- +goose StatementBegin
DO $do$
BEGIN
    SET LOCAL lock_timeout = '10s';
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
    CREATE OR REPLACE FUNCTION translation_text_deleted(p_text_deleted_at timestamptz, p_active_text text)
    RETURNS boolean LANGUAGE sql IMMUTABLE PARALLEL SAFE
    AS $$ SELECT COALESCE(p_text_deleted_at IS NOT NULL AND p_active_text = '', false) $$;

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
END $do$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
BEGIN
    SET LOCAL lock_timeout = '10s';
    ALTER TABLE tenants ADD COLUMN IF NOT EXISTS untouched_output_days integer;
    ALTER TABLE tenants ADD COLUMN IF NOT EXISTS untouched_output_from timestamptz;
    ALTER TABLE tenants DROP CONSTRAINT IF EXISTS tenants_untouched_output_days_check;
    ALTER TABLE tenants ADD CONSTRAINT tenants_untouched_output_days_check CHECK (untouched_output_days >= 0);
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
BEGIN
    SET LOCAL lock_timeout = '10s';
    ALTER TABLE jobs ADD COLUMN IF NOT EXISTS completed_at timestamptz;
    ALTER TABLE jobs ADD COLUMN IF NOT EXISTS untouched_swept_at timestamptz;
    ALTER TABLE jobs ADD COLUMN IF NOT EXISTS untouched_deleted_segments integer NOT NULL DEFAULT 0;
    CREATE INDEX IF NOT EXISTS idx_jobs_untouched_due ON jobs (id)
        WHERE status = 'completed' AND (untouched_swept_at IS NULL OR untouched_swept_at < completed_at);
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
BEGIN
    SET LOCAL lock_timeout = '10s';
    ALTER TABLE translations ADD COLUMN IF NOT EXISTS text_deleted_at timestamptz;
    ALTER TABLE translations DROP CONSTRAINT IF EXISTS translations_empty_target_has_tags;
    ALTER TABLE translations
        ADD CONSTRAINT translations_empty_target_has_tags
        CHECK (active_text IS NULL OR active_text <> '' OR coalesce(active_rich_text, '') <> ''
               OR text_deleted_at IS NOT NULL) NOT VALID;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
BEGIN
    SET LOCAL lock_timeout = '10s';
    ALTER TABLE translations VALIDATE CONSTRAINT translations_empty_target_has_tags;
END $$;
-- +goose StatementEnd
