-- +goose Up
-- The whole schema up to this version, with the rows every database starts
-- with. A database that already has it records the same version and skips this
-- file; `server migrate` refuses one that has only a part of it
-- (squashed_versions.txt).
--
-- Every name below is schema-qualified, as pg_dump writes it. The settings
-- last until the end of this transaction.
-- +goose StatementBegin
SET LOCAL check_function_bodies = false;
SET LOCAL search_path = '';

CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public;

CREATE TYPE public.analysis_status AS ENUM (
    'pending',
    'running',
    'completed',
    'failed'
);

CREATE TYPE public.file_format AS ENUM (
    'json_i18n',
    'po',
    'pot',
    'xliff',
    'markdown',
    'html',
    'pdf',
    'docx',
    'apple_strings',
    'android_xml',
    'txt',
    'xlsx',
    'xml',
    'pptx',
    'mdx',
    'idml',
    'svg'
);

CREATE TYPE public.predict_outcome AS ENUM (
    'approved',
    'ape_approved',
    'ape_needs_review',
    'rejected'
);

CREATE TYPE public.project_status AS ENUM (
    'draft',
    'in_progress',
    'completed',
    'on_hold'
);

CREATE TYPE public.tm_entry_origin AS ENUM (
    'editor',
    'import'
);

CREATE TYPE public.tm_entry_status AS ENUM (
    'confirmed',
    'pending'
);

CREATE TYPE public.translation_history_kind AS ENUM (
    'tm',
    'mt',
    'ape',
    'human',
    'propagation',
    'file_import',
    'cleared',
    'approved',
    'auto_approved',
    'unconfirmed',
    'split',
    'joined'
);

CREATE TYPE public.translation_origin AS ENUM (
    'tm',
    'mt',
    'ape',
    'file_import'
);

CREATE TYPE public.translation_phase AS ENUM (
    'tm',
    'mt',
    'predict'
);

CREATE TYPE public.translation_status AS ENUM (
    'needs_review',
    'auto_approved',
    'approved'
);

CREATE FUNCTION public.ai_catalog_forget_notify() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    vid bigint;
    pair text;
BEGIN
    IF TG_OP = 'DELETE' THEN
        vid := OLD.vendor_id;
    ELSIF TG_OP = 'INSERT' THEN
        vid := NEW.vendor_id;
    ELSIF TG_TABLE_NAME = 'ai_vendor_tokens' THEN
        IF OLD.api_key_encrypted IS NOT DISTINCT FROM NEW.api_key_encrypted
           AND OLD.connection_id IS NOT DISTINCT FROM NEW.connection_id
           AND OLD.purpose IS NOT DISTINCT FROM NEW.purpose THEN
            RETURN NULL;
        END IF;
        vid := NEW.vendor_id;
    ELSE
        IF OLD.base_url IS NOT DISTINCT FROM NEW.base_url THEN
            RETURN NULL;
        END IF;
        vid := NEW.vendor_id;
    END IF;
    SELECT v.tenant_id::text || '|' || v.provider INTO pair FROM ai_vendors v WHERE v.id = vid;
    IF pair IS NOT NULL THEN
        PERFORM pg_notify('ai_catalog_forget', pair);
    END IF;
    RETURN NULL;
END
$$;

CREATE FUNCTION public.ai_step_skip_reason(p_source text, p_text text, p_status text, p_predicted boolean, p_locked boolean, p_type text, p_scope jsonb, p_review_all boolean, p_every boolean) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    AS $$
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

CREATE FUNCTION public.ai_step_skip_reason(p_source text, p_text text, p_status text, p_predicted boolean, p_locked boolean, p_type text, p_scope jsonb, p_review_all boolean, p_every boolean, p_sent_here boolean) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    AS $$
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

CREATE FUNCTION public.app_store_access_history_append_only() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    RAISE EXCEPTION 'app_store_access_history is append-only: add a row instead';
END;
$$;

CREATE FUNCTION public.cleanup_notifications_on_delete() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    DELETE FROM notifications
    WHERE reference_type = TG_ARGV[0]
      AND reference_id   = OLD.id;
    RETURN OLD;
END;
$$;

CREATE FUNCTION public.cms_job_status_changed() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF NEW.status = 'completed' THEN
        INSERT INTO cms_deliveries (tenant_id, connection_id, project_id, job_id, target_language)
        SELECT f.tenant_id, f.connection_id, f.project_id, NEW.id, NEW.target_language
        FROM cms_files f
        JOIN cms_connections c ON c.id = f.connection_id AND c.deleted_at IS NULL
        WHERE f.file_id = NEW.file_id
        ON CONFLICT (job_id) DO UPDATE
        SET status = 'pending', attempts = 0, next_attempt_at = now(), queued_until = NULL,
            error = '', updated_at = now()
        WHERE cms_deliveries.status = 'reopened';
    ELSIF OLD.status = 'completed' THEN
        UPDATE cms_deliveries SET status = 'reopened', updated_at = now()
        WHERE job_id = NEW.id AND status IN ('pending', 'delivered', 'failed');
    END IF;
    RETURN NULL;
END
$$;

CREATE FUNCTION public.job_first_step_order(p_job_id bigint) RETURNS integer
    LANGUAGE sql STABLE PARALLEL SAFE
    AS $$
    SELECT COALESCE(MIN(ws.step_order), 0)::int
    FROM job_step_assignments jsa
    JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
    WHERE jsa.job_id = p_job_id
$$;

CREATE FUNCTION public.job_last_clear_step_order(p_job_id bigint) RETURNS integer
    LANGUAGE sql STABLE PARALLEL SAFE
    AS $$
    SELECT COALESCE(MIN(ws.step_order) FILTER (WHERE ws.step_type IN ('human', 'hybrid')),
                    MIN(ws.step_order), 0)::int
    FROM job_step_assignments jsa
    JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
    WHERE jsa.job_id = p_job_id
$$;

CREATE FUNCTION public.job_translation_stats_compact(p_files bigint[], p_langs text[]) RETURNS void
    LANGUAGE plpgsql
    AS $$
BEGIN
    WITH k AS (
        SELECT DISTINCT st.file_id, st.target_language AS lang
        FROM unnest(p_files, p_langs) AS k(file_id, lang)
        JOIN job_translation_stats st
          ON st.file_id = k.file_id AND (k.lang IS NULL OR st.target_language = k.lang)
    ), due AS (
        SELECT k.file_id, k.lang
        FROM k
        CROSS JOIN LATERAL (
            SELECT count(*) AS n,
                   count(DISTINCT (st.status, st.text_state, st.step_edited, st.edited,
                                   st.predict_this_round, st.locked)) AS combinations
            FROM job_translation_stats st
            WHERE st.file_id = k.file_id AND st.target_language = k.lang
        ) c
        WHERE c.n > 32 AND c.n >= 2 * c.combinations
    ), free AS (
        SELECT st.ctid
        FROM job_translation_stats st
        JOIN due ON st.file_id = due.file_id AND st.target_language = due.lang
        FOR UPDATE OF st SKIP LOCKED
    ), gone AS (
        DELETE FROM job_translation_stats st
        WHERE st.ctid IN (SELECT ctid FROM free)
        RETURNING st.*
    ), folded AS (
        SELECT file_id, target_language, status, text_state, step_edited, edited, predict_this_round, locked,
               sum(segments) AS segments, sum(words) AS words, max(last_activity_at) AS last_activity_at,
               max(max(last_activity_at)) OVER (PARTITION BY file_id, target_language) AS job_last_activity_at
        FROM gone
        GROUP BY file_id, target_language, status, text_state, step_edited, edited, predict_this_round, locked
    )
    INSERT INTO job_translation_stats (file_id, target_language, status, text_state, step_edited, edited,
                                       predict_this_round, locked, segments, words, last_activity_at)
    SELECT file_id, target_language, status, text_state, step_edited, edited, predict_this_round, locked,
           segments, words, last_activity_at
    FROM folded
    WHERE segments <> 0 OR words <> 0 OR last_activity_at = job_last_activity_at;
END
$$;

CREATE FUNCTION public.job_translation_stats_correct(p_files bigint[], p_langs text[], p_lock_rows boolean DEFAULT false, p_reset_activity boolean DEFAULT false) RETURNS void
    LANGUAGE plpgsql
    AS $$
BEGIN
    -- Lock order, the same on every path: a job's translation rows, then its
    -- advisory locks. The delete and update triggers already hold their rows
    -- when they get here. Rows are locked in id order, so two transactions
    -- locking one job's rows queue instead of deadlocking.
    IF p_lock_rows THEN
        PERFORM 1 FROM (
            SELECT t.id
            FROM unnest(p_files, p_langs) AS k(file_id, lang)
            JOIN segments s ON s.file_id = k.file_id
            JOIN translations t ON t.segment_id = s.id AND (k.lang IS NULL OR t.target_language = k.lang)
            ORDER BY t.id
            FOR NO KEY UPDATE OF t
        ) locked;
    END IF;

    -- Advisory locks, each in its own statement, so the recount below reads
    -- after any earlier recount of the same job has committed. A whole-file
    -- recount (lang NULL) takes the file lock exclusive; a job recount takes
    -- it shared plus an exclusive lock on its (file, language), so recounts
    -- of different languages of one file do not wait for each other.
    PERFORM CASE WHEN whole
                 THEN pg_advisory_xact_lock(1246057300, hashtext(f::text))
                 ELSE pg_advisory_xact_lock_shared(1246057300, hashtext(f::text)) END
    FROM (SELECT k.f, bool_or(k.lang IS NULL) AS whole
          FROM unnest(p_files, p_langs) AS k(f, lang)
          GROUP BY k.f ORDER BY k.f) files;
    PERFORM pg_advisory_xact_lock(1246057301, hashtext(k.f::text || '|' || k.lang))
    FROM (SELECT DISTINCT k.f, k.lang
          FROM unnest(p_files, p_langs) AS k(f, lang)
          WHERE k.lang IS NOT NULL
          ORDER BY k.f, k.lang) k;

    IF p_reset_activity THEN
        WITH k AS (
            SELECT DISTINCT k.file_id, k.lang
            FROM unnest(p_files, p_langs) AS k(file_id, lang)
        ), live AS (
            SELECT s.file_id, t.target_language, max(t.updated_at) AS last_activity_at
            FROM k
            JOIN segments s ON s.file_id = k.file_id
            JOIN translations t ON t.segment_id = s.id AND (k.lang IS NULL OR t.target_language = k.lang)
            GROUP BY 1, 2
        ), newer AS (
            SELECT st.ctid
            FROM job_translation_stats st
            JOIN k ON st.file_id = k.file_id AND (k.lang IS NULL OR st.target_language = k.lang)
            LEFT JOIN live ON live.file_id = st.file_id AND live.target_language = st.target_language
            WHERE st.last_activity_at > COALESCE(live.last_activity_at, '-infinity')
            FOR UPDATE OF st SKIP LOCKED
        )
        UPDATE job_translation_stats st
        SET last_activity_at = NULL
        WHERE st.ctid IN (SELECT ctid FROM newer);
    END IF;

    WITH k AS (
        SELECT DISTINCT k.file_id, k.lang
        FROM unnest(p_files, p_langs) AS k(file_id, lang)
    ), live AS (
        SELECT s.file_id, t.target_language, t.status,
               translation_text_state(t.active_text) AS text_state,
               t.step_edited, t.edited_by IS NOT NULL AS edited,
               (t.predict_outcome IS NOT NULL AND cur.start_predict_outcome IS NULL) AS predict_this_round,
               t.locked,
               count(*) AS segments, sum(s.word_count) AS words, max(t.updated_at) AS last_activity_at
        FROM k
        JOIN segments s ON s.file_id = k.file_id
        JOIN translations t ON t.segment_id = s.id AND (k.lang IS NULL OR t.target_language = k.lang)
        LEFT JOIN jobs j ON j.file_id = s.file_id AND j.target_language = t.target_language
        LEFT JOIN job_step_assignments jsa ON jsa.id = j.current_step_id
        LEFT JOIN translation_step_statuses cur
          ON cur.translation_id = t.id AND cur.job_step_assignment_id = jsa.id AND cur.round = jsa.round
        GROUP BY 1, 2, 3, 4, 5, 6, 7, 8
    ), have AS (
        SELECT st.file_id, st.target_language, st.status, st.text_state, st.step_edited, st.edited,
               st.predict_this_round, st.locked,
               sum(st.segments) AS segments, sum(st.words) AS words, max(st.last_activity_at) AS last_activity_at
        FROM k
        JOIN job_translation_stats st
          ON st.file_id = k.file_id AND (k.lang IS NULL OR st.target_language = k.lang)
        GROUP BY 1, 2, 3, 4, 5, 6, 7, 8
    ), diff AS (
        SELECT COALESCE(l.file_id, h.file_id) AS file_id,
               COALESCE(l.target_language, h.target_language) AS target_language,
               COALESCE(l.status, h.status) AS status,
               COALESCE(l.text_state, h.text_state) AS text_state,
               COALESCE(l.step_edited, h.step_edited) AS step_edited,
               COALESCE(l.edited, h.edited) AS edited,
               COALESCE(l.predict_this_round, h.predict_this_round) AS predict_this_round,
               COALESCE(l.locked, h.locked) AS locked,
               COALESCE(l.segments, 0) - COALESCE(h.segments, 0) AS segments,
               COALESCE(l.words, 0) - COALESCE(h.words, 0) AS words,
               CASE WHEN h.last_activity_at IS NULL OR l.last_activity_at > h.last_activity_at
                    THEN l.last_activity_at END AS last_activity_at
        FROM live l
        FULL JOIN have h
          ON  h.file_id = l.file_id AND h.target_language = l.target_language
          AND h.status = l.status AND h.text_state = l.text_state
          AND h.step_edited = l.step_edited AND h.edited = l.edited
          AND h.predict_this_round = l.predict_this_round AND h.locked = l.locked
    )
    INSERT INTO job_translation_stats (file_id, target_language, status, text_state, step_edited, edited,
                                       predict_this_round, locked, segments, words, last_activity_at)
    SELECT d.file_id, d.target_language, d.status, d.text_state, d.step_edited, d.edited,
           d.predict_this_round, d.locked, d.segments, d.words, d.last_activity_at
    FROM diff d
    WHERE (d.segments <> 0 OR d.words <> 0 OR d.last_activity_at IS NOT NULL)
      AND EXISTS (SELECT 1 FROM files f WHERE f.id = d.file_id);
END
$$;

CREATE PROCEDURE public.job_translation_stats_correct_all(IN p_max_files integer DEFAULT 100, IN p_max_segments bigint DEFAULT 50000)
    LANGUAGE plpgsql
    AS $$
DECLARE
    last_id bigint := 0;
    ids bigint[];
    first_weight bigint;
    lang text;
BEGIN
    LOOP
        SELECT array_agg(id ORDER BY id), (array_agg(weight ORDER BY id))[1] INTO ids, first_weight
        FROM (
            SELECT id, weight, sum(weight) OVER (ORDER BY id) AS running,
                   row_number() OVER (ORDER BY id) AS n
            FROM (
                SELECT f.id, f.segment_count::bigint
                       * GREATEST(1, (SELECT count(*) FROM jobs j WHERE j.file_id = f.id)) AS weight
                FROM files f WHERE f.id > last_id ORDER BY f.id LIMIT p_max_files
            ) f
        ) b
        -- A batch ends before the file that would take it past the limit,
        -- so a heavy file always starts a batch of its own.
        WHERE n = 1 OR running <= p_max_segments;
        EXIT WHEN ids IS NULL;
        IF cardinality(ids) = 1 AND first_weight > p_max_segments THEN
            -- Every language the file has translations or counts in.
            FOR lang IN
                SELECT t.target_language FROM segments s JOIN translations t ON t.segment_id = s.id
                WHERE s.file_id = ids[1]
                UNION
                SELECT st.target_language FROM job_translation_stats st WHERE st.file_id = ids[1]
                ORDER BY 1
            LOOP
                PERFORM job_translation_stats_correct(ids, ARRAY[lang]);
                PERFORM job_translation_stats_compact(ids, ARRAY[lang]);
                COMMIT;
            END LOOP;
        ELSE
            PERFORM job_translation_stats_correct(ids, array_fill(NULL::text, ARRAY[cardinality(ids)]));
            PERFORM job_translation_stats_compact(ids, array_fill(NULL::text, ARRAY[cardinality(ids)]));
            COMMIT;
        END IF;
        last_id := ids[cardinality(ids)];
    END LOOP;
END
$$;

CREATE FUNCTION public.job_translation_stats_on_pending() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    PERFORM job_translation_stats_correct(ARRAY[NEW.file_id], ARRAY[NEW.target_language], true, false);
    PERFORM job_translation_stats_compact(ARRAY[NEW.file_id], ARRAY[NEW.target_language]);
    DELETE FROM job_translation_stats_pending
    WHERE file_id = NEW.file_id AND target_language = NEW.target_language;
    RETURN NULL;
END
$$;

CREATE FUNCTION public.job_translation_stats_on_segments() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    files bigint[];
    langs text[];
BEGIN
    IF TG_OP = 'DELETE' THEN
        -- A deleted project's files are left out: nothing reads their counts,
        -- and its purge deletes them with the files instead of recounting a
        -- file after every batch of its segments.
        SELECT array_agg(o.file_id), array_agg(o.lang) INTO files, langs
        FROM (SELECT DISTINCT file_id, target_language AS lang FROM old_rows) o
        WHERE NOT EXISTS (
            SELECT 1 FROM files f JOIN projects p ON p.id = f.project_id
            WHERE f.id = o.file_id AND p.deleted_at IS NOT NULL
        );
    ELSE
        SELECT array_agg(c.file_id), array_agg(c.lang) INTO files, langs FROM (
            SELECT DISTINCT file_id, lang FROM (
                SELECT n.file_id, n.target_language AS lang
                FROM new_rows n JOIN old_rows o ON o.id = n.id
                WHERE (n.word_count, n.file_id, n.target_language)
                      IS DISTINCT FROM (o.word_count, o.file_id, o.target_language)
                UNION ALL
                SELECT o.file_id, o.target_language
                FROM new_rows n JOIN old_rows o ON o.id = n.id
                WHERE (n.file_id, n.target_language) IS DISTINCT FROM (o.file_id, o.target_language)
            ) changed
        ) c;
    END IF;
    IF files IS NOT NULL THEN
        PERFORM job_translation_stats_correct(files, langs, false, true);
        PERFORM job_translation_stats_compact(files, langs);
    END IF;
    RETURN NULL;
END
$$;

CREATE FUNCTION public.job_translation_stats_on_step_change() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF TG_TABLE_NAME = 'jobs' THEN
        IF TG_OP = 'INSERT' THEN
            INSERT INTO job_translation_stats_pending (file_id, target_language)
            SELECT DISTINCT file_id, target_language FROM new_rows WHERE current_step_id IS NOT NULL
            ORDER BY 1, 2
            ON CONFLICT DO NOTHING;
        ELSIF TG_OP = 'DELETE' THEN
            INSERT INTO job_translation_stats_pending (file_id, target_language)
            SELECT DISTINCT file_id, target_language FROM old_rows WHERE current_step_id IS NOT NULL
            ORDER BY 1, 2
            ON CONFLICT DO NOTHING;
        ELSE
            INSERT INTO job_translation_stats_pending (file_id, target_language)
            SELECT DISTINCT n.file_id, n.target_language
            FROM new_rows n JOIN old_rows o ON o.id = n.id
            WHERE n.current_step_id IS DISTINCT FROM o.current_step_id
            ORDER BY 1, 2
            ON CONFLICT DO NOTHING;
        END IF;
    ELSIF TG_TABLE_NAME = 'job_step_assignments' THEN
        INSERT INTO job_translation_stats_pending (file_id, target_language)
        SELECT DISTINCT j.file_id, j.target_language
        FROM new_rows n
        JOIN old_rows o ON o.id = n.id
        JOIN jobs j ON j.current_step_id = n.id
        WHERE n.round IS DISTINCT FROM o.round
        ORDER BY 1, 2
        ON CONFLICT DO NOTHING;
    ELSIF TG_OP = 'INSERT' THEN -- translation_step_statuses: only a job's current round matters.
        INSERT INTO job_translation_stats_pending (file_id, target_language)
        SELECT DISTINCT j.file_id, j.target_language
        FROM (SELECT DISTINCT job_step_assignment_id, round FROM new_rows) r
        JOIN job_step_assignments jsa ON jsa.id = r.job_step_assignment_id AND jsa.round = r.round
        JOIN jobs j ON j.current_step_id = jsa.id
        ORDER BY 1, 2
        ON CONFLICT DO NOTHING;
    ELSIF TG_OP = 'DELETE' THEN
        INSERT INTO job_translation_stats_pending (file_id, target_language)
        SELECT DISTINCT j.file_id, j.target_language
        FROM (SELECT DISTINCT job_step_assignment_id, round FROM old_rows) r
        JOIN job_step_assignments jsa ON jsa.id = r.job_step_assignment_id AND jsa.round = r.round
        JOIN jobs j ON j.current_step_id = jsa.id
        ORDER BY 1, 2
        ON CONFLICT DO NOTHING;
    ELSE
        INSERT INTO job_translation_stats_pending (file_id, target_language)
        SELECT DISTINCT j.file_id, j.target_language
        FROM (SELECT DISTINCT n.job_step_assignment_id, n.round
              FROM new_rows n JOIN old_rows o ON o.id = n.id
              WHERE n.start_predict_outcome IS DISTINCT FROM o.start_predict_outcome) r
        JOIN job_step_assignments jsa ON jsa.id = r.job_step_assignment_id AND jsa.round = r.round
        JOIN jobs j ON j.current_step_id = jsa.id
        ORDER BY 1, 2
        ON CONFLICT DO NOTHING;
    END IF;
    RETURN NULL;
END
$$;

CREATE FUNCTION public.job_translation_stats_on_translations() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    files bigint[];
    langs text[];
BEGIN
    IF TG_OP = 'INSERT' THEN
        WITH v AS (
            SELECT id, segment_id, target_language, status, translation_text_state(active_text) AS text_state,
                   step_edited, edited_by IS NOT NULL AS edited, predict_outcome IS NOT NULL AS has_predict,
                   locked, updated_at, 1 AS sign
            FROM new_rows
        ),
    facts AS (
        SELECT s.file_id, v.target_language, v.status, v.text_state, v.step_edited, v.edited,
               (v.has_predict AND cur.start_predict_outcome IS NULL) AS predict_this_round,
               v.locked, v.sign, s.word_count, v.updated_at
        FROM v
        JOIN segments s ON s.id = v.segment_id
        LEFT JOIN jobs j ON j.file_id = s.file_id AND j.target_language = v.target_language
        LEFT JOIN job_step_assignments jsa ON jsa.id = j.current_step_id
        LEFT JOIN translation_step_statuses cur
          ON cur.translation_id = v.id AND cur.job_step_assignment_id = jsa.id AND cur.round = jsa.round
    ), delta AS (
        SELECT file_id, target_language, status, text_state, step_edited, edited, predict_this_round, locked,
               sum(sign) AS segments, sum(sign * word_count) AS words,
               max(updated_at) FILTER (WHERE sign > 0) AS last_activity_at
        FROM facts
        GROUP BY 1, 2, 3, 4, 5, 6, 7, 8
    ), ins AS (
        INSERT INTO job_translation_stats (file_id, target_language, status, text_state, step_edited, edited,
                                           predict_this_round, locked, segments, words, last_activity_at)
        SELECT file_id, target_language, status, text_state, step_edited, edited, predict_this_round, locked,
               segments, words, last_activity_at
        FROM delta
        WHERE segments <> 0 OR words <> 0 OR last_activity_at IS NOT NULL
        RETURNING file_id, target_language
    )
    SELECT array_agg(file_id), array_agg(target_language) INTO files, langs
    FROM (SELECT DISTINCT file_id, target_language FROM ins) k;
        IF files IS NOT NULL THEN
            PERFORM job_translation_stats_compact(files, langs);
        END IF;
    ELSIF TG_OP = 'UPDATE' THEN
        WITH v AS (
            SELECT id, segment_id, target_language, status, text_state, step_edited, edited, has_predict,
                   locked, updated_at, sum(sign) AS sign
            FROM (
                SELECT 1 AS sign, id, segment_id, target_language, status, translation_text_state(active_text) AS text_state,
                       step_edited, edited_by IS NOT NULL AS edited, predict_outcome IS NOT NULL AS has_predict,
                       locked, updated_at
                FROM new_rows
                UNION ALL
                SELECT -1, id, segment_id, target_language, status, translation_text_state(active_text),
                       step_edited, edited_by IS NOT NULL, predict_outcome IS NOT NULL, locked, updated_at
                FROM old_rows
            ) versions
            GROUP BY id, segment_id, target_language, status, text_state, step_edited, edited, has_predict, locked, updated_at
            HAVING sum(sign) <> 0
        ),
    facts AS (
        SELECT s.file_id, v.target_language, v.status, v.text_state, v.step_edited, v.edited,
               (v.has_predict AND cur.start_predict_outcome IS NULL) AS predict_this_round,
               v.locked, v.sign, s.word_count, v.updated_at
        FROM v
        JOIN segments s ON s.id = v.segment_id
        LEFT JOIN jobs j ON j.file_id = s.file_id AND j.target_language = v.target_language
        LEFT JOIN job_step_assignments jsa ON jsa.id = j.current_step_id
        LEFT JOIN translation_step_statuses cur
          ON cur.translation_id = v.id AND cur.job_step_assignment_id = jsa.id AND cur.round = jsa.round
    ), delta AS (
        SELECT file_id, target_language, status, text_state, step_edited, edited, predict_this_round, locked,
               sum(sign) AS segments, sum(sign * word_count) AS words,
               max(updated_at) FILTER (WHERE sign > 0) AS last_activity_at
        FROM facts
        GROUP BY 1, 2, 3, 4, 5, 6, 7, 8
    ), ins AS (
        INSERT INTO job_translation_stats (file_id, target_language, status, text_state, step_edited, edited,
                                           predict_this_round, locked, segments, words, last_activity_at)
        SELECT file_id, target_language, status, text_state, step_edited, edited, predict_this_round, locked,
               segments, words, last_activity_at
        FROM delta
        WHERE segments <> 0 OR words <> 0 OR last_activity_at IS NOT NULL
        RETURNING file_id, target_language
    )
    SELECT array_agg(file_id), array_agg(target_language) INTO files, langs
    FROM (SELECT DISTINCT file_id, target_language FROM ins) k;
        IF files IS NOT NULL THEN
            PERFORM job_translation_stats_compact(files, langs);
        END IF;
        -- An update that moved updated_at back can lower the job's activity.
        SELECT array_agg(file_id), array_agg(target_language) INTO files, langs
        FROM (
            SELECT DISTINCT s.file_id, b.target_language
            FROM (
                SELECT max(segment_id) AS segment_id, max(target_language) AS target_language
                FROM (SELECT 1 AS sign, id, segment_id, target_language, updated_at FROM new_rows
                      UNION ALL
                      SELECT -1, id, segment_id, target_language, updated_at FROM old_rows) v
                GROUP BY id
                HAVING max(updated_at) FILTER (WHERE sign > 0) < max(updated_at) FILTER (WHERE sign < 0)
            ) b
            JOIN segments s ON s.id = b.segment_id
        ) k;
        IF files IS NOT NULL THEN
            PERFORM job_translation_stats_correct(files, langs, false, true);
        END IF;
    ELSE
        SELECT array_agg(file_id), array_agg(target_language) INTO files, langs
        FROM (SELECT DISTINCT s.file_id, o.target_language
              FROM old_rows o JOIN segments s ON s.id = o.segment_id) k;
        IF files IS NOT NULL THEN
            PERFORM job_translation_stats_correct(files, langs, false, true);
            PERFORM job_translation_stats_compact(files, langs);
        END IF;
    END IF;
    RETURN NULL;
END
$$;

CREATE FUNCTION public.jsa_end_vendor_handin() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    NEW.vendor_ready_at := NULL;
    NEW.vendor_ready_by := NULL;
    NEW.vendor_ready_note := NULL;
    RETURN NEW;
END
$$;

CREATE FUNCTION public.jsa_end_vendor_return() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    NEW.vendor_returned_at := NULL;
    NEW.vendor_returned_from := NULL;
    NEW.vendor_return_reason := NULL;
    NEW.vendor_return_note := NULL;
    RETURN NEW;
END
$$;

CREATE FUNCTION public.jsa_fit_vendor_deadline() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF NEW.vendor_tenant_id IS NULL
       OR (TG_OP = 'UPDATE' AND NEW.vendor_tenant_id IS DISTINCT FROM OLD.vendor_tenant_id) THEN
        NEW.vendor_deadline := NULL;
    ELSIF NEW.deadline IS NOT NULL AND NEW.vendor_deadline > NEW.deadline THEN
        NEW.vendor_deadline := NEW.deadline;
    END IF;
    RETURN NEW;
END
$$;

CREATE FUNCTION public.jsa_vendor_answer() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF TG_OP = 'INSERT' OR NEW.vendor_tenant_id IS DISTINCT FROM OLD.vendor_tenant_id THEN
        IF NEW.vendor_tenant_id IS NOT NULL THEN
            -- A task that already has one of the vendor's people was accepted.
            NEW.vendor_answer := CASE WHEN NEW.assigned_to IS NULL THEN 'waiting' ELSE 'accepted' END;
            NEW.vendor_sent_at := now();
            NEW.vendor_proposed_deadline := NULL;
            NEW.vendor_declined_by := NULL;
            NEW.vendor_decline_reason := NULL;
        ELSIF NEW.vendor_answer IS DISTINCT FROM 'declined' THEN
            NEW.vendor_answer := NULL;
            NEW.vendor_sent_at := NULL;
            NEW.vendor_sent_by := NULL;
            NEW.vendor_proposed_deadline := NULL;
            NEW.vendor_declined_by := NULL;
            NEW.vendor_decline_reason := NULL;
        END IF;
        RETURN NEW;
    END IF;
    IF OLD.vendor_answer = 'declined' AND NEW.vendor_answer = 'declined'
       AND (NEW.assigned_to IS DISTINCT FROM OLD.assigned_to OR NEW.status = 'completed') THEN
        NEW.vendor_answer := NULL;
        NEW.vendor_sent_at := NULL;
        NEW.vendor_sent_by := NULL;
        NEW.vendor_declined_by := NULL;
        NEW.vendor_decline_reason := NULL;
    ELSIF OLD.vendor_answer = 'proposed' AND NEW.vendor_answer = 'proposed'
          AND NEW.deadline IS DISTINCT FROM OLD.deadline THEN
        NEW.vendor_answer := 'waiting';
        NEW.vendor_proposed_deadline := NULL;
    ELSIF OLD.vendor_answer = 'waiting' AND NEW.vendor_answer = 'waiting'
          AND OLD.assigned_to IS NULL AND NEW.assigned_to IS NOT NULL THEN
        NEW.vendor_answer := 'accepted';
    END IF;
    RETURN NEW;
END
$$;

CREATE FUNCTION public.mark_first_run_setup_done() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    INSERT INTO first_run_setup_done (id) VALUES (true) ON CONFLICT (id) DO NOTHING;
    RETURN NEW;
END;
$$;

CREATE FUNCTION public.merge_stage_timings(a jsonb, b jsonb) RETURNS jsonb
    LANGUAGE sql IMMUTABLE
    AS $$
    SELECT coalesce(jsonb_object_agg(k, jsonb_strip_nulls(jsonb_build_object(
        'n',        coalesce((a -> k ->> 'n')::bigint, 0) + coalesce((b -> k ->> 'n')::bigint, 0),
        'self_ms',  coalesce((a -> k ->> 'self_ms')::bigint, 0) + coalesce((b -> k ->> 'self_ms')::bigint, 0),
        'total_ms', coalesce((a -> k ->> 'total_ms')::bigint, 0) + coalesce((b -> k ->> 'total_ms')::bigint, 0),
        -- Slowest single occurrence, measured inclusively: "how long did the
        -- worst one of these take end to end".
        'max_ms',   greatest(coalesce((a -> k ->> 'max_ms')::bigint, 0),
                             coalesce((b -> k ->> 'max_ms')::bigint, 0)),
        -- nullif + strip_nulls keeps the common zero-error case out of the blob
        'err',      nullif(coalesce((a -> k ->> 'err')::bigint, 0) + coalesce((b -> k ->> 'err')::bigint, 0), 0),
        'meta',     coalesce(b -> k -> 'meta', a -> k -> 'meta')
    ))), '{}'::jsonb)
    FROM (
        SELECT jsonb_object_keys(a) AS k
        UNION
        SELECT jsonb_object_keys(b) AS k
    ) keys;
$$;

CREATE FUNCTION public.mirror_test_membership() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    -- Waits while a test organization is being made (EnsureTestOrg locks
    -- the organization's row FOR UPDATE), so the copy of the people and this
    -- change never miss each other. KEY SHARE: a plain update of the row
    -- does not wait.
    PERFORM 1 FROM tenants WHERE id = COALESCE(NEW.tenant_id, OLD.tenant_id) FOR KEY SHARE;
    IF TG_OP = 'DELETE' THEN
        DELETE FROM memberships m USING tenants t
        WHERE t.test_of = OLD.tenant_id AND m.tenant_id = t.id AND m.user_id = OLD.user_id;
        RETURN OLD;
    END IF;
    INSERT INTO memberships (user_id, tenant_id, role, extra_roles, portal_human, disabled_at, disabled_reason, joined_via)
    SELECT NEW.user_id, t.id, NEW.role, NEW.extra_roles, NEW.portal_human, NEW.disabled_at, NEW.disabled_reason, NEW.joined_via
    FROM tenants t WHERE t.test_of = NEW.tenant_id
    ON CONFLICT (user_id, tenant_id) DO UPDATE
    SET role = EXCLUDED.role, extra_roles = EXCLUDED.extra_roles, portal_human = EXCLUDED.portal_human,
        disabled_at = EXCLUDED.disabled_at, disabled_reason = EXCLUDED.disabled_reason;
    RETURN NEW;
END;
$$;

CREATE FUNCTION public.project_last_clear_step_order(p_project_id bigint) RETURNS integer
    LANGUAGE sql STABLE PARALLEL SAFE
    AS $$
    SELECT COALESCE(MIN(ws.step_order) FILTER (WHERE ws.step_type IN ('human', 'hybrid')), 0)::int
    FROM projects p
    JOIN workflow_steps ws ON ws.settings_profile_id = p.settings_profile_id
    WHERE p.id = p_project_id
$$;

CREATE FUNCTION public.qa_in_scope(p_scope jsonb, p_locked boolean, p_origin text, p_match smallint, p_origin_edited boolean, p_status text, p_text text) RETURNS boolean
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    AS $$
    SELECT NOT (COALESCE((p_scope ->> 'exclude_locked')::boolean, false) AND p_locked)
       AND NOT COALESCE(p_scope -> 'exclude_origins' ? qa_scope_origin(p_origin, p_match, p_origin_edited), false)
       AND NOT COALESCE(p_scope -> 'exclude_statuses' ? qa_scope_status(p_status, p_text), false)
$$;

CREATE FUNCTION public.qa_scope_origin(p_origin text, p_match smallint, p_origin_edited boolean) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    AS $$
    SELECT CASE
        WHEN p_origin IS NULL OR p_origin_edited THEN 'human'
        WHEN p_origin = 'tm' AND p_match >= 101 THEN 'ice'
        WHEN p_origin = 'tm' AND p_match = 100 THEN 'exact_tm'
        WHEN p_origin = 'tm' THEN 'fuzzy_tm'
        WHEN p_origin IN ('mt', 'ape') THEN 'mt'
        ELSE 'file_import'
    END
$$;

CREATE FUNCTION public.qa_scope_status(p_status text, p_text text) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    AS $$
    SELECT CASE
        WHEN p_text IS NULL THEN 'untranslated'
        WHEN p_status IN ('approved', 'auto_approved') THEN 'confirmed'
        ELSE 'draft'
    END
$$;

CREATE FUNCTION public.queue_chat_upload_blob_purge() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    INSERT INTO chat_upload_blob_purges (storage_key)
    VALUES (OLD.storage_key)
    ON CONFLICT (storage_key) DO NOTHING;
    RETURN OLD;
END;
$$;

CREATE FUNCTION public.seed_tenant_system_labels() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    INSERT INTO label_definitions (tenant_id, name, system_key)
    VALUES (NEW.id, 'Customer', 'customer'),
           (NEW.id, 'Domain', 'domain')
    -- Idempotent against the partial unique index, so a restore or a replayed
    -- insert cannot fail on a tenant that already has them.
    ON CONFLICT DO NOTHING;
    RETURN NEW;
END;
$$;

CREATE FUNCTION public.segment_comment_has_live_reply(p_comment_id bigint) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
  SELECT EXISTS (
    SELECT 1 FROM segment_comments r
    WHERE r.parent_id = p_comment_id AND r.deleted_at IS NULL
  )
$$;

CREATE FUNCTION public.segment_comment_has_live_reply(p_comment_id bigint, p_viewer_vendor bigint) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
  SELECT EXISTS (
    SELECT 1 FROM segment_comments r
    WHERE r.parent_id = p_comment_id AND r.deleted_at IS NULL
      AND (NOT r.vendor_only OR r.vendor_tenant_id IS NOT DISTINCT FROM p_viewer_vendor)
  )
$$;

CREATE FUNCTION public.segment_comment_thread_visible(p_thread_vendor bigint, p_shared_at timestamp with time zone, p_viewer_vendor bigint) RETURNS boolean
    LANGUAGE sql IMMUTABLE
    AS $$
  SELECT p_thread_vendor IS NULL OR p_shared_at IS NOT NULL
      OR p_thread_vendor IS NOT DISTINCT FROM p_viewer_vendor
$$;

CREATE FUNCTION public.segment_comment_visible(p_thread_vendor bigint, p_shared_at timestamp with time zone, p_comment_vendor bigint, p_vendor_only boolean, p_viewer_vendor bigint) RETURNS boolean
    LANGUAGE sql IMMUTABLE
    AS $$
  SELECT segment_comment_thread_visible(p_thread_vendor, p_shared_at, p_viewer_vendor)
     AND (NOT p_vendor_only OR p_comment_vendor IS NOT DISTINCT FROM p_viewer_vendor)
$$;

CREATE FUNCTION public.segments_clear_xlsx_mapping() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM files WHERE id = NEW.file_id AND format = 'xlsx') THEN
        NEW.context := '';
    END IF;
    RETURN NEW;
END $$;

CREATE FUNCTION public.settings_profile_live(profile_id bigint) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    SELECT NOT EXISTS (
        SELECT 1 FROM projects
        WHERE settings_profile_id = profile_id AND deleted_at IS NOT NULL
          AND (purge_after IS NULL OR purge_after <= now())
    )
$$;

CREATE FUNCTION public.sign_in_requirements(p_tenant_id bigint, p_user_id bigint) RETURNS text[]
    LANGUAGE sql STABLE
    AS $$
    SELECT COALESCE(array_agg(DISTINCT r.requirement ORDER BY r.requirement), '{}')
    FROM tenants t
    JOIN memberships m ON m.tenant_id = t.id AND m.user_id = p_user_id
    JOIN sign_in_rules r ON r.deleted_at IS NULL
        AND r.tenant_id = COALESCE(t.client_tenant_id, t.test_of, t.id)
        AND (r.scope = 'org'
             OR (t.client_tenant_id IS NULL AND r.scope = 'team' AND m.role <> 'requester')
             OR (t.client_tenant_id IS NULL AND r.scope = 'customers' AND m.role = 'requester')
             OR (r.scope = 'vendor' AND r.vendor_tenant_id = t.id))
    WHERE t.id = p_tenant_id
$$;

CREATE FUNCTION public.step_scope_default(p_step_type text, p_first boolean) RETURNS jsonb
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    AS $$
    SELECT CASE WHEN p_step_type IN ('ai', 'hybrid')
                THEN '{"exclude_types": ["human"]}'::jsonb ELSE '{}'::jsonb END
        || CASE WHEN p_first THEN '{"approve_types": ["exact_tm", "ice"]}'::jsonb ELSE '{}'::jsonb END
$$;

CREATE FUNCTION public.step_scope_fill() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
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

CREATE FUNCTION public.step_scope_type(p_origin text, p_match smallint, p_origin_edited boolean, p_edited_by bigint, p_text text, p_match_from_file boolean) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    AS $$
    SELECT CASE
        WHEN p_text IS NULL THEN 'untranslated'
        WHEN p_edited_by IS NOT NULL THEN 'human'
        WHEN p_match_from_file AND NOT p_origin_edited THEN 'file_import'
        ELSE qa_scope_origin(p_origin, p_match, p_origin_edited)
    END
$$;

CREATE FUNCTION public.task_held_by(task_id bigint, task_assignee bigint, user_id bigint) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    SELECT task_assignee = user_id
        OR EXISTS (SELECT 1 FROM job_step_parts p
                   WHERE p.job_step_assignment_id = task_id AND p.assigned_to = user_id)
        OR EXISTS (SELECT 1 FROM task_view_members m
                   JOIN task_view_tasks vt ON vt.task_view_id = m.task_view_id
                   WHERE m.job_step_assignment_id = task_id AND vt.assigned_to = user_id)
$$;

CREATE FUNCTION public.task_is_shared(p_task_id bigint) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    SELECT EXISTS (SELECT 1 FROM job_step_parts sp WHERE sp.job_step_assignment_id = p_task_id)
        OR EXISTS (SELECT 1 FROM task_view_members m WHERE m.job_step_assignment_id = p_task_id)
$$;

CREATE FUNCTION public.task_view_match(p_task_ids bigint[], p_kinds text[], p_mins integer[], p_maxs integer[]) RETURNS TABLE(member_task_id bigint, seg_position integer, filter_index integer, segments integer, words integer)
    LANGUAGE sql STABLE
    AS $$
    WITH pool AS (
        SELECT jsa.id AS task_id, s.position AS pos, s.source_text, t.tm_match_percent, s.word_count
        FROM job_step_assignments jsa
        JOIN jobs j ON j.id = jsa.job_id
        JOIN segments s ON s.file_id = j.file_id
        JOIN translations t ON t.segment_id = s.id AND t.target_language = j.target_language
        WHERE jsa.id = ANY(p_task_ids)
    ),
    repeated AS (
        SELECT pool.source_text FROM pool WHERE pool.source_text <> ''
        GROUP BY pool.source_text HAVING count(*) > 1
    ),
    filters AS (
        SELECT (f.ord - 1)::int AS idx, f.kind, f.min_match, f.max_match
        FROM unnest(p_kinds, p_mins, p_maxs) WITH ORDINALITY AS f(kind, min_match, max_match, ord)
    ),
    hits AS (
        SELECT pool.task_id, pool.pos, min(filters.idx) AS idx
        FROM pool
        JOIN filters ON (filters.kind = 'repetitions' AND pool.source_text IN (SELECT r.source_text FROM repeated r))
                     OR (filters.kind = 'tm_match' AND pool.tm_match_percent BETWEEN filters.min_match AND filters.max_match)
        GROUP BY pool.task_id, pool.pos
    )
    SELECT pool.task_id, pool.pos, COALESCE(hits.idx, -1), count(*)::int, COALESCE(sum(pool.word_count), 0)::int
    FROM pool
    LEFT JOIN hits ON hits.task_id = pool.task_id AND hits.pos = pool.pos
    GROUP BY pool.task_id, pool.pos, hits.idx
$$;

CREATE FUNCTION public.task_view_progress_on_translations() RETURNS trigger
    LANGUAGE plpgsql
    AS $_$
DECLARE changed text;
BEGIN
    changed := CASE TG_OP
        WHEN 'INSERT' THEN
            'SELECT segment_id, target_language, 1 AS delta FROM new_rows WHERE status <> ''needs_review'''
        WHEN 'DELETE' THEN
            'SELECT segment_id, target_language, -1 AS delta FROM old_rows WHERE status <> ''needs_review'''
        ELSE
            'SELECT n.segment_id, n.target_language,
                    (n.status <> ''needs_review'')::int - (o.status <> ''needs_review'')::int AS delta
             FROM new_rows n JOIN old_rows o ON o.id = n.id
             WHERE (n.status <> ''needs_review'') <> (o.status <> ''needs_review'')'
    END;
    EXECUTE format($q$
        WITH d AS MATERIALIZED (
            SELECT s.file_id, s.position, c.target_language, c.delta
            FROM (%s) c JOIN segments s ON s.id = c.segment_id
        ), joined AS MATERIALIZED (
            SELECT m.job_step_assignment_id AS task_id, j.file_id, j.target_language
            FROM (SELECT DISTINCT d.file_id, d.target_language FROM d) f
            JOIN jobs j ON j.file_id = f.file_id AND j.target_language = f.target_language
            JOIN job_step_assignments jsa ON jsa.job_id = j.id
            JOIN task_view_members m ON m.job_step_assignment_id = jsa.id
            JOIN task_views tv ON tv.id = m.task_view_id AND tv.state = 'ready'
        )
        INSERT INTO task_view_progress (job_step_assignment_id, task_view_task_id, confirmed)
        SELECT x.task_id, x.view_task_id, SUM(x.delta)::int
        FROM (
            SELECT jt.task_id, task_view_task_of(jt.task_id, d.position) AS view_task_id, d.delta
            FROM joined jt JOIN d ON d.file_id = jt.file_id AND d.target_language = jt.target_language
        ) x
        WHERE x.view_task_id IS NOT NULL
        GROUP BY 1, 2
        ON CONFLICT (job_step_assignment_id, task_view_task_id)
        DO UPDATE SET confirmed = task_view_progress.confirmed + EXCLUDED.confirmed
    $q$, changed);
    RETURN NULL;
END $_$;

CREATE FUNCTION public.task_view_task_of(p_task_id bigint, p_position integer) RETURNS bigint
    LANGUAGE sql STABLE
    AS $$
    SELECT COALESCE(
        (SELECT r.task_view_task_id FROM task_view_rows r
         WHERE r.job_step_assignment_id = p_task_id AND r.position = p_position),
        (SELECT vt.id FROM task_view_members m
         JOIN task_view_tasks vt ON vt.task_view_id = m.task_view_id AND vt.kind = 'rest'
         WHERE m.job_step_assignment_id = p_task_id))
$$;

CREATE FUNCTION public.tenant_being_deleted(org_id bigint) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    SELECT EXISTS (
        SELECT 1 FROM tenants t
        WHERE t.id = org_id AND (t.status = 'deleting' OR EXISTS (
            SELECT 1 FROM tenants p
            WHERE p.id IN (t.test_of, t.client_tenant_id) AND p.status = 'deleting'
        ))
    )
$$;

CREATE FUNCTION public.term_domain_match(concept_domain text, project_domain text) RETURNS boolean
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    AS $$
  SELECT project_domain <> '' AND concept_domain ILIKE '%' || project_domain || '%'
$$;

CREATE FUNCTION public.tm_index_outbox_on_delete() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    INSERT INTO tm_index_outbox (entry_id, tm_id, op)
    SELECT id, tm_id, 'delete' FROM tm_old ORDER BY id;
    IF FOUND THEN
        PERFORM pg_notify('tm_index_outbox', '');
    END IF;
    RETURN NULL;
END $$;

CREATE FUNCTION public.tm_index_outbox_on_insert() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    INSERT INTO tm_index_outbox (entry_id, tm_id, op)
    SELECT id, tm_id, 'upsert' FROM tm_new ORDER BY id;
    IF FOUND THEN
        PERFORM pg_notify('tm_index_outbox', '');
    END IF;
    RETURN NULL;
END $$;

CREATE FUNCTION public.tm_index_outbox_on_update() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    queued boolean := false;
BEGIN
    -- A row moved to another TM leaves its old routing first.
    INSERT INTO tm_index_outbox (entry_id, tm_id, op)
    SELECT o.id, o.tm_id, 'delete'
    FROM tm_old o JOIN tm_new n ON n.id = o.id
    WHERE o.tm_id <> n.tm_id
    ORDER BY o.id;
    queued := FOUND;
    INSERT INTO tm_index_outbox (entry_id, tm_id, op)
    SELECT n.id, n.tm_id, 'upsert'
    FROM tm_new n JOIN tm_old o ON o.id = n.id
    WHERE (n.source_text, n.target_text, n.source_language, n.target_language, n.tm_id, n.status)
          IS DISTINCT FROM (o.source_text, o.target_text, o.source_language, o.target_language, o.tm_id, o.status)
       OR (n.project_id IS DISTINCT FROM o.project_id AND 'pending' IN (n.status, o.status))
    ORDER BY n.id;
    IF queued OR FOUND THEN
        PERFORM pg_notify('tm_index_outbox', '');
    END IF;
    RETURN NULL;
END $$;

CREATE FUNCTION public.tm_scope_profile_id(sp_id bigint) RETURNS bigint
    LANGUAGE sql STABLE
    AS $$
    SELECT COALESCE(tp.settings_profile_id, sp.id)
    FROM settings_profiles sp
    LEFT JOIN tm_profiles tp ON tp.id = sp.tm_profile_id AND tp.deleted_at IS NULL
    WHERE sp.id = sp_id
$$;

CREATE FUNCTION public.tracker_outbox_membership() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        INSERT INTO tracker_outbox (kind, tenant_id, user_id) VALUES ('member_removed', OLD.tenant_id, OLD.user_id);
        RETURN OLD;
    END IF;
    INSERT INTO tracker_outbox (kind, tenant_id, user_id, role) VALUES ('member_role', NEW.tenant_id, NEW.user_id, NEW.role);
    RETURN NEW;
END;
$$;

CREATE FUNCTION public.tracker_outbox_membership_disabled() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF NEW.disabled_at IS NOT NULL THEN
        INSERT INTO tracker_outbox (kind, tenant_id, user_id) VALUES ('member_removed', NEW.tenant_id, NEW.user_id);
    ELSE
        INSERT INTO tracker_outbox (kind, tenant_id, user_id, role) VALUES ('member_role', NEW.tenant_id, NEW.user_id, NEW.role);
    END IF;
    RETURN NEW;
END;
$$;

CREATE FUNCTION public.tracker_outbox_tenant() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    INSERT INTO tracker_outbox (kind, tenant_id) VALUES ('org_deleted', OLD.id);
    RETURN OLD;
END;
$$;

CREATE FUNCTION public.translation_held_by_other(p_translation_id bigint, p_actor_id bigint) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    SELECT EXISTS (
        SELECT 1 FROM translation_holds h
        WHERE h.translation_id = p_translation_id
          AND h.expires_at > now()
          AND h.user_id IS DISTINCT FROM p_actor_id)
$$;

CREATE FUNCTION public.translation_history_set_tenant() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF NEW.tenant_id IS NULL THEN
        SELECT p.tenant_id INTO NEW.tenant_id
        FROM translations t
        JOIN segments s ON s.id = t.segment_id
        JOIN files f ON f.id = s.file_id
        JOIN projects p ON p.id = f.project_id
        WHERE t.id = NEW.translation_id;
    END IF;
    RETURN NEW;
END $$;

CREATE FUNCTION public.translation_history_set_vendor() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF NEW.vendor_tenant_id IS NULL AND NEW.created_by IS NOT NULL THEN
        SELECT jsa.vendor_tenant_id INTO NEW.vendor_tenant_id
        FROM job_step_assignments jsa
        JOIN memberships m ON m.tenant_id = jsa.vendor_tenant_id AND m.user_id = NEW.created_by
        WHERE jsa.id = NEW.job_step_assignment_id;
        IF NEW.vendor_tenant_id IS NULL AND NOT EXISTS (
            SELECT 1 FROM memberships cm WHERE cm.user_id = NEW.created_by AND cm.tenant_id = NEW.tenant_id
        ) THEN
            SELECT v.id INTO NEW.vendor_tenant_id
            FROM memberships m
            JOIN tenants v ON v.id = m.tenant_id AND v.kind = 'vendor'
            WHERE m.user_id = NEW.created_by AND v.client_tenant_id = NEW.tenant_id
            ORDER BY v.id
            LIMIT 1;
        END IF;
    END IF;
    RETURN NEW;
END $$;

CREATE FUNCTION public.translation_holds_notify() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        PERFORM pg_notify('translation_holds', NEW.job_id::text);
    ELSIF TG_OP = 'UPDATE' THEN
        IF OLD.user_id IS DISTINCT FROM NEW.user_id OR OLD.expires_at <= now() THEN
            PERFORM pg_notify('translation_holds', NEW.job_id::text);
        END IF;
    ELSIF OLD.expires_at > now() THEN
        PERFORM pg_notify('translation_holds', OLD.job_id::text);
    END IF;
    RETURN NULL;
END
$$;

CREATE FUNCTION public.translation_outside_part(p_translation_id bigint, p_actor_id bigint) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    SELECT p_actor_id IS NOT NULL AND EXISTS (
        SELECT 1
        FROM translations t
        JOIN segments s ON s.id = t.segment_id
        JOIN jobs j ON j.file_id = s.file_id AND j.target_language = t.target_language
        JOIN job_step_assignments jsa ON jsa.id = j.current_step_id AND jsa.status = 'in_progress'
        WHERE t.id = p_translation_id
          AND ((EXISTS (SELECT 1 FROM job_step_parts sp WHERE sp.job_step_assignment_id = jsa.id)
                AND NOT EXISTS (
                    SELECT 1 FROM job_step_parts own
                    WHERE own.job_step_assignment_id = jsa.id
                      AND own.assigned_to = p_actor_id AND own.status = 'open'
                      AND own.start_position <= s.position
                      AND NOT EXISTS (
                          SELECT 1 FROM job_step_parts nx
                          WHERE nx.job_step_assignment_id = jsa.id
                            AND nx.start_position > own.start_position
                            AND nx.start_position <= s.position)))
               OR (EXISTS (SELECT 1 FROM task_view_members m WHERE m.job_step_assignment_id = jsa.id)
                   AND NOT EXISTS (
                       SELECT 1 FROM task_view_tasks vt
                       JOIN task_views tv ON tv.id = vt.task_view_id AND tv.state = 'ready'
                       WHERE vt.id = task_view_task_of(jsa.id, s.position)
                         AND vt.assigned_to = p_actor_id AND vt.status = 'open'))))
$$;

CREATE FUNCTION public.translation_text_state(t text) RETURNS smallint
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    AS $$
    SELECT CASE WHEN t IS NULL THEN 0 WHEN t = '' THEN 1 ELSE 2 END::smallint
$$;

CREATE FUNCTION public.translations_language_row_check() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM new_rows n
        JOIN segments s ON s.id = n.segment_id
        WHERE s.target_language IS NOT NULL AND s.target_language <> n.target_language
    ) THEN
        RAISE EXCEPTION 'a language segment owns translations in its own language only'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NULL;
END
$$;

CREATE TABLE public.ai_connections (
    id bigint NOT NULL,
    vendor_id bigint NOT NULL,
    name text NOT NULL,
    base_url text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);

ALTER TABLE public.ai_connections ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.ai_connections_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.ai_deployments (
    id bigint NOT NULL,
    connection_id bigint NOT NULL,
    name text NOT NULL,
    base_model text NOT NULL,
    sort_order integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

ALTER TABLE public.ai_deployments ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.ai_deployments_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.ai_engine_rows (
    id bigint NOT NULL,
    engine_id bigint NOT NULL,
    source_lang text NOT NULL,
    target_langs text[] DEFAULT '{}'::text[] NOT NULL,
    system_prompt_id bigint,
    sort_order integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    token_id bigint,
    model text DEFAULT ''::text NOT NULL,
    settings jsonb DEFAULT '{}'::jsonb NOT NULL,
    provider text
);

ALTER TABLE public.ai_engine_rows ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.ai_engine_rows_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.ai_engines (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    name text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    purpose text DEFAULT 'qe_ape'::text NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT ai_engines_purpose_check CHECK ((purpose = ANY (ARRAY['mt'::text, 'qe_ape'::text])))
);

ALTER TABLE public.ai_engines ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.ai_engines_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.ai_prompt_language_additions (
    id bigint NOT NULL,
    prompt_id bigint NOT NULL,
    target_languages text[] DEFAULT '{}'::text[] NOT NULL,
    addition_text text NOT NULL,
    "position" integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ai_prompt_language_additions_needs_a_target CHECK ((cardinality(target_languages) > 0))
);

ALTER TABLE public.ai_prompt_language_additions ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.ai_prompt_language_additions_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.ai_prompts (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    name text NOT NULL,
    prompt_text text NOT NULL,
    out_status boolean DEFAULT false NOT NULL,
    out_text boolean DEFAULT false NOT NULL,
    out_note boolean DEFAULT false NOT NULL,
    out_comments boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    is_default boolean DEFAULT false NOT NULL,
    segment_context text[] DEFAULT '{}'::text[] NOT NULL,
    document_context text DEFAULT 'none'::text NOT NULL,
    neighbor_count integer DEFAULT 2 NOT NULL,
    tm_match_limit integer DEFAULT 1 NOT NULL,
    CONSTRAINT ai_prompts_document_context_check CHECK ((document_context = ANY (ARRAY['none'::text, 'neighbors'::text, 'file'::text]))),
    CONSTRAINT ai_prompts_neighbor_count_check CHECK (((neighbor_count >= 1) AND (neighbor_count <= 10))),
    CONSTRAINT ai_prompts_tm_match_limit_check CHECK (((tm_match_limit >= 1) AND (tm_match_limit <= 5)))
);

ALTER TABLE public.ai_prompts ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.ai_prompts_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.ai_vendors (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    provider text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);

ALTER TABLE public.ai_vendors ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.ai_providers_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.ai_router_rules (
    id bigint NOT NULL,
    router_id bigint NOT NULL,
    target_lang text NOT NULL,
    engine_id bigint NOT NULL,
    sort_order integer DEFAULT 0 NOT NULL
);

ALTER TABLE public.ai_router_rules ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.ai_router_rules_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.ai_routers (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    name text NOT NULL,
    default_engine_id bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone
);

ALTER TABLE public.ai_routers ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.ai_routers_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.ai_usage_events (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    ai_engine_id bigint,
    ai_engine_name text DEFAULT ''::text NOT NULL,
    purpose text NOT NULL,
    provider text NOT NULL,
    model text NOT NULL,
    project_id bigint,
    job_id bigint,
    input_tokens bigint DEFAULT 0 NOT NULL,
    output_tokens bigint DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    cache_read_tokens bigint DEFAULT 0 NOT NULL,
    cache_write_tokens bigint DEFAULT 0 NOT NULL
);

ALTER TABLE public.ai_usage_events ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.ai_usage_events_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.ai_vendor_tokens (
    id bigint NOT NULL,
    vendor_id bigint NOT NULL,
    name text NOT NULL,
    api_key_encrypted text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    key_last4 text DEFAULT ''::text NOT NULL,
    connection_id bigint NOT NULL,
    license_key_encrypted text,
    purpose text DEFAULT 'engine'::text NOT NULL,
    rejected_at timestamp with time zone,
    rejected_reason text DEFAULT ''::text NOT NULL,
    CONSTRAINT ai_vendor_tokens_purpose_check CHECK ((purpose = ANY (ARRAY['engine'::text, 'assistant'::text])))
);

ALTER TABLE public.ai_vendor_tokens ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.ai_vendor_tokens_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.analyses (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    project_id bigint NOT NULL,
    name text NOT NULL,
    status public.analysis_status DEFAULT 'pending'::public.analysis_status NOT NULL,
    error_message text,
    source_language text NOT NULL,
    job_ids bigint[] DEFAULT '{}'::bigint[] NOT NULL,
    created_by bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    completed_at timestamp with time zone,
    settings_snapshot jsonb DEFAULT '{}'::jsonb NOT NULL,
    is_auto boolean DEFAULT false NOT NULL,
    deleted_at timestamp with time zone,
    vendor_tenant_id bigint,
    analysis_bands jsonb,
    CONSTRAINT analyses_completed_has_timestamp CHECK (((status = ANY (ARRAY['completed'::public.analysis_status, 'failed'::public.analysis_status])) = (completed_at IS NOT NULL))),
    CONSTRAINT analyses_failed_has_message CHECK (((status <> 'failed'::public.analysis_status) OR ((error_message IS NOT NULL) AND (length(error_message) > 0)))),
    CONSTRAINT analyses_name_nonempty CHECK ((length(TRIM(BOTH FROM name)) > 0))
);

ALTER TABLE public.analyses ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.analyses_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.analysis_weights (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    band text NOT NULL,
    weight_pct integer NOT NULL
);

ALTER TABLE public.analysis_weights ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.analysis_weights_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.api_tokens (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    user_id bigint NOT NULL,
    name text NOT NULL,
    token_hash text NOT NULL,
    prefix text NOT NULL,
    capability text DEFAULT 'read'::text NOT NULL,
    last_used_at timestamp with time zone,
    expires_at timestamp with time zone NOT NULL,
    revoked_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT api_tokens_capability_check CHECK ((capability = ANY (ARRAY['read'::text, 'write'::text])))
);

ALTER TABLE public.api_tokens ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.api_tokens_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.app_store_access_history (
    id bigint NOT NULL,
    instance_id text NOT NULL,
    state text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    since timestamp with time zone,
    license_ends_at timestamp with time zone,
    access_ends_at timestamp with time zone,
    recorded_at timestamp with time zone DEFAULT now() NOT NULL
);

ALTER TABLE public.app_store_access_history ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.app_store_access_history_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.app_store_connection (
    id boolean DEFAULT true NOT NULL,
    instance_id text NOT NULL,
    secret_encrypted text NOT NULL,
    plan text NOT NULL,
    instance_key text NOT NULL,
    key_expires_at timestamp with time zone NOT NULL,
    company text NOT NULL,
    admin_email text NOT NULL,
    connected_by bigint,
    connected_at timestamp with time zone DEFAULT now() NOT NULL,
    last_report_at timestamp with time zone,
    last_error text,
    limits jsonb,
    shared boolean DEFAULT false NOT NULL,
    papers jsonb,
    CONSTRAINT app_store_connection_id_check CHECK (id)
);

CREATE TABLE public.app_store_usage_daily (
    day date NOT NULL,
    tenant_id bigint NOT NULL,
    words_repetitions bigint DEFAULT 0 NOT NULL,
    mt_words bigint DEFAULT 0 NOT NULL,
    ai_words bigint DEFAULT 0 NOT NULL,
    words_exact bigint DEFAULT 0 NOT NULL,
    words_fuzzy bigint DEFAULT 0 NOT NULL,
    words_no_match bigint DEFAULT 0 NOT NULL,
    new_human_words bigint DEFAULT 0 NOT NULL,
    processed_words bigint DEFAULT 0 NOT NULL,
    storage_bytes bigint DEFAULT 0 NOT NULL,
    test boolean DEFAULT false NOT NULL
);

CREATE TABLE public.assignee_domain_limits (
    tenant_id bigint NOT NULL,
    user_id bigint,
    vendor_tenant_id bigint,
    label_value_id bigint NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT assignee_domain_limits_one_owner CHECK (((user_id IS NULL) <> (vendor_tenant_id IS NULL)))
);

CREATE TABLE public.assignee_step_limits (
    tenant_id bigint NOT NULL,
    user_id bigint,
    vendor_tenant_id bigint,
    step_definition_id bigint NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT assignee_step_limits_one_owner CHECK (((user_id IS NULL) <> (vendor_tenant_id IS NULL)))
);

CREATE TABLE public.attach_batch_files (
    id bigint NOT NULL,
    batch_id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    "position" integer NOT NULL,
    upload_id uuid NOT NULL,
    filename text NOT NULL,
    size_bytes bigint DEFAULT 0 NOT NULL,
    xlsx_layout jsonb,
    status text DEFAULT 'queued'::text NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    file_id bigint,
    warnings text[] DEFAULT '{}'::text[] NOT NULL,
    error text DEFAULT ''::text NOT NULL,
    xml_limit jsonb,
    CONSTRAINT attach_batch_files_status_check CHECK ((status = ANY (ARRAY['queued'::text, 'running'::text, 'added'::text, 'failed'::text])))
);

ALTER TABLE public.attach_batch_files ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.attach_batch_files_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.attach_batches (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    project_id bigint NOT NULL,
    user_id bigint NOT NULL,
    role text NOT NULL,
    impersonated boolean DEFAULT false NOT NULL,
    run_analysis boolean DEFAULT false NOT NULL,
    status text DEFAULT 'queued'::text NOT NULL,
    error text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    finished_at timestamp with time zone,
    CONSTRAINT attach_batches_status_check CHECK ((status = ANY (ARRAY['queued'::text, 'running'::text, 'done'::text, 'failed'::text])))
);

ALTER TABLE public.attach_batches ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.attach_batches_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.chat_conversations (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    user_id bigint NOT NULL,
    title text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);

ALTER TABLE public.chat_conversations ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.chat_conversations_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.chat_messages (
    id bigint NOT NULL,
    conversation_id bigint NOT NULL,
    role text NOT NULL,
    content text NOT NULL,
    tool_calls jsonb,
    input_tokens bigint DEFAULT 0 NOT NULL,
    output_tokens bigint DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT chat_messages_role_check CHECK ((role = ANY (ARRAY['user'::text, 'assistant'::text])))
);

ALTER TABLE public.chat_messages ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.chat_messages_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.chat_upload_blob_purges (
    storage_key text NOT NULL,
    queued_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.chat_uploads (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    tenant_id bigint NOT NULL,
    user_id bigint NOT NULL,
    filename text NOT NULL,
    size_bytes bigint NOT NULL,
    storage_key text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone DEFAULT (now() + '24:00:00'::interval) NOT NULL
);

CREATE TABLE public.cms_connections (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    ext_id text NOT NULL,
    name text NOT NULL,
    token_encrypted text NOT NULL,
    key_last4 text DEFAULT ''::text NOT NULL,
    base_url text DEFAULT ''::text NOT NULL,
    config jsonb DEFAULT '{}'::jsonb NOT NULL,
    template_id bigint,
    source_language text NOT NULL,
    target_languages text[] NOT NULL,
    sync_interval_minutes integer DEFAULT 0 NOT NULL,
    next_sync_at timestamp with time zone,
    last_sync_at timestamp with time zone,
    last_error text DEFAULT ''::text NOT NULL,
    sync_started_at timestamp with time zone,
    created_by bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    license_key_encrypted text,
    CONSTRAINT cms_connections_sync_interval_minutes_check CHECK (((sync_interval_minutes = 0) OR ((sync_interval_minutes >= 15) AND (sync_interval_minutes <= 10080))))
);

ALTER TABLE public.cms_connections ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.cms_connections_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.cms_deliveries (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    connection_id bigint NOT NULL,
    project_id bigint NOT NULL,
    job_id bigint NOT NULL,
    target_language text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    next_attempt_at timestamp with time zone DEFAULT now() NOT NULL,
    queued_until timestamp with time zone,
    external_url text DEFAULT ''::text NOT NULL,
    error text DEFAULT ''::text NOT NULL,
    delivered_at timestamp with time zone,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT cms_deliveries_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'delivered'::text, 'failed'::text, 'reopened'::text])))
);

ALTER TABLE public.cms_deliveries ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.cms_deliveries_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.cms_files (
    file_id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    connection_id bigint NOT NULL,
    project_id bigint NOT NULL,
    external_id text NOT NULL,
    path text NOT NULL,
    version text NOT NULL,
    content_hash text
);

CREATE TABLE public.cms_items (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    connection_id bigint NOT NULL,
    external_id text NOT NULL,
    path text NOT NULL,
    version text NOT NULL,
    file_id bigint,
    synced_at timestamp with time zone DEFAULT now() NOT NULL,
    resync boolean DEFAULT false NOT NULL
);

ALTER TABLE public.cms_items ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.cms_items_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.cms_runs (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    connection_id bigint NOT NULL,
    kind text NOT NULL,
    status text DEFAULT 'running'::text NOT NULL,
    items_seen integer DEFAULT 0 NOT NULL,
    items_changed integer DEFAULT 0 NOT NULL,
    skipped jsonb DEFAULT '[]'::jsonb NOT NULL,
    project_id bigint,
    target_language text DEFAULT ''::text NOT NULL,
    external_url text DEFAULT ''::text NOT NULL,
    error text DEFAULT ''::text NOT NULL,
    triggered_by bigint,
    started_at timestamp with time zone DEFAULT now() NOT NULL,
    finished_at timestamp with time zone,
    CONSTRAINT cms_runs_kind_check CHECK ((kind = ANY (ARRAY['sync'::text, 'deliver'::text]))),
    CONSTRAINT cms_runs_status_check CHECK ((status = ANY (ARRAY['running'::text, 'succeeded'::text, 'no_changes'::text, 'failed'::text])))
);

ALTER TABLE public.cms_runs ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.cms_runs_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.cost_rates (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    source_language text NOT NULL,
    target_language text NOT NULL,
    rate_per_word numeric(10,4) DEFAULT 0 NOT NULL,
    currency text DEFAULT 'USD'::text NOT NULL,
    user_id bigint
);

ALTER TABLE public.cost_rates ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.cost_rates_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.customers (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    name text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone
);

ALTER TABLE public.customers ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.customers_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.dashboard_charts (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    dashboard_id bigint NOT NULL,
    title text NOT NULL,
    definition jsonb NOT NULL,
    viz jsonb NOT NULL,
    "position" integer DEFAULT 0 NOT NULL,
    created_by bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    share_token text,
    share_created_by bigint,
    share_created_at timestamp with time zone,
    controls jsonb DEFAULT '{}'::jsonb NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT dashboard_charts_title_check CHECK (((char_length(title) >= 1) AND (char_length(title) <= 120)))
);

ALTER TABLE public.dashboard_charts ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.dashboard_charts_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.dashboards (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    name text NOT NULL,
    created_by bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    filters jsonb DEFAULT '{}'::jsonb NOT NULL,
    owner_id bigint,
    "position" integer DEFAULT 0 NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT dashboards_name_check CHECK (((char_length(name) >= 1) AND (char_length(name) <= 120)))
);

ALTER TABLE public.dashboards ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.dashboards_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.demo_workspace_items (
    tenant_id bigint NOT NULL,
    entity_type text NOT NULL,
    entity_id bigint NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT demo_workspace_items_entity_type_check CHECK ((entity_type = ANY (ARRAY['project'::text, 'tm'::text, 'term_base'::text, 'qa_profile'::text, 'ai_engine'::text, 'ai_prompt'::text, 'mt_router'::text, 'customer'::text, 'label_definition'::text, 'label_value'::text])))
);

CREATE TABLE public.email_change_tokens (
    id bigint NOT NULL,
    user_id bigint NOT NULL,
    new_email text NOT NULL,
    token_hash text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    used_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE SEQUENCE public.email_change_tokens_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

ALTER SEQUENCE public.email_change_tokens_id_seq OWNED BY public.email_change_tokens.id;

CREATE TABLE public.extension_policies (
    tenant_id bigint NOT NULL,
    allowed_tiers text[] NOT NULL,
    updated_by bigint,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT extension_policies_allowed_tiers_check CHECK ((allowed_tiers <@ ARRAY['verified'::text, 'sideloaded'::text]))
);

CREATE TABLE public.extensions (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    ext_id text NOT NULL,
    name text NOT NULL,
    version text NOT NULL,
    api_version integer NOT NULL,
    capabilities text[] NOT NULL,
    manifest jsonb NOT NULL,
    storage_key text NOT NULL,
    sha256 text NOT NULL,
    icon bytea,
    created_by bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    tier text DEFAULT 'sideloaded'::text NOT NULL,
    developer_key text,
    store_signed boolean DEFAULT false NOT NULL,
    store_signed_sha256 text,
    CONSTRAINT extensions_tier_check CHECK ((tier = ANY (ARRAY['verified'::text, 'sideloaded'::text])))
);

ALTER TABLE public.extensions ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.extensions_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.files (
    id bigint NOT NULL,
    project_id bigint NOT NULL,
    name text NOT NULL,
    format public.file_format NOT NULL,
    storage_path text NOT NULL,
    segment_count integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    original_name text,
    inline_html boolean DEFAULT true NOT NULL,
    xlsx_layout jsonb,
    segmentation jsonb,
    filter_profile jsonb,
    count_numbers_as_words boolean DEFAULT false NOT NULL,
    size_bytes bigint DEFAULT 0 NOT NULL,
    xml_limit jsonb
);

ALTER TABLE public.files ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.files_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE SEQUENCE public.filter_profile_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE public.filter_builtin_profiles (
    id bigint DEFAULT nextval('public.filter_profile_id_seq'::regclass) NOT NULL,
    builtin_key text NOT NULL,
    name text NOT NULL,
    format text NOT NULL,
    description text NOT NULL,
    options jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT filter_builtin_profiles_format_check CHECK ((format = ANY (ARRAY['html'::text, 'json_i18n'::text, 'markdown'::text, 'mdx'::text, 'po'::text, 'svg'::text, 'txt'::text, 'xlsx'::text, 'xml'::text])))
);

CREATE TABLE public.filter_profiles (
    id bigint DEFAULT nextval('public.filter_profile_id_seq'::regclass) NOT NULL,
    tenant_id bigint NOT NULL,
    name text NOT NULL,
    format text NOT NULL,
    options jsonb NOT NULL,
    based_on bigint,
    created_by bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT filter_profiles_format_check CHECK ((format = ANY (ARRAY['html'::text, 'json_i18n'::text, 'markdown'::text, 'mdx'::text, 'po'::text, 'svg'::text, 'txt'::text, 'xlsx'::text, 'xml'::text]))),
    CONSTRAINT filter_profiles_name_check CHECK (((char_length(name) >= 1) AND (char_length(name) <= 100)))
);

CREATE VIEW public.filter_profile_catalog AS
 SELECT filter_builtin_profiles.id,
    NULL::bigint AS tenant_id,
    filter_builtin_profiles.builtin_key,
    filter_builtin_profiles.name,
    filter_builtin_profiles.format,
    filter_builtin_profiles.description,
    filter_builtin_profiles.options,
    NULL::bigint AS based_on,
    filter_builtin_profiles.created_at,
    filter_builtin_profiles.created_at AS updated_at,
    NULL::timestamp with time zone AS deleted_at
   FROM public.filter_builtin_profiles
UNION ALL
 SELECT filter_profiles.id,
    filter_profiles.tenant_id,
    NULL::text AS builtin_key,
    filter_profiles.name,
    filter_profiles.format,
    ''::text AS description,
    filter_profiles.options,
    filter_profiles.based_on,
    filter_profiles.created_at,
    filter_profiles.updated_at,
    filter_profiles.deleted_at
   FROM public.filter_profiles;

CREATE TABLE public.filter_profile_defaults (
    tenant_id bigint NOT NULL,
    format text NOT NULL,
    filter_profile_id bigint NOT NULL,
    updated_by bigint,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT filter_profile_defaults_format_check CHECK ((format = ANY (ARRAY['html'::text, 'json_i18n'::text, 'markdown'::text, 'mdx'::text, 'po'::text, 'svg'::text, 'txt'::text, 'xlsx'::text, 'xml'::text])))
);

CREATE TABLE public.first_run_setup_done (
    id boolean DEFAULT true NOT NULL,
    done_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT first_run_setup_done_id_check CHECK (id)
);

CREATE TABLE public.get_started_member (
    tenant_id bigint NOT NULL,
    user_id bigint NOT NULL,
    mcp_done_at timestamp with time zone,
    hidden_at timestamp with time zone
);

CREATE TABLE public.get_started_org (
    tenant_id bigint NOT NULL,
    ai_skipped_at timestamp with time zone,
    store_skipped_at timestamp with time zone,
    integrations_skipped_at timestamp with time zone
);

CREATE TABLE public.hosted_papers_acceptances (
    tenant_id bigint NOT NULL,
    user_id bigint,
    papers jsonb NOT NULL,
    accepted_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.invites (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    email text NOT NULL,
    role text DEFAULT 'member'::text NOT NULL,
    invited_by bigint NOT NULL,
    token text NOT NULL,
    accepted_at timestamp with time zone,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    kind text DEFAULT 'member'::text NOT NULL,
    vendor_org_name text,
    CONSTRAINT invites_kind_check CHECK ((kind = ANY (ARRAY['member'::text, 'vendor_org'::text]))),
    CONSTRAINT invites_vendor_org_has_name CHECK (((kind = 'vendor_org'::text) = (vendor_org_name IS NOT NULL)))
);

ALTER TABLE public.invites ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.invites_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.job_analysis (
    id bigint NOT NULL,
    analysis_id bigint NOT NULL,
    job_id bigint,
    target_language text NOT NULL,
    job_name_snapshot text NOT NULL,
    tm_101_segments integer DEFAULT 0 NOT NULL,
    tm_101_words integer DEFAULT 0 NOT NULL,
    tm_101_characters integer DEFAULT 0 NOT NULL,
    tm_101_weighted_words integer DEFAULT 0 NOT NULL,
    tm_101_segments_auto_approved integer DEFAULT 0 NOT NULL,
    tm_101_words_auto_approved integer DEFAULT 0 NOT NULL,
    tm_101_characters_auto_approved integer DEFAULT 0 NOT NULL,
    tm_101_weighted_words_auto_approved integer DEFAULT 0 NOT NULL,
    tm_100_segments integer DEFAULT 0 NOT NULL,
    tm_100_words integer DEFAULT 0 NOT NULL,
    tm_100_characters integer DEFAULT 0 NOT NULL,
    tm_100_weighted_words integer DEFAULT 0 NOT NULL,
    tm_100_segments_auto_approved integer DEFAULT 0 NOT NULL,
    tm_100_words_auto_approved integer DEFAULT 0 NOT NULL,
    tm_100_characters_auto_approved integer DEFAULT 0 NOT NULL,
    tm_100_weighted_words_auto_approved integer DEFAULT 0 NOT NULL,
    tm_85_99_segments integer DEFAULT 0 NOT NULL,
    tm_85_99_words integer DEFAULT 0 NOT NULL,
    tm_85_99_characters integer DEFAULT 0 NOT NULL,
    tm_85_99_weighted_words integer DEFAULT 0 NOT NULL,
    tm_85_99_segments_auto_approved integer DEFAULT 0 NOT NULL,
    tm_85_99_words_auto_approved integer DEFAULT 0 NOT NULL,
    tm_85_99_characters_auto_approved integer DEFAULT 0 NOT NULL,
    tm_85_99_weighted_words_auto_approved integer DEFAULT 0 NOT NULL,
    tm_65_84_segments integer DEFAULT 0 NOT NULL,
    tm_65_84_words integer DEFAULT 0 NOT NULL,
    tm_65_84_characters integer DEFAULT 0 NOT NULL,
    tm_65_84_weighted_words integer DEFAULT 0 NOT NULL,
    tm_65_84_segments_auto_approved integer DEFAULT 0 NOT NULL,
    tm_65_84_words_auto_approved integer DEFAULT 0 NOT NULL,
    tm_65_84_characters_auto_approved integer DEFAULT 0 NOT NULL,
    tm_65_84_weighted_words_auto_approved integer DEFAULT 0 NOT NULL,
    new_segments integer DEFAULT 0 NOT NULL,
    new_words integer DEFAULT 0 NOT NULL,
    new_characters integer DEFAULT 0 NOT NULL,
    new_weighted_words integer DEFAULT 0 NOT NULL,
    new_segments_auto_approved integer DEFAULT 0 NOT NULL,
    new_words_auto_approved integer DEFAULT 0 NOT NULL,
    new_characters_auto_approved integer DEFAULT 0 NOT NULL,
    new_weighted_words_auto_approved integer DEFAULT 0 NOT NULL,
    repetitions_segments integer DEFAULT 0 NOT NULL,
    repetitions_words integer DEFAULT 0 NOT NULL,
    repetitions_characters integer DEFAULT 0 NOT NULL,
    repetitions_weighted_words integer DEFAULT 0 NOT NULL,
    repetitions_segments_auto_approved integer DEFAULT 0 NOT NULL,
    repetitions_words_auto_approved integer DEFAULT 0 NOT NULL,
    repetitions_characters_auto_approved integer DEFAULT 0 NOT NULL,
    repetitions_weighted_words_auto_approved integer DEFAULT 0 NOT NULL,
    ai_step_words jsonb,
    fuzzy_bands jsonb DEFAULT '[]'::jsonb NOT NULL,
    CONSTRAINT new_aa_subset CHECK (((new_segments_auto_approved <= new_segments) AND (new_words_auto_approved <= new_words) AND (new_characters_auto_approved <= new_characters) AND (new_weighted_words_auto_approved <= new_weighted_words))),
    CONSTRAINT repetitions_aa_subset CHECK (((repetitions_segments_auto_approved <= repetitions_segments) AND (repetitions_words_auto_approved <= repetitions_words) AND (repetitions_characters_auto_approved <= repetitions_characters) AND (repetitions_weighted_words_auto_approved <= repetitions_weighted_words))),
    CONSTRAINT tm_100_aa_subset CHECK (((tm_100_segments_auto_approved <= tm_100_segments) AND (tm_100_words_auto_approved <= tm_100_words) AND (tm_100_characters_auto_approved <= tm_100_characters) AND (tm_100_weighted_words_auto_approved <= tm_100_weighted_words))),
    CONSTRAINT tm_101_aa_subset CHECK (((tm_101_segments_auto_approved <= tm_101_segments) AND (tm_101_words_auto_approved <= tm_101_words) AND (tm_101_characters_auto_approved <= tm_101_characters) AND (tm_101_weighted_words_auto_approved <= tm_101_weighted_words))),
    CONSTRAINT tm_65_84_aa_subset CHECK (((tm_65_84_segments_auto_approved <= tm_65_84_segments) AND (tm_65_84_words_auto_approved <= tm_65_84_words) AND (tm_65_84_characters_auto_approved <= tm_65_84_characters) AND (tm_65_84_weighted_words_auto_approved <= tm_65_84_weighted_words))),
    CONSTRAINT tm_85_99_aa_subset CHECK (((tm_85_99_segments_auto_approved <= tm_85_99_segments) AND (tm_85_99_words_auto_approved <= tm_85_99_words) AND (tm_85_99_characters_auto_approved <= tm_85_99_characters) AND (tm_85_99_weighted_words_auto_approved <= tm_85_99_weighted_words)))
);

ALTER TABLE public.job_analysis ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.job_analysis_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.job_run_outcomes (
    job_id bigint NOT NULL,
    outcome jsonb NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.job_step_assignments (
    id bigint NOT NULL,
    job_id bigint NOT NULL,
    workflow_step_id bigint NOT NULL,
    assigned_to bigint,
    status text DEFAULT 'pending'::text NOT NULL,
    started_at timestamp with time zone,
    completed_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    rejection_reason text DEFAULT ''::text NOT NULL,
    deadline timestamp with time zone,
    round integer DEFAULT 0 NOT NULL,
    handoff_note text,
    ai_review_all boolean DEFAULT false NOT NULL,
    vendor_tenant_id bigint,
    vendor_ready_at timestamp with time zone,
    vendor_ready_by bigint,
    vendor_ready_note text,
    vendor_deadline timestamp with time zone,
    vendor_answer text,
    vendor_sent_at timestamp with time zone,
    vendor_sent_by bigint,
    vendor_proposed_deadline timestamp with time zone,
    vendor_declined_by bigint,
    vendor_decline_reason text,
    vendor_returned_at timestamp with time zone,
    vendor_returned_from bigint,
    vendor_return_reason text,
    vendor_return_note text,
    ai_last_run jsonb,
    CONSTRAINT jsa_vendor_answer_values CHECK ((vendor_answer = ANY (ARRAY['waiting'::text, 'proposed'::text, 'accepted'::text, 'declined'::text]))),
    CONSTRAINT jsa_vendor_answer_with_vendor CHECK (((vendor_tenant_id IS NOT NULL) = COALESCE((vendor_answer = ANY (ARRAY['waiting'::text, 'proposed'::text, 'accepted'::text])), false))),
    CONSTRAINT jsa_vendor_deadline_needs_vendor CHECK (((vendor_deadline IS NULL) OR (vendor_tenant_id IS NOT NULL))),
    CONSTRAINT jsa_vendor_decline_reason CHECK ((COALESCE((vendor_answer = 'declined'::text), false) = (vendor_decline_reason IS NOT NULL))),
    CONSTRAINT jsa_vendor_person_accepted CHECK (((vendor_tenant_id IS NULL) OR (assigned_to IS NULL) OR (vendor_answer = 'accepted'::text))),
    CONSTRAINT jsa_vendor_proposed_deadline CHECK ((COALESCE((vendor_answer = 'proposed'::text), false) = (vendor_proposed_deadline IS NOT NULL)))
);

ALTER TABLE public.job_step_assignments ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.job_step_assignments_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.job_step_parts (
    id bigint NOT NULL,
    job_step_assignment_id bigint NOT NULL,
    start_position integer NOT NULL,
    assigned_to bigint,
    deadline timestamp with time zone,
    status text DEFAULT 'open'::text NOT NULL,
    completed_at timestamp with time zone,
    completed_by bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT job_step_parts_start_position_check CHECK ((start_position >= 0)),
    CONSTRAINT job_step_parts_status_check CHECK ((status = ANY (ARRAY['open'::text, 'completed'::text])))
);

ALTER TABLE public.job_step_parts ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.job_step_parts_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.job_timings (
    job_id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    stages jsonb DEFAULT '{}'::jsonb NOT NULL,
    compute_ms bigint DEFAULT 0 NOT NULL,
    queue_wait_ms bigint DEFAULT 0 NOT NULL,
    runs integer DEFAULT 0 NOT NULL,
    first_started_at timestamp with time zone DEFAULT now() NOT NULL,
    last_finished_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.job_translation_stats (
    file_id bigint NOT NULL,
    target_language text NOT NULL,
    status public.translation_status NOT NULL,
    text_state smallint NOT NULL,
    step_edited boolean NOT NULL,
    edited boolean NOT NULL,
    predict_this_round boolean NOT NULL,
    locked boolean NOT NULL,
    segments bigint NOT NULL,
    words bigint NOT NULL,
    last_activity_at timestamp with time zone,
    CONSTRAINT job_translation_stats_text_state_check CHECK (((text_state >= 0) AND (text_state <= 2)))
);

CREATE TABLE public.job_translation_stats_pending (
    file_id bigint NOT NULL,
    target_language text NOT NULL
);

CREATE TABLE public.job_waits (
    job_id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    task_type text NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.jobs (
    id bigint NOT NULL,
    file_id bigint NOT NULL,
    target_language text NOT NULL,
    word_count integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    status text DEFAULT 'created'::text NOT NULL,
    current_step text DEFAULT ''::text NOT NULL,
    error_message text,
    current_step_id bigint,
    translated_count integer,
    total_count integer,
    asynq_task_id text,
    stop_requested_at timestamp with time zone,
    mt_skip_reason text,
    qa_run_scope jsonb,
    person_write_at timestamp with time zone,
    CONSTRAINT jobs_mt_skip_reason_check CHECK ((mt_skip_reason = ANY (ARRAY['no_route'::text, 'no_provider'::text])))
);

ALTER TABLE public.jobs ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.jobs_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.label_definitions (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    name text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    system_key text
);

ALTER TABLE public.label_definitions ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.label_definitions_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.label_values (
    id bigint NOT NULL,
    label_definition_id bigint NOT NULL,
    value text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone
);

ALTER TABLE public.label_values ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.label_values_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.languages (
    code text NOT NULL,
    name text NOT NULL
);

CREATE TABLE public.mcp_tool_calls (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    user_id bigint,
    token_id bigint,
    tool text NOT NULL,
    args_digest text DEFAULT ''::text NOT NULL,
    outcome text NOT NULL,
    error_code text,
    duration_ms integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    vendor_tenant_id bigint,
    CONSTRAINT mcp_tool_calls_outcome_check CHECK ((outcome = ANY (ARRAY['ok'::text, 'error'::text, 'denied'::text])))
);

ALTER TABLE public.mcp_tool_calls ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.mcp_tool_calls_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.memberships (
    id bigint NOT NULL,
    user_id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    role text DEFAULT 'linguist'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    last_active_at timestamp with time zone DEFAULT now() NOT NULL,
    inactivity_warned_at timestamp with time zone,
    disabled_at timestamp with time zone,
    inactivity_warning_claimed_at timestamp with time zone,
    disabled_reason text,
    previous_email text,
    extra_roles text[] DEFAULT '{}'::text[] NOT NULL,
    portal_human boolean,
    joined_via text,
    work_status text DEFAULT 'active'::text NOT NULL,
    on_hold_until timestamp with time zone,
    status_before_hold text,
    status_note text,
    CONSTRAINT memberships_disabled_reason_check CHECK ((disabled_reason = ANY (ARRAY['inactive'::text, 'offboarded'::text, 'email_changed'::text, 'archived'::text]))),
    CONSTRAINT memberships_extra_roles_check CHECK ((extra_roles <@ ARRAY['linguist'::text])),
    CONSTRAINT memberships_joined_via_check CHECK ((joined_via = ANY (ARRAY['invite'::text, 'domain'::text]))),
    CONSTRAINT memberships_status_before_hold_check CHECK ((status_before_hold = ANY (ARRAY['testing'::text, 'active'::text]))),
    CONSTRAINT memberships_status_note_check CHECK ((char_length(status_note) <= 500)),
    CONSTRAINT memberships_work_status_check CHECK ((work_status = ANY (ARRAY['testing'::text, 'active'::text, 'on_hold'::text])))
);

ALTER TABLE public.memberships ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.memberships_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.mt_engines (
    id bigint NOT NULL,
    name text NOT NULL,
    engine_type text NOT NULL,
    api_key text,
    api_url text,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    tenant_id bigint NOT NULL,
    deployment_managed boolean DEFAULT false NOT NULL,
    token_id bigint,
    settings jsonb DEFAULT '{}'::jsonb NOT NULL,
    deleted_at timestamp with time zone
);

ALTER TABLE public.mt_engines ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.mt_engines_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.mt_router_rules (
    id bigint NOT NULL,
    router_id bigint NOT NULL,
    target_lang text NOT NULL,
    mt_engine_id bigint,
    ai_engine_id bigint,
    sort_order integer DEFAULT 0 NOT NULL,
    CONSTRAINT mt_router_rules_one_engine CHECK (((mt_engine_id IS NOT NULL) <> (ai_engine_id IS NOT NULL)))
);

ALTER TABLE public.mt_router_rules ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.mt_router_rules_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.mt_routers (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    name text NOT NULL,
    default_mt_engine_id bigint,
    default_ai_engine_id bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT mt_routers_default_one_engine CHECK ((NOT ((default_mt_engine_id IS NOT NULL) AND (default_ai_engine_id IS NOT NULL))))
);

ALTER TABLE public.mt_routers ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.mt_routers_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.notification_preferences (
    id bigint NOT NULL,
    user_id bigint NOT NULL,
    email_assignment boolean DEFAULT true NOT NULL,
    email_rejection boolean DEFAULT true NOT NULL,
    email_completion boolean DEFAULT true NOT NULL,
    email_deadline boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    email_issue_updates boolean DEFAULT true NOT NULL,
    email_comments boolean DEFAULT true NOT NULL
);

ALTER TABLE public.notification_preferences ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.notification_preferences_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.notifications (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    user_id bigint NOT NULL,
    event_type text NOT NULL,
    subject text NOT NULL,
    body_preview text DEFAULT ''::text NOT NULL,
    reference_type text DEFAULT ''::text NOT NULL,
    reference_id bigint DEFAULT 0 NOT NULL,
    read boolean DEFAULT false NOT NULL,
    emailed boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    link_path text
);

ALTER TABLE public.notifications ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.notifications_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.oauth_auth_codes (
    code_hash text NOT NULL,
    client_id text NOT NULL,
    user_id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    scope text NOT NULL,
    redirect_uri text NOT NULL,
    code_challenge text NOT NULL,
    resource text DEFAULT ''::text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    granted_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT oauth_auth_codes_scope_check CHECK ((scope = ANY (ARRAY['read'::text, 'write'::text])))
);

CREATE TABLE public.oauth_clients (
    id text NOT NULL,
    kind text NOT NULL,
    name text DEFAULT ''::text NOT NULL,
    redirect_uris jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    metadata_fetched_at timestamp with time zone,
    CONSTRAINT oauth_clients_kind_check CHECK ((kind = ANY (ARRAY['dcr'::text, 'cimd'::text])))
);

CREATE TABLE public.oauth_tokens (
    id bigint NOT NULL,
    family_id uuid NOT NULL,
    client_id text NOT NULL,
    user_id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    scope text NOT NULL,
    access_token_hash text NOT NULL,
    refresh_token_hash text NOT NULL,
    access_expires_at timestamp with time zone NOT NULL,
    refresh_expires_at timestamp with time zone NOT NULL,
    revoked_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    last_used_at timestamp with time zone,
    granted_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT oauth_tokens_scope_check CHECK ((scope = ANY (ARRAY['read'::text, 'write'::text])))
);

ALTER TABLE public.oauth_tokens ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.oauth_tokens_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.org_notification_rules (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    notify_assignment boolean DEFAULT true NOT NULL,
    notify_rejection boolean DEFAULT true NOT NULL,
    notify_completion boolean DEFAULT true NOT NULL,
    notify_deadline boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);

ALTER TABLE public.org_notification_rules ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.org_notification_rules_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.password_reset_tokens (
    id bigint NOT NULL,
    user_id bigint NOT NULL,
    token_hash text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    used_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

ALTER TABLE public.password_reset_tokens ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.password_reset_tokens_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.pinned_charts (
    pinned_dashboard_id bigint NOT NULL,
    user_id bigint NOT NULL,
    chart_id bigint NOT NULL,
    "position" integer DEFAULT 0 NOT NULL
);

CREATE TABLE public.pinned_dashboards (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    user_id bigint NOT NULL,
    name text NOT NULL,
    source_dashboard_id bigint,
    follows_source boolean DEFAULT false NOT NULL,
    filters jsonb DEFAULT '{"controls": []}'::jsonb NOT NULL,
    "position" integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT pinned_dashboards_name_check CHECK (((char_length(name) >= 1) AND (char_length(name) <= 120)))
);

ALTER TABLE public.pinned_dashboards ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.pinned_dashboards_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.plan_day_words (
    day date NOT NULL,
    tenant_id bigint,
    words bigint DEFAULT 0 NOT NULL
);

CREATE TABLE public.portal_org_setups (
    tenant_id bigint NOT NULL,
    template_id bigint NOT NULL,
    label text NOT NULL,
    is_default boolean DEFAULT false NOT NULL,
    "position" integer DEFAULT 0 NOT NULL,
    CONSTRAINT portal_org_setups_label_check CHECK ((length(btrim(label)) > 0))
);

CREATE TABLE public.portal_text_usage (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    user_id bigint,
    template_id bigint,
    source_language text NOT NULL,
    target_language text NOT NULL,
    words integer NOT NULL,
    characters integer NOT NULL,
    segments integer NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    engine text,
    CONSTRAINT portal_text_usage_engine_check CHECK ((engine = ANY (ARRAY['mt'::text, 'ai'::text])))
);

CREATE SEQUENCE public.portal_text_usage_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

ALTER SEQUENCE public.portal_text_usage_id_seq OWNED BY public.portal_text_usage.id;

CREATE TABLE public.portal_user_prefs (
    tenant_id bigint NOT NULL,
    user_id bigint NOT NULL,
    last_template_id bigint
);

CREATE TABLE public.project_events (
    id bigint NOT NULL,
    project_id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    event_type text NOT NULL,
    actor_id bigint,
    file_id bigint,
    job_id bigint,
    details jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT project_events_event_type_check CHECK ((event_type <> ''::text))
);

ALTER TABLE public.project_events ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.project_events_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.project_labels (
    project_id bigint NOT NULL,
    label_definition_id bigint NOT NULL,
    label_value_id bigint NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.projects (
    id bigint NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    source_language text NOT NULL,
    target_languages text[] NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    template_id bigint,
    tenant_id bigint NOT NULL,
    deadline timestamp with time zone,
    settings_profile_id bigint NOT NULL,
    status public.project_status DEFAULT 'in_progress'::public.project_status NOT NULL,
    created_by bigint,
    customer_id bigint,
    deleted_at timestamp with time zone,
    created_via text DEFAULT 'app'::text NOT NULL,
    portal_notified_at timestamp with time zone,
    portal_sends_open integer DEFAULT 0 NOT NULL,
    portal_send_opened_at timestamp with time zone,
    archived_at timestamp with time zone,
    purge_after timestamp with time zone,
    CONSTRAINT projects_archived_not_draft CHECK (((archived_at IS NULL) OR (status <> 'draft'::public.project_status))),
    CONSTRAINT projects_complete_unless_draft CHECK (((status = 'draft'::public.project_status) OR ((name <> ''::text) AND (source_language <> ''::text) AND (cardinality(target_languages) > 0)))),
    CONSTRAINT projects_created_via_check CHECK ((created_via = ANY (ARRAY['app'::text, 'integration'::text, 'mcp'::text, 'api'::text, 'portal'::text]))),
    CONSTRAINT projects_purge_after_deleted CHECK (((purge_after IS NULL) OR (deleted_at IS NOT NULL)))
);

ALTER TABLE public.projects ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.projects_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.qa_profiles (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    scope jsonb DEFAULT '{}'::jsonb NOT NULL
);

CREATE TABLE public.settings_profiles (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    fuzzy_threshold real DEFAULT 0.75 NOT NULL,
    mt_on_upload boolean DEFAULT false NOT NULL,
    qa_profile_id bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    tm_on_upload boolean DEFAULT true NOT NULL,
    sublanguage_penalty_pct integer DEFAULT 1 NOT NULL,
    near_exact_penalty_pct integer DEFAULT 1 NOT NULL,
    auto_complete boolean DEFAULT true NOT NULL,
    tm_profile_id bigint,
    workflow_id bigint,
    mt_router_id bigint,
    tm_lookup_order text DEFAULT 'match_percent'::text NOT NULL,
    workflow_edited boolean DEFAULT false NOT NULL,
    segmentation_profile_id bigint,
    linguist_terms text DEFAULT 'pending'::text NOT NULL,
    tm_save_auto_approved boolean DEFAULT false NOT NULL,
    reverse_penalty_pct integer DEFAULT 5 NOT NULL,
    analysis_fuzzy_cuts integer[],
    analysis_bands jsonb,
    CONSTRAINT settings_profiles_analysis_fuzzy_cuts_check CHECK (((analysis_fuzzy_cuts IS NULL) OR ((cardinality(analysis_fuzzy_cuts) >= 1) AND (cardinality(analysis_fuzzy_cuts) <= 6)))),
    CONSTRAINT settings_profiles_linguist_terms_check CHECK ((linguist_terms = ANY (ARRAY['off'::text, 'pending'::text, 'approved'::text]))),
    CONSTRAINT settings_profiles_near_exact_penalty_pct_check CHECK (((near_exact_penalty_pct >= 0) AND (near_exact_penalty_pct <= 100))),
    CONSTRAINT settings_profiles_reverse_penalty_pct_check CHECK (((reverse_penalty_pct >= 0) AND (reverse_penalty_pct <= 100))),
    CONSTRAINT settings_profiles_sublanguage_penalty_pct_check CHECK (((sublanguage_penalty_pct >= 0) AND (sublanguage_penalty_pct <= 100))),
    CONSTRAINT settings_profiles_tm_lookup_order_check CHECK ((tm_lookup_order = ANY (ARRAY['match_percent'::text, 'tm_order'::text])))
);

CREATE VIEW public.qa_job_scopes AS
 SELECT j.file_id,
    j.target_language,
    COALESCE(j.qa_run_scope, qp.scope, '{}'::jsonb) AS scope
   FROM ((((public.jobs j
     JOIN public.files f ON ((f.id = j.file_id)))
     JOIN public.projects p ON ((p.id = f.project_id)))
     JOIN public.settings_profiles sp ON ((sp.id = p.settings_profile_id)))
     LEFT JOIN public.qa_profiles qp ON ((qp.id = sp.qa_profile_id)));

ALTER TABLE public.qa_profiles ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.qa_profiles_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.qa_results (
    id bigint NOT NULL,
    translation_id bigint NOT NULL,
    check_type text NOT NULL,
    severity text NOT NULL,
    message text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    ignored boolean DEFAULT false NOT NULL,
    ignored_by bigint,
    ignored_at timestamp with time zone,
    ignored_by_vendor_tenant_id bigint
);

ALTER TABLE public.qa_results ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.qa_results_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.qa_rules (
    id bigint NOT NULL,
    profile_id bigint NOT NULL,
    check_type text NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    severity text DEFAULT 'error'::text NOT NULL,
    config jsonb DEFAULT '{}'::jsonb NOT NULL
);

ALTER TABLE public.qa_rules ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.qa_rules_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.segment_comments (
    id bigint NOT NULL,
    translation_id bigint NOT NULL,
    user_id bigint,
    content text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    from_segment text,
    vendor_tenant_id bigint,
    external_author text,
    parent_id bigint,
    resolved_at timestamp with time zone,
    resolved_by bigint,
    resolved_by_vendor_tenant_id bigint,
    anchor_side text,
    anchor_start integer,
    anchor_end integer,
    anchor_quote text,
    shared_at timestamp with time zone DEFAULT now(),
    vendor_only boolean DEFAULT false NOT NULL,
    CONSTRAINT segment_comments_anchor CHECK ((((anchor_side IS NULL) AND (anchor_start IS NULL) AND (anchor_end IS NULL) AND (anchor_quote IS NULL)) OR ((parent_id IS NULL) AND (anchor_side = ANY (ARRAY['source'::text, 'target'::text])) AND (anchor_start >= 0) AND (anchor_end > anchor_start) AND (anchor_quote <> ''::text)))),
    CONSTRAINT segment_comments_external_author_check CHECK (((external_author IS NULL) OR ((length(external_author) >= 1) AND (length(external_author) <= 200)))),
    CONSTRAINT segment_comments_resolved_on_thread CHECK (((parent_id IS NULL) OR (resolved_at IS NULL)))
);

ALTER TABLE public.segment_comments ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.segment_comments_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.segments (
    id bigint NOT NULL,
    file_id bigint NOT NULL,
    source_text text NOT NULL,
    segment_key text,
    "position" integer NOT NULL,
    context text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    word_count integer DEFAULT 0 NOT NULL,
    source_rich_text text,
    target_language text,
    sub_position integer DEFAULT 0 NOT NULL,
    export_key text,
    gap_before text,
    chip_base integer DEFAULT 0 NOT NULL,
    string_id text DEFAULT ''::text NOT NULL,
    notes text[] DEFAULT '{}'::text[] NOT NULL,
    max_length integer,
    file_notes text[] DEFAULT '{}'::text[] NOT NULL,
    CONSTRAINT segments_language_row_shape CHECK ((((target_language IS NULL) AND (sub_position = 0) AND (export_key IS NULL) AND (gap_before IS NULL) AND (chip_base = 0)) OR ((target_language IS NOT NULL) AND (export_key IS NOT NULL) AND (sub_position >= 0) AND (chip_base >= 0))))
);

CREATE TABLE public.task_view_members (
    task_view_id bigint NOT NULL,
    job_step_assignment_id bigint NOT NULL,
    rest_segments integer DEFAULT 0 NOT NULL,
    CONSTRAINT task_view_members_rest_segments_check CHECK ((rest_segments >= 0))
);

CREATE TABLE public.task_view_rows (
    job_step_assignment_id bigint NOT NULL,
    "position" integer NOT NULL,
    task_view_task_id bigint NOT NULL
);

CREATE TABLE public.task_view_tasks (
    id bigint NOT NULL,
    task_view_id bigint NOT NULL,
    task_order integer NOT NULL,
    kind text NOT NULL,
    min_match smallint,
    max_match smallint,
    assigned_to bigint,
    deadline timestamp with time zone,
    status text DEFAULT 'open'::text NOT NULL,
    completed_at timestamp with time zone,
    completed_by bigint,
    segments integer DEFAULT 0 NOT NULL,
    words integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT task_view_tasks_check CHECK (((kind = 'tm_match'::text) = ((min_match IS NOT NULL) AND (max_match IS NOT NULL)))),
    CONSTRAINT task_view_tasks_check1 CHECK (((min_match IS NULL) OR ((min_match >= 0) AND (max_match <= 101) AND (min_match <= max_match)))),
    CONSTRAINT task_view_tasks_kind_check CHECK ((kind = ANY (ARRAY['repetitions'::text, 'tm_match'::text, 'rest'::text]))),
    CONSTRAINT task_view_tasks_segments_check CHECK ((segments >= 0)),
    CONSTRAINT task_view_tasks_status_check CHECK ((status = ANY (ARRAY['open'::text, 'completed'::text]))),
    CONSTRAINT task_view_tasks_task_order_check CHECK ((task_order >= 0)),
    CONSTRAINT task_view_tasks_words_check CHECK ((words >= 0))
);

CREATE TABLE public.task_views (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    project_id bigint NOT NULL,
    target_language text NOT NULL,
    workflow_step_id bigint NOT NULL,
    created_by bigint,
    state text DEFAULT 'creating'::text NOT NULL,
    failure_reason text,
    ready_at timestamp with time zone,
    done_at timestamp with time zone,
    segments_changed_at timestamp with time zone,
    cancelled_by bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT task_views_state_check CHECK ((state = ANY (ARRAY['creating'::text, 'ready'::text, 'failed'::text, 'cancelling'::text])))
);

CREATE VIEW public.segment_view_task AS
 SELECT s.id AS segment_id,
    s.file_id,
    j.target_language,
    COALESCE(r.task_view_task_id, rest.id) AS view_task_id
   FROM (((((public.segments s
     JOIN public.jobs j ON ((j.file_id = s.file_id)))
     JOIN public.task_view_members m ON ((m.job_step_assignment_id = j.current_step_id)))
     JOIN public.task_views v ON (((v.id = m.task_view_id) AND (v.state = 'ready'::text))))
     LEFT JOIN public.task_view_rows r ON (((r.job_step_assignment_id = m.job_step_assignment_id) AND (r."position" = s."position"))))
     LEFT JOIN public.task_view_tasks rest ON (((rest.task_view_id = v.id) AND (rest.kind = 'rest'::text) AND (r.task_view_task_id IS NULL))));

CREATE SEQUENCE public.segmentation_profile_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE public.segmentation_builtin_profiles (
    id bigint DEFAULT nextval('public.segmentation_profile_id_seq'::regclass) NOT NULL,
    builtin_key text NOT NULL,
    name text NOT NULL,
    source_language text NOT NULL,
    description text NOT NULL,
    definition jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.segmentation_profiles (
    id bigint DEFAULT nextval('public.segmentation_profile_id_seq'::regclass) NOT NULL,
    tenant_id bigint NOT NULL,
    name text NOT NULL,
    definition jsonb NOT NULL,
    based_on bigint,
    created_by bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    source_languages text[] NOT NULL,
    CONSTRAINT segmentation_profiles_name_check CHECK (((char_length(name) >= 1) AND (char_length(name) <= 100))),
    CONSTRAINT segmentation_profiles_source_languages_check CHECK ((array_position(source_languages, ''::text) IS NULL))
);

CREATE VIEW public.segmentation_profile_catalog AS
 SELECT segmentation_builtin_profiles.id,
    NULL::bigint AS tenant_id,
    segmentation_builtin_profiles.builtin_key,
    segmentation_builtin_profiles.name,
        (CASE
            WHEN (segmentation_builtin_profiles.source_language = ''::text) THEN '{}'::text[]
            ELSE ARRAY[segmentation_builtin_profiles.source_language]
        END)::text[] AS source_languages,
    segmentation_builtin_profiles.description,
    segmentation_builtin_profiles.definition,
    NULL::bigint AS based_on,
    segmentation_builtin_profiles.created_at,
    segmentation_builtin_profiles.created_at AS updated_at,
    NULL::timestamp with time zone AS deleted_at
   FROM public.segmentation_builtin_profiles
UNION ALL
 SELECT segmentation_profiles.id,
    segmentation_profiles.tenant_id,
    NULL::text AS builtin_key,
    segmentation_profiles.name,
    segmentation_profiles.source_languages,
    ''::text AS description,
    segmentation_profiles.definition,
    segmentation_profiles.based_on,
    segmentation_profiles.created_at,
    segmentation_profiles.updated_at,
    segmentation_profiles.deleted_at
   FROM public.segmentation_profiles;

ALTER TABLE public.segments ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.segments_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.server_extensions (
    ext_id text NOT NULL,
    name text NOT NULL,
    version text NOT NULL,
    api_version integer NOT NULL,
    capabilities text[] NOT NULL,
    manifest jsonb NOT NULL,
    sha256 text NOT NULL,
    zip_sha256 text NOT NULL,
    storage_key text NOT NULL,
    developer_key text NOT NULL,
    developer_name text DEFAULT ''::text NOT NULL,
    icon bytea,
    installed_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.settings_profile_filter_profiles (
    settings_profile_id bigint NOT NULL,
    format text NOT NULL,
    filter_profile_id bigint NOT NULL,
    CONSTRAINT settings_profile_filter_profiles_format_check CHECK ((format = ANY (ARRAY['html'::text, 'json_i18n'::text, 'markdown'::text, 'mdx'::text, 'po'::text, 'svg'::text, 'txt'::text, 'xlsx'::text, 'xml'::text])))
);

ALTER TABLE public.settings_profiles ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.settings_profiles_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.settings_terminology_assignments (
    id bigint NOT NULL,
    settings_profile_id bigint NOT NULL,
    term_base_id bigint NOT NULL,
    source_language text NOT NULL,
    target_language text NOT NULL,
    mode text DEFAULT 'read_write'::text NOT NULL,
    priority integer DEFAULT 0 NOT NULL
);

ALTER TABLE public.settings_terminology_assignments ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.settings_terminology_assignments_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.settings_tm_assignments (
    id bigint NOT NULL,
    settings_profile_id bigint NOT NULL,
    tm_id bigint NOT NULL,
    mode text DEFAULT 'read_write'::text NOT NULL,
    priority integer DEFAULT 0 NOT NULL,
    penalty_pct integer DEFAULT 0 NOT NULL,
    CONSTRAINT settings_tm_assignments_penalty_pct_check CHECK (((penalty_pct >= 0) AND (penalty_pct <= 100)))
);

ALTER TABLE public.settings_tm_assignments ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.settings_tm_assignments_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.shared_org_access (
    tenant_id bigint NOT NULL,
    plan text DEFAULT ''::text NOT NULL,
    limits jsonb,
    state text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    since timestamp with time zone,
    license_ends_at timestamp with time zone,
    access_ends_at timestamp with time zone,
    delete_at timestamp with time zone,
    trial_notice text DEFAULT ''::text NOT NULL,
    license_notice text DEFAULT ''::text NOT NULL,
    delete_warned_at timestamp with time zone,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    ai_credit_cents bigint DEFAULT 0 NOT NULL,
    ai_credit_on boolean DEFAULT false NOT NULL,
    ai_credit_on_by bigint,
    ai_credit_on_at timestamp with time zone,
    ai_credit_spent_micros bigint DEFAULT 0 NOT NULL
);

CREATE TABLE public.shared_org_terms (
    tenant_id bigint NOT NULL,
    accepted_by bigint,
    accepted_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.shared_trial_waiting (
    tenant_id bigint NOT NULL
);

CREATE TABLE public.sign_in_rules (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    scope text NOT NULL,
    vendor_tenant_id bigint,
    requirement text NOT NULL,
    created_by bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT sign_in_rules_check CHECK (((scope = 'vendor'::text) = (vendor_tenant_id IS NOT NULL))),
    CONSTRAINT sign_in_rules_requirement_check CHECK ((requirement = ANY (ARRAY['2fa'::text, 'google'::text, 'microsoft'::text]))),
    CONSTRAINT sign_in_rules_scope_check CHECK ((scope = ANY (ARRAY['org'::text, 'team'::text, 'customers'::text, 'vendor'::text])))
);

ALTER TABLE public.sign_in_rules ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.sign_in_rules_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.spellcheck_dictionary (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    project_id bigint NOT NULL,
    language text NOT NULL,
    word text NOT NULL,
    created_by bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone
);

ALTER TABLE public.spellcheck_dictionary ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.spellcheck_dictionary_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.step_definitions (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    name text NOT NULL,
    step_type text NOT NULL,
    role_required text DEFAULT 'linguist'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    ai_router_id bigint,
    system_key text,
    scope jsonb NOT NULL,
    CONSTRAINT step_definitions_human_no_router CHECK (((step_type <> ALL (ARRAY['human'::text, 'pretranslate'::text])) OR (ai_router_id IS NULL))),
    CONSTRAINT step_definitions_step_type_check CHECK ((step_type = ANY (ARRAY['human'::text, 'hybrid'::text, 'ai'::text, 'pretranslate'::text])))
);

ALTER TABLE public.step_definitions ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.step_definitions_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.store_terms_acceptances (
    tenant_id bigint NOT NULL,
    user_id bigint,
    terms_version text NOT NULL,
    accepted_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.store_terms_signin_required (
    tenant_id bigint NOT NULL
);

CREATE TABLE public.task_view_progress (
    job_step_assignment_id bigint NOT NULL,
    task_view_task_id bigint NOT NULL,
    confirmed integer DEFAULT 0 NOT NULL
);

CREATE TABLE public.task_view_snapshots (
    task_view_id bigint NOT NULL,
    translation_id bigint NOT NULL,
    status public.translation_status NOT NULL,
    predict_outcome public.predict_outcome,
    active_text text,
    active_rich_text text,
    edited_by bigint,
    locked boolean NOT NULL,
    origin public.translation_origin,
    tm_match_percent smallint,
    qe_note text,
    confirmed_via text NOT NULL,
    step_edited boolean NOT NULL,
    status_from_file boolean NOT NULL,
    origin_edited boolean NOT NULL,
    match_from_file boolean NOT NULL,
    tm_placeables_replaced smallint,
    edit_distance integer NOT NULL,
    editing_time_ms bigint NOT NULL,
    ai_sent_step_id bigint
);

ALTER TABLE public.task_view_tasks ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.task_view_tasks_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

ALTER TABLE public.task_views ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.task_views_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.template_labels (
    template_id bigint NOT NULL,
    label_definition_id bigint NOT NULL,
    label_value_id bigint NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.templates (
    id bigint NOT NULL,
    name text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    tenant_id bigint NOT NULL,
    settings_profile_id bigint NOT NULL,
    project_name text,
    source_language text,
    target_languages text[] DEFAULT '{}'::text[] NOT NULL,
    customer_id bigint
);

ALTER TABLE public.templates ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.templates_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.tenant_delete_people (
    tenant_id bigint NOT NULL,
    user_id bigint NOT NULL
);

CREATE TABLE public.tenants (
    id bigint NOT NULL,
    name text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    domain text,
    slug text NOT NULL,
    open_registration boolean DEFAULT false NOT NULL,
    status text DEFAULT 'approved'::text NOT NULL,
    kind text DEFAULT 'customer'::text NOT NULL,
    demo_version integer,
    demo_built_at timestamp with time zone,
    client_tenant_id bigint,
    domain_join_role text DEFAULT 'project_manager'::text NOT NULL,
    ai_mcp_allowed boolean DEFAULT true NOT NULL,
    ai_assistant_allowed boolean DEFAULT true NOT NULL,
    ai_edits_allowed boolean DEFAULT true NOT NULL,
    count_numbers_as_words boolean DEFAULT true NOT NULL,
    date_format text DEFAULT 'auto'::text NOT NULL,
    time_format text DEFAULT 'auto'::text NOT NULL,
    vendor_disabled_at timestamp with time zone,
    online_only boolean DEFAULT false NOT NULL,
    domain_portal_human boolean DEFAULT false NOT NULL,
    vendor_work_status text DEFAULT 'active'::text NOT NULL,
    vendor_on_hold_until timestamp with time zone,
    vendor_status_before_hold text,
    vendor_status_note text,
    vendor_disabled_kind text,
    linguist_comments_allowed boolean DEFAULT false NOT NULL,
    analysis_fuzzy_cuts integer[] DEFAULT '{85,65}'::integer[] NOT NULL,
    time_zone text DEFAULT 'auto'::text NOT NULL,
    analysis_bands jsonb DEFAULT '{"qe": 0, "new": 100, "fuzzy": [{"min": 85, "weight_pct": 50}, {"min": 65, "weight_pct": 100}], "tm_100": 0, "tm_101": 0, "repetitions": 0}'::jsonb NOT NULL,
    test_of bigint,
    CONSTRAINT tenants_analysis_fuzzy_cuts_check CHECK (((cardinality(analysis_fuzzy_cuts) >= 1) AND (cardinality(analysis_fuzzy_cuts) <= 6))),
    CONSTRAINT tenants_date_format_check CHECK ((date_format = ANY (ARRAY['auto'::text, 'dmy'::text, 'mdy'::text, 'ymd'::text]))),
    CONSTRAINT tenants_domain_join_role_check CHECK ((domain_join_role = ANY (ARRAY['project_manager'::text, 'linguist'::text, 'requester'::text]))),
    CONSTRAINT tenants_kind_check CHECK ((kind = ANY (ARRAY['customer'::text, 'demo'::text, 'vendor'::text]))),
    CONSTRAINT tenants_test_is_customer CHECK (((test_of IS NULL) OR (kind = 'customer'::text))),
    CONSTRAINT tenants_time_format_check CHECK ((time_format = ANY (ARRAY['auto'::text, '24h'::text, '12h'::text]))),
    CONSTRAINT tenants_time_zone_check CHECK (((char_length(time_zone) >= 1) AND (char_length(time_zone) <= 64))),
    CONSTRAINT tenants_vendor_disabled_kind CHECK (((vendor_disabled_at IS NULL) OR (kind = 'vendor'::text))),
    CONSTRAINT tenants_vendor_disabled_kind_check CHECK ((vendor_disabled_kind = ANY (ARRAY['disabled'::text, 'archived'::text]))),
    CONSTRAINT tenants_vendor_has_client CHECK (((kind = 'vendor'::text) = (client_tenant_id IS NOT NULL))),
    CONSTRAINT tenants_vendor_status_before_hold_check CHECK ((vendor_status_before_hold = ANY (ARRAY['testing'::text, 'active'::text]))),
    CONSTRAINT tenants_vendor_status_note_check CHECK ((char_length(vendor_status_note) <= 500)),
    CONSTRAINT tenants_vendor_work_status_check CHECK ((vendor_work_status = ANY (ARRAY['testing'::text, 'active'::text, 'on_hold'::text])))
);

ALTER TABLE public.tenants ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.tenants_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.term (
    id bigint NOT NULL,
    concept_id bigint NOT NULL,
    language text NOT NULL,
    text text DEFAULT ''::text NOT NULL,
    status text DEFAULT 'approved'::text NOT NULL,
    part_of_speech text DEFAULT ''::text NOT NULL,
    notes text DEFAULT ''::text NOT NULL,
    mt_translation text DEFAULT ''::text NOT NULL,
    created_by bigint,
    updated_by bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    created_by_vendor_tenant_id bigint,
    updated_by_vendor_tenant_id bigint
);

CREATE TABLE public.term_bases (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    source_language text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    target_languages text[] DEFAULT '{}'::text[] NOT NULL,
    created_by bigint
);

ALTER TABLE public.term_bases ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.term_bases_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.term_concept (
    id bigint NOT NULL,
    term_base_id bigint NOT NULL,
    definition text DEFAULT ''::text NOT NULL,
    domain text DEFAULT ''::text NOT NULL,
    created_by bigint,
    updated_by bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    created_by_vendor_tenant_id bigint,
    updated_by_vendor_tenant_id bigint
);

ALTER TABLE public.term_concept ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.term_concept_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

ALTER TABLE public.term ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.term_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.tm_collections (
    id bigint NOT NULL,
    name text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    tenant_id bigint NOT NULL,
    source_language text,
    target_languages text[],
    customer_id bigint,
    created_by bigint,
    deleted_at timestamp with time zone
);

CREATE TABLE public.tm_import_conflicts (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    tm_id bigint NOT NULL,
    import_id bigint,
    entry_id bigint,
    "position" integer NOT NULL,
    unit_id text DEFAULT ''::text NOT NULL,
    source_language text NOT NULL,
    target_language text NOT NULL,
    source_text text NOT NULL,
    target_text text NOT NULL,
    source_rich_text text DEFAULT ''::text NOT NULL,
    target_rich_text text DEFAULT ''::text NOT NULL,
    tu_id text DEFAULT ''::text NOT NULL,
    creator text DEFAULT ''::text NOT NULL,
    change_user text DEFAULT ''::text NOT NULL,
    file_created_at timestamp with time zone,
    file_changed_at timestamp with time zone,
    unit_key text NOT NULL,
    resolution text,
    resolved_at timestamp with time zone,
    resolved_by bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT tm_import_conflicts_check CHECK (((resolution IS NULL) = (resolved_at IS NULL))),
    CONSTRAINT tm_import_conflicts_resolution_check CHECK ((resolution = ANY (ARRAY['keep_existing'::text, 'take_incoming'::text, 'keep_both'::text])))
);

ALTER TABLE public.tm_import_conflicts ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.tm_import_conflicts_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.tm_import_units (
    id bigint NOT NULL,
    import_id bigint NOT NULL,
    "position" integer NOT NULL,
    unit_id text DEFAULT ''::text NOT NULL,
    reason text NOT NULL,
    file_status text DEFAULT ''::text NOT NULL,
    source_text text DEFAULT ''::text NOT NULL,
    target_text text DEFAULT ''::text NOT NULL,
    source_language text DEFAULT ''::text NOT NULL,
    target_language text DEFAULT ''::text NOT NULL,
    source_rich_text text DEFAULT ''::text NOT NULL,
    target_rich_text text DEFAULT ''::text NOT NULL
);

ALTER TABLE public.tm_import_units ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.tm_import_units_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.tm_imports (
    id bigint NOT NULL,
    tm_id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    file_name text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    total_units integer DEFAULT 0 NOT NULL,
    imported integer DEFAULT 0 NOT NULL,
    skipped integer DEFAULT 0 NOT NULL,
    error_message text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    breakdown jsonb DEFAULT '{}'::jsonb NOT NULL,
    on_conflict text DEFAULT 'both'::text NOT NULL,
    CONSTRAINT tm_imports_on_conflict_check CHECK ((on_conflict = ANY (ARRAY['newest'::text, 'existing'::text, 'both'::text, 'review'::text])))
);

ALTER TABLE public.tm_imports ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.tm_imports_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.tm_index_outbox (
    seq bigint NOT NULL,
    entry_id bigint NOT NULL,
    tm_id bigint NOT NULL,
    op text NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    written_at timestamp with time zone,
    CONSTRAINT tm_index_outbox_op_check CHECK ((op = ANY (ARRAY['upsert'::text, 'delete'::text])))
);

ALTER TABLE public.tm_index_outbox ALTER COLUMN seq ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.tm_index_outbox_seq_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.tm_index_state (
    id boolean DEFAULT true NOT NULL,
    db_id uuid DEFAULT gen_random_uuid() NOT NULL,
    backfill_index text DEFAULT ''::text NOT NULL,
    backfill_after bigint DEFAULT 0 NOT NULL,
    CONSTRAINT tm_index_state_id_check CHECK (id)
);

CREATE TABLE public.tm_profiles (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    settings_profile_id bigint NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    created_by bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone
);

ALTER TABLE public.tm_profiles ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.tm_profiles_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.tracker_client_state (
    id boolean DEFAULT true NOT NULL,
    events_after bigint DEFAULT 0 NOT NULL,
    refused_key_sha256 bytea,
    refused_code text,
    refused_at timestamp with time zone,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT tracker_client_state_events_after_check CHECK ((events_after >= 0)),
    CONSTRAINT tracker_client_state_id_check CHECK (id),
    CONSTRAINT tracker_client_state_refused_code_check CHECK ((char_length(refused_code) <= 40))
);

CREATE TABLE public.tracker_event_receipts (
    event_id bigint NOT NULL,
    received_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE public.tracker_outbox (
    id bigint NOT NULL,
    kind text NOT NULL,
    tenant_id bigint NOT NULL,
    user_id bigint,
    role text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    CONSTRAINT tracker_outbox_check CHECK (((kind = 'org_deleted'::text) = (user_id IS NULL))),
    CONSTRAINT tracker_outbox_check1 CHECK (((kind = 'member_role'::text) = (role IS NOT NULL))),
    CONSTRAINT tracker_outbox_kind_check CHECK ((kind = ANY (ARRAY['member_role'::text, 'member_removed'::text, 'org_deleted'::text])))
);

CREATE SEQUENCE public.tracker_outbox_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

ALTER SEQUENCE public.tracker_outbox_id_seq OWNED BY public.tracker_outbox.id;

CREATE TABLE public.translation_history (
    id bigint NOT NULL,
    translation_id bigint NOT NULL,
    kind public.translation_history_kind NOT NULL,
    text text,
    rich_text text,
    created_by bigint,
    tm_id bigint,
    tm_entry_id bigint,
    mt_engine_id bigint,
    tm_match_percent smallint,
    edit_distance integer,
    job_step_assignment_id bigint,
    details jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    editing_time_ms bigint,
    ai_engine_id bigint,
    tenant_id bigint,
    vendor_tenant_id bigint,
    CONSTRAINT translation_history_editing_time_ms_check CHECK (((editing_time_ms IS NULL) OR (editing_time_ms >= 0))),
    CONSTRAINT translation_history_tenant_id_not_null CHECK ((tenant_id IS NOT NULL)),
    CONSTRAINT translation_history_tm_match_percent_check CHECK (((tm_match_percent IS NULL) OR ((tm_match_percent >= 0) AND (tm_match_percent <= 101))))
);

ALTER TABLE public.translation_history ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.translation_history_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.translation_holds (
    translation_id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    job_id bigint NOT NULL,
    user_id bigint NOT NULL,
    tab_id text NOT NULL,
    acquired_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    vendor_tenant_id bigint
);

ALTER TABLE public.tm_collections ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.translation_memories_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.translation_memory (
    id bigint NOT NULL,
    source_language text NOT NULL,
    target_language text NOT NULL,
    source_text text NOT NULL,
    target_text text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    tm_id bigint NOT NULL,
    source_hash text DEFAULT ''::text NOT NULL,
    target_hash text DEFAULT ''::text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by text DEFAULT ''::text NOT NULL,
    updated_by text DEFAULT ''::text NOT NULL,
    tu_id text DEFAULT ''::text NOT NULL,
    usage_count integer DEFAULT 0 NOT NULL,
    source_rich_text text,
    target_rich_text text,
    prev_source_hash text,
    next_source_hash text,
    status public.tm_entry_status DEFAULT 'confirmed'::public.tm_entry_status NOT NULL,
    project_id bigint,
    origin public.tm_entry_origin DEFAULT 'import'::public.tm_entry_origin NOT NULL
);

CREATE TABLE public.translation_memory_history (
    id bigint NOT NULL,
    entry_id bigint NOT NULL,
    source_text text NOT NULL,
    target_text text NOT NULL,
    source_rich_text text,
    target_rich_text text,
    changed_by_user_id bigint,
    change_reason text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

ALTER TABLE public.translation_memory_history ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.translation_memory_history_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

ALTER TABLE public.translation_memory ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.translation_memory_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.translation_step_statuses (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    translation_id bigint NOT NULL,
    job_step_assignment_id bigint NOT NULL,
    round integer NOT NULL,
    started_at timestamp with time zone DEFAULT now() NOT NULL,
    start_predict_outcome public.predict_outcome,
    ended_at timestamp with time zone,
    end_reason text,
    status public.translation_status,
    confirmed_via text,
    predict_outcome public.predict_outcome,
    human_edited boolean,
    end_text_md5 text,
    CONSTRAINT translation_step_statuses_end_reason_check CHECK ((end_reason = ANY (ARRAY['completed'::text, 'rejected'::text])))
);

CREATE SEQUENCE public.translation_step_statuses_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

ALTER SEQUENCE public.translation_step_statuses_id_seq OWNED BY public.translation_step_statuses.id;

CREATE TABLE public.translations (
    id bigint NOT NULL,
    segment_id bigint NOT NULL,
    target_language text NOT NULL,
    status public.translation_status DEFAULT 'needs_review'::public.translation_status NOT NULL,
    predict_outcome public.predict_outcome,
    active_text text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    editing_time_ms bigint DEFAULT 0 NOT NULL,
    edit_distance integer DEFAULT 0 NOT NULL,
    edited_by bigint,
    locked boolean DEFAULT false NOT NULL,
    active_rich_text text,
    origin public.translation_origin,
    tm_match_percent smallint,
    in_flight_phase public.translation_phase,
    qe_note text,
    confirmed_via text DEFAULT 'user'::text NOT NULL,
    step_edited boolean DEFAULT false NOT NULL,
    status_from_file boolean DEFAULT false NOT NULL,
    origin_edited boolean DEFAULT false NOT NULL,
    match_from_file boolean DEFAULT false NOT NULL,
    tm_placeables_replaced smallint,
    ai_sent_step_id bigint,
    CONSTRAINT translations_confirmed_via_check CHECK ((confirmed_via = ANY (ARRAY['user'::text, 'assistant'::text, 'file_import'::text, 'step'::text]))),
    CONSTRAINT translations_empty_target_has_tags CHECK (((active_text IS NULL) OR (active_text <> ''::text) OR (COALESCE(active_rich_text, ''::text) <> ''::text))),
    CONSTRAINT translations_tm_match_percent_check CHECK (((tm_match_percent IS NULL) OR ((tm_match_percent >= 0) AND (tm_match_percent <= 101))))
);

ALTER TABLE public.translations ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.translations_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.user_appearance (
    user_id bigint NOT NULL,
    light_palette text DEFAULT 'paper'::text NOT NULL,
    dark_palette text DEFAULT 'dim'::text NOT NULL,
    custom_palettes jsonb DEFAULT '[]'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    event_palette text DEFAULT ''::text NOT NULL,
    event_auto boolean DEFAULT true NOT NULL,
    event_auto_off text DEFAULT ''::text NOT NULL
);

CREATE TABLE public.user_language_pairs (
    user_id bigint NOT NULL,
    source_lang text NOT NULL,
    target_lang text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    row_group integer DEFAULT 0 NOT NULL,
    tenant_id bigint NOT NULL
);

CREATE TABLE public.user_recovery_codes (
    id bigint NOT NULL,
    user_id bigint NOT NULL,
    code_hash text NOT NULL,
    used_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

ALTER TABLE public.user_recovery_codes ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.user_recovery_codes_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.users (
    id bigint NOT NULL,
    last_tenant_id bigint,
    email text NOT NULL,
    password_hash text DEFAULT ''::text,
    name text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    deactivated_at timestamp with time zone,
    date_format text,
    time_format text,
    password_changed_at timestamp with time zone,
    email_changed_at timestamp with time zone,
    time_zone text,
    totp_secret_encrypted text,
    totp_pending_secret_encrypted text,
    totp_enabled_at timestamp with time zone,
    totp_last_step bigint DEFAULT 0 NOT NULL,
    totp_failed_attempts integer DEFAULT 0 NOT NULL,
    totp_locked_until timestamp with time zone,
    CONSTRAINT users_date_format_check CHECK ((date_format = ANY (ARRAY['auto'::text, 'dmy'::text, 'mdy'::text, 'ymd'::text]))),
    CONSTRAINT users_time_format_check CHECK ((time_format = ANY (ARRAY['auto'::text, '24h'::text, '12h'::text]))),
    CONSTRAINT users_time_zone_check CHECK (((char_length(time_zone) >= 1) AND (char_length(time_zone) <= 64))),
    CONSTRAINT users_totp_enabled_has_secret CHECK (((totp_enabled_at IS NULL) = (totp_secret_encrypted IS NULL)))
);

ALTER TABLE public.users ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.users_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.workflow_definition_steps (
    id bigint NOT NULL,
    workflow_id bigint NOT NULL,
    step_definition_id bigint NOT NULL,
    step_order integer NOT NULL,
    default_assignee bigint
);

ALTER TABLE public.workflow_definition_steps ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.workflow_definition_steps_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.workflow_step_assignments (
    workflow_step_id bigint NOT NULL,
    target_language text NOT NULL,
    deadline timestamp with time zone
);

CREATE TABLE public.workflow_steps (
    id bigint NOT NULL,
    name text NOT NULL,
    step_order integer DEFAULT 0 NOT NULL,
    role_required text DEFAULT 'member'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    default_assignee bigint,
    settings_profile_id bigint NOT NULL,
    deadline timestamp with time zone,
    step_type text DEFAULT 'human'::text NOT NULL,
    step_definition_id bigint,
    ai_router_id bigint,
    default_vendor_tenant_id bigint,
    language_scope text DEFAULT 'all'::text NOT NULL,
    scope_languages text[] DEFAULT '{}'::text[] NOT NULL,
    scope jsonb NOT NULL,
    CONSTRAINT workflow_steps_ai_no_deadline CHECK (((step_type <> ALL (ARRAY['ai'::text, 'pretranslate'::text])) OR (deadline IS NULL))),
    CONSTRAINT workflow_steps_language_scope_check CHECK ((language_scope = ANY (ARRAY['all'::text, 'only'::text, 'except'::text]))),
    CONSTRAINT workflow_steps_one_default CHECK (((default_assignee IS NULL) OR (default_vendor_tenant_id IS NULL))),
    CONSTRAINT workflow_steps_scope_languages_check CHECK (((language_scope = 'all'::text) = (cardinality(scope_languages) = 0))),
    CONSTRAINT workflow_steps_step_type_check CHECK ((step_type = ANY (ARRAY['human'::text, 'hybrid'::text, 'ai'::text, 'pretranslate'::text])))
);

ALTER TABLE public.workflow_steps ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.workflow_steps_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE public.workflows (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    name text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    system_key text
);

ALTER TABLE public.workflows ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME public.workflows_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

ALTER TABLE ONLY public.email_change_tokens ALTER COLUMN id SET DEFAULT nextval('public.email_change_tokens_id_seq'::regclass);

ALTER TABLE ONLY public.portal_text_usage ALTER COLUMN id SET DEFAULT nextval('public.portal_text_usage_id_seq'::regclass);

ALTER TABLE ONLY public.tracker_outbox ALTER COLUMN id SET DEFAULT nextval('public.tracker_outbox_id_seq'::regclass);

ALTER TABLE ONLY public.translation_step_statuses ALTER COLUMN id SET DEFAULT nextval('public.translation_step_statuses_id_seq'::regclass);

ALTER TABLE ONLY public.ai_connections
    ADD CONSTRAINT ai_connections_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.ai_deployments
    ADD CONSTRAINT ai_deployments_connection_id_name_key UNIQUE (connection_id, name);

ALTER TABLE ONLY public.ai_deployments
    ADD CONSTRAINT ai_deployments_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.ai_engine_rows
    ADD CONSTRAINT ai_engine_rows_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.ai_engines
    ADD CONSTRAINT ai_engines_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.ai_prompt_language_additions
    ADD CONSTRAINT ai_prompt_language_additions_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.ai_prompts
    ADD CONSTRAINT ai_prompts_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.ai_prompts
    ADD CONSTRAINT ai_prompts_tenant_id_name_key UNIQUE (tenant_id, name);

ALTER TABLE ONLY public.ai_vendors
    ADD CONSTRAINT ai_providers_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.ai_vendors
    ADD CONSTRAINT ai_providers_tenant_id_provider_key UNIQUE (tenant_id, provider);

ALTER TABLE ONLY public.ai_router_rules
    ADD CONSTRAINT ai_router_rules_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.ai_router_rules
    ADD CONSTRAINT ai_router_rules_router_id_target_lang_key UNIQUE (router_id, target_lang);

ALTER TABLE ONLY public.ai_routers
    ADD CONSTRAINT ai_routers_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.ai_usage_events
    ADD CONSTRAINT ai_usage_events_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.ai_vendor_tokens
    ADD CONSTRAINT ai_vendor_tokens_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.ai_vendor_tokens
    ADD CONSTRAINT ai_vendor_tokens_vendor_purpose_name_key UNIQUE (vendor_id, purpose, name);

ALTER TABLE ONLY public.analyses
    ADD CONSTRAINT analyses_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.analysis_weights
    ADD CONSTRAINT analysis_weights_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.analysis_weights
    ADD CONSTRAINT analysis_weights_tenant_id_band_key UNIQUE (tenant_id, band);

ALTER TABLE ONLY public.api_tokens
    ADD CONSTRAINT api_tokens_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.api_tokens
    ADD CONSTRAINT api_tokens_token_hash_key UNIQUE (token_hash);

ALTER TABLE ONLY public.app_store_access_history
    ADD CONSTRAINT app_store_access_history_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.app_store_connection
    ADD CONSTRAINT app_store_connection_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.app_store_usage_daily
    ADD CONSTRAINT app_store_usage_daily_pkey PRIMARY KEY (day, tenant_id);

ALTER TABLE ONLY public.attach_batch_files
    ADD CONSTRAINT attach_batch_files_batch_id_position_key UNIQUE (batch_id, "position");

ALTER TABLE ONLY public.attach_batch_files
    ADD CONSTRAINT attach_batch_files_batch_id_upload_id_key UNIQUE (batch_id, upload_id);

ALTER TABLE ONLY public.attach_batch_files
    ADD CONSTRAINT attach_batch_files_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.attach_batches
    ADD CONSTRAINT attach_batches_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.chat_conversations
    ADD CONSTRAINT chat_conversations_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.chat_messages
    ADD CONSTRAINT chat_messages_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.chat_upload_blob_purges
    ADD CONSTRAINT chat_upload_blob_purges_pkey PRIMARY KEY (storage_key);

ALTER TABLE ONLY public.chat_uploads
    ADD CONSTRAINT chat_uploads_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.cms_connections
    ADD CONSTRAINT cms_connections_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.cms_deliveries
    ADD CONSTRAINT cms_deliveries_job_id_key UNIQUE (job_id);

ALTER TABLE ONLY public.cms_deliveries
    ADD CONSTRAINT cms_deliveries_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.cms_files
    ADD CONSTRAINT cms_files_pkey PRIMARY KEY (file_id);

ALTER TABLE ONLY public.cms_items
    ADD CONSTRAINT cms_items_connection_id_external_id_key UNIQUE (connection_id, external_id);

ALTER TABLE ONLY public.cms_items
    ADD CONSTRAINT cms_items_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.cms_runs
    ADD CONSTRAINT cms_runs_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.cost_rates
    ADD CONSTRAINT cost_rates_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.customers
    ADD CONSTRAINT customers_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.dashboard_charts
    ADD CONSTRAINT dashboard_charts_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.dashboard_charts
    ADD CONSTRAINT dashboard_charts_share_token_key UNIQUE (share_token);

ALTER TABLE ONLY public.dashboards
    ADD CONSTRAINT dashboards_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.demo_workspace_items
    ADD CONSTRAINT demo_workspace_items_pkey PRIMARY KEY (tenant_id, entity_type, entity_id);

ALTER TABLE ONLY public.email_change_tokens
    ADD CONSTRAINT email_change_tokens_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.email_change_tokens
    ADD CONSTRAINT email_change_tokens_token_hash_key UNIQUE (token_hash);

ALTER TABLE ONLY public.extension_policies
    ADD CONSTRAINT extension_policies_pkey PRIMARY KEY (tenant_id);

ALTER TABLE ONLY public.extensions
    ADD CONSTRAINT extensions_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.files
    ADD CONSTRAINT files_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.filter_builtin_profiles
    ADD CONSTRAINT filter_builtin_profiles_builtin_key_key UNIQUE (builtin_key);

ALTER TABLE ONLY public.filter_builtin_profiles
    ADD CONSTRAINT filter_builtin_profiles_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.filter_profile_defaults
    ADD CONSTRAINT filter_profile_defaults_pkey PRIMARY KEY (tenant_id, format);

ALTER TABLE ONLY public.filter_profiles
    ADD CONSTRAINT filter_profiles_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.first_run_setup_done
    ADD CONSTRAINT first_run_setup_done_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.get_started_member
    ADD CONSTRAINT get_started_member_pkey PRIMARY KEY (tenant_id, user_id);

ALTER TABLE ONLY public.get_started_org
    ADD CONSTRAINT get_started_org_pkey PRIMARY KEY (tenant_id);

ALTER TABLE ONLY public.hosted_papers_acceptances
    ADD CONSTRAINT hosted_papers_acceptances_pkey PRIMARY KEY (tenant_id);

ALTER TABLE ONLY public.invites
    ADD CONSTRAINT invites_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.invites
    ADD CONSTRAINT invites_token_key UNIQUE (token);

ALTER TABLE ONLY public.job_analysis
    ADD CONSTRAINT job_analysis_natural_key UNIQUE (analysis_id, job_id, target_language);

ALTER TABLE ONLY public.job_analysis
    ADD CONSTRAINT job_analysis_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.job_run_outcomes
    ADD CONSTRAINT job_run_outcomes_pkey PRIMARY KEY (job_id);

ALTER TABLE ONLY public.job_step_assignments
    ADD CONSTRAINT job_step_assignments_job_id_workflow_step_id_key UNIQUE (job_id, workflow_step_id);

ALTER TABLE ONLY public.job_step_assignments
    ADD CONSTRAINT job_step_assignments_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.job_step_parts
    ADD CONSTRAINT job_step_parts_job_step_assignment_id_start_position_key UNIQUE (job_step_assignment_id, start_position) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE ONLY public.job_step_parts
    ADD CONSTRAINT job_step_parts_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.job_timings
    ADD CONSTRAINT job_timings_pkey PRIMARY KEY (job_id);

ALTER TABLE ONLY public.job_translation_stats_pending
    ADD CONSTRAINT job_translation_stats_pending_pkey PRIMARY KEY (file_id, target_language);

ALTER TABLE ONLY public.job_waits
    ADD CONSTRAINT job_waits_pkey PRIMARY KEY (job_id);

ALTER TABLE ONLY public.jobs
    ADD CONSTRAINT jobs_file_id_target_language_key UNIQUE (file_id, target_language);

ALTER TABLE ONLY public.jobs
    ADD CONSTRAINT jobs_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.label_definitions
    ADD CONSTRAINT label_definitions_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.label_values
    ADD CONSTRAINT label_values_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.languages
    ADD CONSTRAINT languages_pkey PRIMARY KEY (code);

ALTER TABLE ONLY public.mcp_tool_calls
    ADD CONSTRAINT mcp_tool_calls_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.memberships
    ADD CONSTRAINT memberships_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.memberships
    ADD CONSTRAINT memberships_user_id_tenant_id_key UNIQUE (user_id, tenant_id);

ALTER TABLE ONLY public.mt_engines
    ADD CONSTRAINT mt_engines_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.mt_router_rules
    ADD CONSTRAINT mt_router_rules_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.mt_router_rules
    ADD CONSTRAINT mt_router_rules_router_id_target_lang_key UNIQUE (router_id, target_lang);

ALTER TABLE ONLY public.mt_routers
    ADD CONSTRAINT mt_routers_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.notification_preferences
    ADD CONSTRAINT notification_preferences_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.notification_preferences
    ADD CONSTRAINT notification_preferences_user_id_key UNIQUE (user_id);

ALTER TABLE ONLY public.notifications
    ADD CONSTRAINT notifications_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.oauth_auth_codes
    ADD CONSTRAINT oauth_auth_codes_pkey PRIMARY KEY (code_hash);

ALTER TABLE ONLY public.oauth_clients
    ADD CONSTRAINT oauth_clients_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.oauth_tokens
    ADD CONSTRAINT oauth_tokens_access_token_hash_key UNIQUE (access_token_hash);

ALTER TABLE ONLY public.oauth_tokens
    ADD CONSTRAINT oauth_tokens_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.oauth_tokens
    ADD CONSTRAINT oauth_tokens_refresh_token_hash_key UNIQUE (refresh_token_hash);

ALTER TABLE ONLY public.org_notification_rules
    ADD CONSTRAINT org_notification_rules_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.org_notification_rules
    ADD CONSTRAINT org_notification_rules_tenant_id_key UNIQUE (tenant_id);

ALTER TABLE ONLY public.password_reset_tokens
    ADD CONSTRAINT password_reset_tokens_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.password_reset_tokens
    ADD CONSTRAINT password_reset_tokens_token_hash_key UNIQUE (token_hash);

ALTER TABLE ONLY public.pinned_charts
    ADD CONSTRAINT pinned_charts_pkey PRIMARY KEY (user_id, chart_id);

ALTER TABLE ONLY public.pinned_dashboards
    ADD CONSTRAINT pinned_dashboards_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.portal_org_setups
    ADD CONSTRAINT portal_org_setups_pkey PRIMARY KEY (tenant_id, template_id);

ALTER TABLE ONLY public.portal_text_usage
    ADD CONSTRAINT portal_text_usage_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.portal_user_prefs
    ADD CONSTRAINT portal_user_prefs_pkey PRIMARY KEY (tenant_id, user_id);

ALTER TABLE ONLY public.project_events
    ADD CONSTRAINT project_events_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.project_labels
    ADD CONSTRAINT project_labels_pkey PRIMARY KEY (project_id, label_definition_id);

ALTER TABLE ONLY public.projects
    ADD CONSTRAINT projects_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.qa_profiles
    ADD CONSTRAINT qa_profiles_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.qa_results
    ADD CONSTRAINT qa_results_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.qa_results
    ADD CONSTRAINT qa_results_translation_id_check_type_key UNIQUE (translation_id, check_type);

ALTER TABLE ONLY public.qa_rules
    ADD CONSTRAINT qa_rules_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.segment_comments
    ADD CONSTRAINT segment_comments_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.segmentation_builtin_profiles
    ADD CONSTRAINT segmentation_builtin_profiles_builtin_key_key UNIQUE (builtin_key);

ALTER TABLE ONLY public.segmentation_builtin_profiles
    ADD CONSTRAINT segmentation_builtin_profiles_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.segmentation_profiles
    ADD CONSTRAINT segmentation_profiles_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.segments
    ADD CONSTRAINT segments_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.server_extensions
    ADD CONSTRAINT server_extensions_pkey PRIMARY KEY (ext_id);

ALTER TABLE ONLY public.settings_profile_filter_profiles
    ADD CONSTRAINT settings_profile_filter_profiles_pkey PRIMARY KEY (settings_profile_id, format);

ALTER TABLE ONLY public.settings_profiles
    ADD CONSTRAINT settings_profiles_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.settings_terminology_assignments
    ADD CONSTRAINT settings_terminology_assignme_settings_profile_id_term_base_key UNIQUE (settings_profile_id, term_base_id, source_language, target_language);

ALTER TABLE ONLY public.settings_terminology_assignments
    ADD CONSTRAINT settings_terminology_assignments_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.settings_tm_assignments
    ADD CONSTRAINT settings_tm_assignments_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.settings_tm_assignments
    ADD CONSTRAINT settings_tm_assignments_profile_tm_key UNIQUE (settings_profile_id, tm_id);

ALTER TABLE ONLY public.shared_org_access
    ADD CONSTRAINT shared_org_access_pkey PRIMARY KEY (tenant_id);

ALTER TABLE ONLY public.shared_org_terms
    ADD CONSTRAINT shared_org_terms_pkey PRIMARY KEY (tenant_id);

ALTER TABLE ONLY public.shared_trial_waiting
    ADD CONSTRAINT shared_trial_waiting_pkey PRIMARY KEY (tenant_id);

ALTER TABLE ONLY public.sign_in_rules
    ADD CONSTRAINT sign_in_rules_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.spellcheck_dictionary
    ADD CONSTRAINT spellcheck_dictionary_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.spellcheck_dictionary
    ADD CONSTRAINT spellcheck_dictionary_project_id_language_word_key UNIQUE (project_id, language, word);

ALTER TABLE ONLY public.step_definitions
    ADD CONSTRAINT step_definitions_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.store_terms_acceptances
    ADD CONSTRAINT store_terms_acceptances_pkey PRIMARY KEY (tenant_id);

ALTER TABLE ONLY public.store_terms_signin_required
    ADD CONSTRAINT store_terms_signin_required_pkey PRIMARY KEY (tenant_id);

ALTER TABLE ONLY public.task_view_members
    ADD CONSTRAINT task_view_members_job_step_assignment_id_key UNIQUE (job_step_assignment_id);

ALTER TABLE ONLY public.task_view_members
    ADD CONSTRAINT task_view_members_pkey PRIMARY KEY (task_view_id, job_step_assignment_id);

ALTER TABLE ONLY public.task_view_progress
    ADD CONSTRAINT task_view_progress_pkey PRIMARY KEY (job_step_assignment_id, task_view_task_id);

ALTER TABLE ONLY public.task_view_rows
    ADD CONSTRAINT task_view_rows_pkey PRIMARY KEY (job_step_assignment_id, "position");

ALTER TABLE ONLY public.task_view_snapshots
    ADD CONSTRAINT task_view_snapshots_pkey PRIMARY KEY (task_view_id, translation_id);

ALTER TABLE ONLY public.task_view_tasks
    ADD CONSTRAINT task_view_tasks_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.task_view_tasks
    ADD CONSTRAINT task_view_tasks_task_view_id_task_order_key UNIQUE (task_view_id, task_order);

ALTER TABLE ONLY public.task_views
    ADD CONSTRAINT task_views_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.template_labels
    ADD CONSTRAINT template_labels_pkey PRIMARY KEY (template_id, label_definition_id);

ALTER TABLE ONLY public.templates
    ADD CONSTRAINT templates_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.tenant_delete_people
    ADD CONSTRAINT tenant_delete_people_pkey PRIMARY KEY (tenant_id, user_id);

ALTER TABLE ONLY public.tenants
    ADD CONSTRAINT tenants_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.term_bases
    ADD CONSTRAINT term_bases_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.term_concept
    ADD CONSTRAINT term_concept_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.term
    ADD CONSTRAINT term_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.tm_import_conflicts
    ADD CONSTRAINT tm_import_conflicts_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.tm_import_units
    ADD CONSTRAINT tm_import_units_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.tm_imports
    ADD CONSTRAINT tm_imports_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.tm_index_outbox
    ADD CONSTRAINT tm_index_outbox_pkey PRIMARY KEY (seq);

ALTER TABLE ONLY public.tm_index_state
    ADD CONSTRAINT tm_index_state_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.tm_profiles
    ADD CONSTRAINT tm_profiles_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.tm_profiles
    ADD CONSTRAINT tm_profiles_settings_profile_id_key UNIQUE (settings_profile_id);

ALTER TABLE ONLY public.tracker_client_state
    ADD CONSTRAINT tracker_client_state_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.tracker_event_receipts
    ADD CONSTRAINT tracker_event_receipts_pkey PRIMARY KEY (event_id);

ALTER TABLE ONLY public.tracker_outbox
    ADD CONSTRAINT tracker_outbox_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.translation_history
    ADD CONSTRAINT translation_history_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.translation_holds
    ADD CONSTRAINT translation_holds_pkey PRIMARY KEY (translation_id);

ALTER TABLE ONLY public.tm_collections
    ADD CONSTRAINT translation_memories_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.translation_memory_history
    ADD CONSTRAINT translation_memory_history_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.translation_memory
    ADD CONSTRAINT translation_memory_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.translation_step_statuses
    ADD CONSTRAINT translation_step_statuses_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.translation_step_statuses
    ADD CONSTRAINT translation_step_statuses_translation_id_job_step_assignmen_key UNIQUE (translation_id, job_step_assignment_id, round);

ALTER TABLE ONLY public.translations
    ADD CONSTRAINT translations_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.translations
    ADD CONSTRAINT translations_segment_id_target_language_key UNIQUE (segment_id, target_language);

ALTER TABLE ONLY public.user_appearance
    ADD CONSTRAINT user_appearance_pkey PRIMARY KEY (user_id);

ALTER TABLE ONLY public.user_language_pairs
    ADD CONSTRAINT user_language_pairs_pkey PRIMARY KEY (tenant_id, user_id, source_lang, target_lang);

ALTER TABLE ONLY public.user_recovery_codes
    ADD CONSTRAINT user_recovery_codes_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_email_key UNIQUE (email);

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.workflow_definition_steps
    ADD CONSTRAINT workflow_definition_steps_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.workflow_definition_steps
    ADD CONSTRAINT workflow_definition_steps_workflow_id_step_order_key UNIQUE (workflow_id, step_order);

ALTER TABLE ONLY public.workflow_step_assignments
    ADD CONSTRAINT workflow_step_assignments_pkey PRIMARY KEY (workflow_step_id, target_language);

ALTER TABLE ONLY public.workflow_steps
    ADD CONSTRAINT workflow_steps_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.workflows
    ADD CONSTRAINT workflows_pkey PRIMARY KEY (id);

CREATE INDEX analyses_job_ids_gin_idx ON public.analyses USING gin (job_ids);

CREATE INDEX analyses_project_idx ON public.analyses USING btree (project_id, created_at DESC);

CREATE INDEX analyses_status_idx ON public.analyses USING btree (status) WHERE (status = ANY (ARRAY['pending'::public.analysis_status, 'running'::public.analysis_status]));

CREATE INDEX analyses_tenant_idx ON public.analyses USING btree (tenant_id, created_at DESC);

CREATE INDEX analyses_vendor_project_idx ON public.analyses USING btree (vendor_tenant_id, project_id) WHERE (vendor_tenant_id IS NOT NULL);

CREATE INDEX app_store_access_history_latest ON public.app_store_access_history USING btree (instance_id, id DESC);

CREATE INDEX app_store_usage_daily_tenant_day ON public.app_store_usage_daily USING btree (tenant_id, day);

CREATE INDEX attach_batches_finished ON public.attach_batches USING btree (finished_at) WHERE (finished_at IS NOT NULL);

CREATE INDEX attach_batches_open ON public.attach_batches USING btree (updated_at) WHERE (status = ANY (ARRAY['queued'::text, 'running'::text]));

CREATE INDEX chat_uploads_expires_at_idx ON public.chat_uploads USING btree (expires_at);

CREATE INDEX chat_uploads_owner_idx ON public.chat_uploads USING btree (tenant_id, user_id, created_at DESC);

CREATE INDEX cms_connections_due ON public.cms_connections USING btree (next_sync_at) WHERE ((deleted_at IS NULL) AND (next_sync_at IS NOT NULL));

CREATE UNIQUE INDEX cms_connections_tenant_name_live ON public.cms_connections USING btree (tenant_id, lower(name)) WHERE (deleted_at IS NULL);

CREATE INDEX cms_deliveries_due_by_connection ON public.cms_deliveries USING btree (connection_id, next_attempt_at) WHERE (status = 'pending'::text);

CREATE INDEX cms_deliveries_pending_group ON public.cms_deliveries USING btree (project_id, target_language) WHERE (status = 'pending'::text);

CREATE INDEX cms_files_project ON public.cms_files USING btree (project_id);

CREATE INDEX cms_runs_connection ON public.cms_runs USING btree (connection_id, id DESC);

CREATE INDEX cms_runs_running ON public.cms_runs USING btree (started_at) WHERE (status = 'running'::text);

CREATE UNIQUE INDEX cost_rates_org_unique ON public.cost_rates USING btree (tenant_id, source_language, target_language) WHERE (user_id IS NULL);

CREATE INDEX cost_rates_user_id_idx ON public.cost_rates USING btree (user_id) WHERE (user_id IS NOT NULL);

CREATE UNIQUE INDEX cost_rates_user_unique ON public.cost_rates USING btree (tenant_id, user_id, source_language, target_language) WHERE (user_id IS NOT NULL);

CREATE INDEX email_change_tokens_user_id_idx ON public.email_change_tokens USING btree (user_id);

CREATE UNIQUE INDEX extensions_tenant_ext_live ON public.extensions USING btree (tenant_id, ext_id) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX filter_profiles_name_idx ON public.filter_profiles USING btree (tenant_id, format, lower(name)) WHERE (deleted_at IS NULL);

CREATE INDEX idx_ai_connections_vendor ON public.ai_connections USING btree (vendor_id);

CREATE INDEX idx_ai_engine_rows_engine ON public.ai_engine_rows USING btree (engine_id);

CREATE INDEX idx_ai_engine_rows_system_prompt ON public.ai_engine_rows USING btree (system_prompt_id);

CREATE INDEX idx_ai_engine_rows_token ON public.ai_engine_rows USING btree (token_id);

CREATE INDEX idx_ai_engines_tenant ON public.ai_engines USING btree (tenant_id);

CREATE INDEX idx_ai_prompt_lang_additions_prompt ON public.ai_prompt_language_additions USING btree (prompt_id, "position");

CREATE INDEX idx_ai_prompts_tenant ON public.ai_prompts USING btree (tenant_id);

CREATE INDEX idx_ai_router_rules_engine ON public.ai_router_rules USING btree (engine_id);

CREATE INDEX idx_ai_routers_default_engine ON public.ai_routers USING btree (default_engine_id);

CREATE INDEX idx_ai_routers_tenant ON public.ai_routers USING btree (tenant_id) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX idx_ai_routers_tenant_name ON public.ai_routers USING btree (tenant_id, lower(name)) WHERE (deleted_at IS NULL);

CREATE INDEX idx_ai_usage_events_ai_engine ON public.ai_usage_events USING btree (ai_engine_id) WHERE (ai_engine_id IS NOT NULL);

CREATE INDEX idx_ai_usage_events_job ON public.ai_usage_events USING btree (job_id) WHERE (job_id IS NOT NULL);

CREATE INDEX idx_ai_usage_events_project ON public.ai_usage_events USING btree (project_id, created_at);

CREATE INDEX idx_ai_usage_events_tenant_time ON public.ai_usage_events USING btree (tenant_id, created_at);

CREATE INDEX idx_ai_vendor_tokens_connection ON public.ai_vendor_tokens USING btree (connection_id);

CREATE INDEX idx_ai_vendor_tokens_vendor ON public.ai_vendor_tokens USING btree (vendor_id);

CREATE INDEX idx_api_tokens_hash_active ON public.api_tokens USING btree (token_hash) WHERE (revoked_at IS NULL);

CREATE INDEX idx_api_tokens_tenant ON public.api_tokens USING btree (tenant_id);

CREATE INDEX idx_api_tokens_user_tenant ON public.api_tokens USING btree (user_id, tenant_id);

CREATE UNIQUE INDEX idx_assignee_domain_limits_user ON public.assignee_domain_limits USING btree (tenant_id, user_id, label_value_id) WHERE (user_id IS NOT NULL);

CREATE INDEX idx_assignee_domain_limits_value ON public.assignee_domain_limits USING btree (label_value_id);

CREATE UNIQUE INDEX idx_assignee_domain_limits_vendor ON public.assignee_domain_limits USING btree (tenant_id, vendor_tenant_id, label_value_id) WHERE (vendor_tenant_id IS NOT NULL);

CREATE INDEX idx_assignee_domain_limits_vendor_org ON public.assignee_domain_limits USING btree (vendor_tenant_id) WHERE (vendor_tenant_id IS NOT NULL);

CREATE INDEX idx_assignee_step_limits_definition ON public.assignee_step_limits USING btree (step_definition_id);

CREATE UNIQUE INDEX idx_assignee_step_limits_user ON public.assignee_step_limits USING btree (tenant_id, user_id, step_definition_id) WHERE (user_id IS NOT NULL);

CREATE UNIQUE INDEX idx_assignee_step_limits_vendor ON public.assignee_step_limits USING btree (tenant_id, vendor_tenant_id, step_definition_id) WHERE (vendor_tenant_id IS NOT NULL);

CREATE INDEX idx_assignee_step_limits_vendor_org ON public.assignee_step_limits USING btree (vendor_tenant_id) WHERE (vendor_tenant_id IS NOT NULL);

CREATE INDEX idx_chat_conversations_tenant_user ON public.chat_conversations USING btree (tenant_id, user_id, updated_at DESC);

CREATE INDEX idx_chat_messages_conversation ON public.chat_messages USING btree (conversation_id, id);

CREATE INDEX idx_customers_tenant ON public.customers USING btree (tenant_id) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX idx_customers_tenant_name ON public.customers USING btree (tenant_id, lower(name)) WHERE (deleted_at IS NULL);

CREATE INDEX idx_dashboard_charts_dashboard ON public.dashboard_charts USING btree (dashboard_id, "position", id);

CREATE INDEX idx_dashboard_charts_share_token ON public.dashboard_charts USING btree (share_token) WHERE (share_token IS NOT NULL);

CREATE UNIQUE INDEX idx_dashboards_owner_name ON public.dashboards USING btree (tenant_id, owner_id, name) WHERE ((owner_id IS NOT NULL) AND (deleted_at IS NULL));

CREATE UNIQUE INDEX idx_dashboards_shared_name ON public.dashboards USING btree (tenant_id, name) WHERE ((owner_id IS NULL) AND (deleted_at IS NULL));

CREATE INDEX idx_dashboards_tenant_owner ON public.dashboards USING btree (tenant_id, owner_id);

CREATE INDEX idx_dashboards_tenant_position ON public.dashboards USING btree (tenant_id, owner_id, "position");

CREATE INDEX idx_files_project_size ON public.files USING btree (project_id) INCLUDE (size_bytes);

CREATE INDEX idx_invites_email ON public.invites USING btree (email);

CREATE INDEX idx_invites_tenant ON public.invites USING btree (tenant_id);

CREATE INDEX idx_job_step_assignments_job ON public.job_step_assignments USING btree (job_id, status);

CREATE INDEX idx_job_step_assignments_step_status ON public.job_step_assignments USING btree (workflow_step_id, status);

CREATE INDEX idx_job_step_assignments_user ON public.job_step_assignments USING btree (assigned_to, status);

CREATE INDEX idx_job_step_parts_user ON public.job_step_parts USING btree (assigned_to, status);

CREATE INDEX idx_job_translation_stats_job ON public.job_translation_stats USING btree (file_id, target_language);

CREATE INDEX idx_job_waits_tenant ON public.job_waits USING btree (tenant_id, created_at);

CREATE INDEX idx_jobs_current_step_id ON public.jobs USING btree (current_step_id) WHERE (current_step_id IS NOT NULL);

CREATE INDEX idx_jobs_file_id ON public.jobs USING btree (file_id);

CREATE INDEX idx_jobs_running_updated ON public.jobs USING btree (updated_at) WHERE ((status = ANY (ARRAY['queued'::text, 'in_progress'::text])) AND (lower(COALESCE(current_step, ''::text)) !~~ '%complete'::text));

CREATE INDEX idx_jsa_deadline ON public.job_step_assignments USING btree (deadline) WHERE (deadline IS NOT NULL);

CREATE INDEX idx_jsa_reached ON public.job_step_assignments USING btree (workflow_step_id) INCLUDE (job_id) WHERE ((status <> 'pending'::text) OR (round > 0));

CREATE INDEX idx_jsa_vendor ON public.job_step_assignments USING btree (vendor_tenant_id, status) WHERE (vendor_tenant_id IS NOT NULL);

CREATE INDEX idx_jsa_vendor_deadline ON public.job_step_assignments USING btree (vendor_deadline) WHERE (vendor_deadline IS NOT NULL);

CREATE INDEX idx_jsa_vendor_ready ON public.job_step_assignments USING btree (vendor_tenant_id) WHERE (vendor_ready_at IS NOT NULL);

CREATE INDEX idx_jsa_vendor_returned ON public.job_step_assignments USING btree (vendor_tenant_id) WHERE (vendor_returned_at IS NOT NULL);

CREATE INDEX idx_jsa_vendor_unanswered ON public.job_step_assignments USING btree (vendor_tenant_id) WHERE (vendor_answer = ANY (ARRAY['waiting'::text, 'proposed'::text]));

CREATE INDEX idx_label_definitions_tenant ON public.label_definitions USING btree (tenant_id) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX idx_label_definitions_tenant_name ON public.label_definitions USING btree (tenant_id, lower(name)) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX idx_label_definitions_tenant_system_key ON public.label_definitions USING btree (tenant_id, system_key) WHERE ((system_key IS NOT NULL) AND (deleted_at IS NULL));

CREATE INDEX idx_label_values_definition ON public.label_values USING btree (label_definition_id) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX idx_label_values_definition_value ON public.label_values USING btree (label_definition_id, lower(value)) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX idx_label_values_id_definition ON public.label_values USING btree (id, label_definition_id);

CREATE INDEX idx_mcp_tool_calls_tenant_created ON public.mcp_tool_calls USING btree (tenant_id, created_at DESC);

CREATE INDEX idx_memberships_active_since ON public.memberships USING btree (last_active_at) WHERE (disabled_at IS NULL);

CREATE INDEX idx_memberships_tenant ON public.memberships USING btree (tenant_id);

CREATE INDEX idx_memberships_user ON public.memberships USING btree (user_id);

CREATE INDEX idx_mt_engines_tenant ON public.mt_engines USING btree (tenant_id);

CREATE INDEX idx_mt_engines_token ON public.mt_engines USING btree (token_id) WHERE (token_id IS NOT NULL);

CREATE INDEX idx_mt_router_rules_ai_engine ON public.mt_router_rules USING btree (ai_engine_id);

CREATE INDEX idx_mt_router_rules_mt_engine ON public.mt_router_rules USING btree (mt_engine_id);

CREATE INDEX idx_mt_routers_default_ai_engine ON public.mt_routers USING btree (default_ai_engine_id);

CREATE INDEX idx_mt_routers_default_mt_engine ON public.mt_routers USING btree (default_mt_engine_id);

CREATE INDEX idx_mt_routers_tenant ON public.mt_routers USING btree (tenant_id) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX idx_mt_routers_tenant_name ON public.mt_routers USING btree (tenant_id, lower(name)) WHERE (deleted_at IS NULL);

CREATE INDEX idx_notifications_deadline_dedup ON public.notifications USING btree (reference_id, created_at DESC) WHERE ((event_type = 'deadline'::text) AND (reference_type = 'job'::text));

CREATE INDEX idx_notifications_reference ON public.notifications USING btree (reference_type, reference_id);

CREATE INDEX idx_notifications_user_created ON public.notifications USING btree (user_id, created_at DESC);

CREATE INDEX idx_notifications_user_tenant_id ON public.notifications USING btree (user_id, tenant_id, id DESC);

CREATE INDEX idx_notifications_user_tenant_unread_id ON public.notifications USING btree (user_id, tenant_id, id DESC) WHERE (read = false);

CREATE INDEX idx_notifications_user_unread ON public.notifications USING btree (user_id, read) WHERE (read = false);

CREATE INDEX idx_oauth_auth_codes_expiry ON public.oauth_auth_codes USING btree (expires_at);

CREATE INDEX idx_oauth_tokens_family ON public.oauth_tokens USING btree (family_id);

CREATE INDEX idx_oauth_tokens_user ON public.oauth_tokens USING btree (user_id, tenant_id);

CREATE INDEX idx_password_reset_tokens_user ON public.password_reset_tokens USING btree (user_id);

CREATE INDEX idx_pinned_charts_dashboard ON public.pinned_charts USING btree (pinned_dashboard_id, "position");

CREATE UNIQUE INDEX idx_pinned_dashboards_source ON public.pinned_dashboards USING btree (tenant_id, user_id, source_dashboard_id) WHERE ((deleted_at IS NULL) AND (source_dashboard_id IS NOT NULL));

CREATE INDEX idx_pinned_dashboards_user ON public.pinned_dashboards USING btree (tenant_id, user_id, "position") WHERE (deleted_at IS NULL);

CREATE INDEX idx_portal_text_usage_tenant_created ON public.portal_text_usage USING btree (tenant_id, created_at);

CREATE INDEX idx_project_events_project ON public.project_events USING btree (project_id, id DESC);

CREATE INDEX idx_project_labels_value ON public.project_labels USING btree (label_value_id);

CREATE INDEX idx_projects_deadline ON public.projects USING btree (deadline) WHERE (deadline IS NOT NULL);

CREATE INDEX idx_projects_deleted ON public.projects USING btree (settings_profile_id) WHERE (deleted_at IS NOT NULL);

CREATE INDEX idx_projects_tenant ON public.projects USING btree (tenant_id);

CREATE INDEX idx_projects_tenant_archived ON public.projects USING btree (tenant_id, id DESC) WHERE ((archived_at IS NOT NULL) AND (deleted_at IS NULL));

CREATE INDEX idx_projects_tenant_customer ON public.projects USING btree (tenant_id, customer_id) WHERE (customer_id IS NOT NULL);

CREATE INDEX idx_projects_tenant_status ON public.projects USING btree (tenant_id, status);

CREATE INDEX idx_projects_tenant_trash ON public.projects USING btree (tenant_id, id DESC) WHERE (purge_after IS NOT NULL);

CREATE INDEX idx_qa_profiles_tenant ON public.qa_profiles USING btree (tenant_id);

CREATE INDEX idx_qa_results_translation ON public.qa_results USING btree (translation_id);

CREATE INDEX idx_qa_rules_profile ON public.qa_rules USING btree (profile_id);

CREATE INDEX idx_segment_comments_parent ON public.segment_comments USING btree (parent_id) WHERE (parent_id IS NOT NULL);

CREATE INDEX idx_segment_comments_translation ON public.segment_comments USING btree (translation_id);

CREATE INDEX idx_segment_comments_vendor_internal ON public.segment_comments USING btree (vendor_tenant_id) WHERE ((vendor_tenant_id IS NOT NULL) AND (parent_id IS NULL) AND (shared_at IS NULL) AND (resolved_at IS NULL));

CREATE INDEX idx_segments_file_id ON public.segments USING btree (file_id);

CREATE INDEX idx_segments_file_position ON public.segments USING btree (file_id, "position", sub_position);

CREATE INDEX idx_segments_file_source_md5 ON public.segments USING btree (file_id, md5(source_text));

CREATE INDEX idx_segments_language_rows ON public.segments USING btree (file_id, target_language) WHERE (target_language IS NOT NULL);

CREATE INDEX idx_settings_profiles_mt_router ON public.settings_profiles USING btree (mt_router_id);

CREATE INDEX idx_settings_profiles_tenant ON public.settings_profiles USING btree (tenant_id);

CREATE INDEX idx_settings_profiles_tm_profile ON public.settings_profiles USING btree (tm_profile_id) WHERE (tm_profile_id IS NOT NULL);

CREATE INDEX idx_settings_term_lookup ON public.settings_terminology_assignments USING btree (settings_profile_id, source_language, target_language);

CREATE INDEX idx_settings_tm_lookup ON public.settings_tm_assignments USING btree (settings_profile_id);

CREATE INDEX idx_step_definitions_tenant ON public.step_definitions USING btree (tenant_id) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX idx_step_definitions_tenant_name ON public.step_definitions USING btree (tenant_id, lower(name)) WHERE ((deleted_at IS NULL) AND (system_key IS NULL));

CREATE UNIQUE INDEX idx_step_definitions_tenant_system_key ON public.step_definitions USING btree (tenant_id, system_key) WHERE ((system_key IS NOT NULL) AND (deleted_at IS NULL));

CREATE INDEX idx_task_view_progress_task ON public.task_view_progress USING btree (task_view_task_id);

CREATE INDEX idx_task_view_rows_task ON public.task_view_rows USING btree (task_view_task_id);

CREATE INDEX idx_task_view_snapshots_translation ON public.task_view_snapshots USING btree (translation_id);

CREATE UNIQUE INDEX idx_task_view_tasks_one_rest ON public.task_view_tasks USING btree (task_view_id) WHERE (kind = 'rest'::text);

CREATE INDEX idx_task_view_tasks_user ON public.task_view_tasks USING btree (assigned_to, status);

CREATE INDEX idx_task_views_cancelling ON public.task_views USING btree (updated_at) WHERE (state = 'cancelling'::text);

CREATE INDEX idx_task_views_project ON public.task_views USING btree (tenant_id, project_id);

CREATE INDEX idx_task_views_ready_at ON public.task_views USING btree (ready_at) WHERE (state = 'ready'::text);

CREATE INDEX idx_template_labels_value ON public.template_labels USING btree (label_value_id);

CREATE INDEX idx_templates_tenant ON public.templates USING btree (tenant_id);

CREATE INDEX idx_tenants_pending ON public.tenants USING btree (created_at) WHERE (status = 'pending'::text);

CREATE UNIQUE INDEX idx_tenants_slug ON public.tenants USING btree (slug);

CREATE INDEX idx_term_bases_tenant ON public.term_bases USING btree (tenant_id);

CREATE INDEX idx_term_bases_tenant_live ON public.term_bases USING btree (tenant_id) WHERE (deleted_at IS NULL);

CREATE INDEX idx_term_concept_base ON public.term_concept USING btree (term_base_id) WHERE (deleted_at IS NULL);

CREATE INDEX idx_term_concept_id ON public.term USING btree (concept_id);

CREATE INDEX idx_term_concept_lang_id ON public.term USING btree (concept_id, language, id) WHERE (deleted_at IS NULL);

CREATE INDEX idx_term_concept_term_base_all ON public.term_concept USING btree (term_base_id);

CREATE INDEX idx_term_lang_lower_text ON public.term USING btree (language, lower(text)) WHERE (deleted_at IS NULL);

CREATE INDEX idx_term_text_trgm ON public.term USING gin (text public.gin_trgm_ops);

CREATE INDEX idx_tm_collections_customer ON public.tm_collections USING btree (tenant_id, customer_id) WHERE (customer_id IS NOT NULL);

CREATE INDEX idx_tm_collections_tenant ON public.tm_collections USING btree (tenant_id);

CREATE INDEX idx_tm_entries_pagination ON public.translation_memory USING btree (tm_id, id);

CREATE INDEX idx_tm_exact_match_base ON public.translation_memory USING btree (tm_id, split_part(source_language, '-'::text, 1), source_text);

CREATE INDEX idx_tm_exact_match_target ON public.translation_memory USING btree (tm_id, split_part(target_language, '-'::text, 1), md5(target_text));

CREATE INDEX idx_tm_history_entry_created ON public.translation_memory_history USING btree (entry_id, created_at DESC);

CREATE INDEX idx_tm_import_conflicts_entry ON public.tm_import_conflicts USING btree (entry_id);

CREATE INDEX idx_tm_import_conflicts_import ON public.tm_import_conflicts USING btree (import_id);

CREATE UNIQUE INDEX idx_tm_import_conflicts_open ON public.tm_import_conflicts USING btree (tm_id, unit_key) WHERE (resolved_at IS NULL);

CREATE INDEX idx_tm_import_conflicts_queue ON public.tm_import_conflicts USING btree (tm_id, id) WHERE (resolved_at IS NULL);

CREATE INDEX idx_tm_import_conflicts_tm ON public.tm_import_conflicts USING btree (tm_id);

CREATE INDEX idx_tm_import_units_import ON public.tm_import_units USING btree (import_id, "position", id);

CREATE INDEX idx_tm_imports_tm_id ON public.tm_imports USING btree (tm_id);

CREATE INDEX idx_tm_index_outbox_queued ON public.tm_index_outbox USING btree (seq) WHERE (written_at IS NULL);

CREATE INDEX idx_tm_index_outbox_tm_queued ON public.tm_index_outbox USING btree (tm_id, seq) WHERE (written_at IS NULL);

CREATE INDEX idx_tm_index_outbox_tm_written ON public.tm_index_outbox USING btree (tm_id, written_at) WHERE (written_at IS NOT NULL);

CREATE INDEX idx_tm_index_outbox_written ON public.tm_index_outbox USING btree (written_at) WHERE (written_at IS NOT NULL);

CREATE INDEX idx_tm_lookup ON public.translation_memory USING btree (tm_id, source_language, target_language);

CREATE INDEX idx_tm_pending ON public.translation_memory USING btree (tm_id, id) WHERE (status = 'pending'::public.tm_entry_status);

CREATE INDEX idx_tm_pending_project ON public.translation_memory USING btree (project_id) WHERE (status = 'pending'::public.tm_entry_status);

CREATE INDEX idx_tm_profiles_tenant ON public.tm_profiles USING btree (tenant_id) WHERE (deleted_at IS NULL);

CREATE INDEX idx_tm_project ON public.translation_memory USING btree (project_id) WHERE (project_id IS NOT NULL);

CREATE INDEX idx_tm_source_trgm ON public.translation_memory USING gin (source_text public.gin_trgm_ops);

CREATE INDEX idx_tm_target_trgm ON public.translation_memory USING gin (target_text public.gin_trgm_ops);

CREATE INDEX idx_tm_updated_by ON public.translation_memory USING btree (tm_id, updated_by, id);

CREATE INDEX idx_translation_history_ai_engine ON public.translation_history USING btree (ai_engine_id, created_at) WHERE (ai_engine_id IS NOT NULL);

CREATE INDEX idx_translation_history_created_by ON public.translation_history USING btree (created_by, created_at DESC) WHERE (created_by IS NOT NULL);

CREATE INDEX idx_translation_history_job_step_assignment ON public.translation_history USING btree (job_step_assignment_id) WHERE (job_step_assignment_id IS NOT NULL);

CREATE INDEX idx_translation_history_kind ON public.translation_history USING btree (kind, created_at DESC);

CREATE INDEX idx_translation_history_mt_engine ON public.translation_history USING btree (mt_engine_id) WHERE (mt_engine_id IS NOT NULL);

CREATE INDEX idx_translation_history_tenant_time ON public.translation_history USING btree (tenant_id, created_at);

CREATE INDEX idx_translation_history_tm ON public.translation_history USING btree (tm_id) WHERE (tm_id IS NOT NULL);

CREATE INDEX idx_translation_history_tm_entry ON public.translation_history USING btree (tm_entry_id) WHERE (tm_entry_id IS NOT NULL);

CREATE INDEX idx_translation_history_tx_time ON public.translation_history USING btree (translation_id, created_at DESC);

CREATE INDEX idx_translation_holds_job ON public.translation_holds USING btree (job_id, expires_at);

CREATE INDEX idx_translation_holds_tab ON public.translation_holds USING btree (user_id, tab_id);

CREATE INDEX idx_translation_step_statuses_assignment ON public.translation_step_statuses USING btree (job_step_assignment_id, round);

CREATE INDEX idx_translations_edited_by ON public.translations USING btree (edited_by) WHERE (edited_by IS NOT NULL);

CREATE INDEX idx_translations_segment_id ON public.translations USING btree (segment_id);

CREATE INDEX idx_translations_status ON public.translations USING btree (status);

CREATE INDEX idx_user_language_pairs_pair ON public.user_language_pairs USING btree (tenant_id, source_lang, target_lang);

CREATE INDEX idx_workflow_definition_steps_definition ON public.workflow_definition_steps USING btree (step_definition_id);

CREATE INDEX idx_workflow_steps_profile ON public.workflow_steps USING btree (settings_profile_id, step_order);

CREATE INDEX idx_workflows_tenant ON public.workflows USING btree (tenant_id) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX idx_workflows_tenant_name ON public.workflows USING btree (tenant_id, lower(name)) WHERE ((deleted_at IS NULL) AND (system_key IS NULL));

CREATE UNIQUE INDEX idx_workflows_tenant_system_key ON public.workflows USING btree (tenant_id, system_key) WHERE ((system_key IS NOT NULL) AND (deleted_at IS NULL));

CREATE INDEX job_analysis_analysis_idx ON public.job_analysis USING btree (analysis_id);

CREATE INDEX job_analysis_job_idx ON public.job_analysis USING btree (job_id) WHERE (job_id IS NOT NULL);

CREATE INDEX job_timings_tenant_compute_idx ON public.job_timings USING btree (tenant_id, compute_ms DESC);

CREATE INDEX job_timings_tenant_finished_idx ON public.job_timings USING btree (tenant_id, last_finished_at DESC);

CREATE INDEX memberships_hold_ends_idx ON public.memberships USING btree (on_hold_until) WHERE ((work_status = 'on_hold'::text) AND (on_hold_until IS NOT NULL));

CREATE UNIQUE INDEX plan_day_words_key ON public.plan_day_words USING btree (day, COALESCE(tenant_id, (0)::bigint));

CREATE UNIQUE INDEX portal_org_setups_one_default ON public.portal_org_setups USING btree (tenant_id) WHERE is_default;

CREATE INDEX projects_portal_by_creator ON public.projects USING btree (tenant_id, created_by, id DESC) WHERE ((created_via = 'portal'::text) AND (deleted_at IS NULL));

CREATE INDEX projects_portal_sends_open ON public.projects USING btree (portal_send_opened_at) WHERE (portal_sends_open > 0);

CREATE UNIQUE INDEX qa_rules_profile_check_type_key ON public.qa_rules USING btree (profile_id, check_type) WHERE (check_type <> 'regex'::text);

CREATE UNIQUE INDEX segmentation_profiles_name_idx ON public.segmentation_profiles USING btree (tenant_id, lower(name)) WHERE (deleted_at IS NULL);

CREATE INDEX settings_profile_filter_profiles_profile_idx ON public.settings_profile_filter_profiles USING btree (filter_profile_id);

CREATE UNIQUE INDEX sign_in_rules_scope_uniq ON public.sign_in_rules USING btree (tenant_id, scope, COALESCE(vendor_tenant_id, (0)::bigint)) WHERE (deleted_at IS NULL);

CREATE INDEX sign_in_rules_vendor_idx ON public.sign_in_rules USING btree (vendor_tenant_id) WHERE ((deleted_at IS NULL) AND (vendor_tenant_id IS NOT NULL));

CREATE INDEX spellcheck_dictionary_lookup_idx ON public.spellcheck_dictionary USING btree (project_id, language);

CREATE INDEX tenant_delete_people_user ON public.tenant_delete_people USING btree (user_id);

CREATE INDEX tenants_client_tenant_id_idx ON public.tenants USING btree (client_tenant_id) WHERE (client_tenant_id IS NOT NULL);

CREATE INDEX tenants_domain_idx ON public.tenants USING btree (domain) WHERE (domain IS NOT NULL);

CREATE UNIQUE INDEX tenants_one_demo ON public.tenants USING btree (kind) WHERE (kind = 'demo'::text);

CREATE UNIQUE INDEX tenants_one_test ON public.tenants USING btree (test_of) WHERE (test_of IS NOT NULL);

CREATE INDEX tenants_vendor_hold_ends_idx ON public.tenants USING btree (vendor_on_hold_until) WHERE ((vendor_work_status = 'on_hold'::text) AND (vendor_on_hold_until IS NOT NULL));

CREATE INDEX tracker_event_receipts_received_idx ON public.tracker_event_receipts USING btree (received_at);

CREATE UNIQUE INDEX translation_memory_editor_dedupe ON public.translation_memory USING btree (tm_id, source_language, target_language, source_hash, (
CASE
    WHEN (status = 'pending'::public.tm_entry_status) THEN project_id
    ELSE (0)::bigint
END)) WHERE ((created_by = 'human'::text) OR (origin = 'editor'::public.tm_entry_origin));

CREATE UNIQUE INDEX uq_job_step_assignments_one_in_progress ON public.job_step_assignments USING btree (job_id) WHERE (status = 'in_progress'::text);

CREATE UNIQUE INDEX uq_pending_auto_analysis ON public.analyses USING btree (project_id) WHERE (is_auto AND (status = 'pending'::public.analysis_status) AND (deleted_at IS NULL));

CREATE UNIQUE INDEX uq_tm_profiles_tenant_name ON public.tm_profiles USING btree (tenant_id, lower(name)) WHERE (deleted_at IS NULL);

CREATE INDEX user_recovery_codes_user_idx ON public.user_recovery_codes USING btree (user_id);

CREATE INDEX users_lower_email_idx ON public.users USING btree (lower(email));

CREATE TRIGGER ai_connections_catalog_forget AFTER UPDATE ON public.ai_connections FOR EACH ROW EXECUTE FUNCTION public.ai_catalog_forget_notify();

CREATE TRIGGER ai_vendor_tokens_catalog_forget AFTER INSERT OR DELETE OR UPDATE ON public.ai_vendor_tokens FOR EACH ROW EXECUTE FUNCTION public.ai_catalog_forget_notify();

CREATE TRIGGER app_store_access_history_append_only BEFORE DELETE OR UPDATE ON public.app_store_access_history FOR EACH ROW EXECUTE FUNCTION public.app_store_access_history_append_only();

CREATE TRIGGER chat_uploads_queue_blob_purge AFTER DELETE ON public.chat_uploads FOR EACH ROW EXECUTE FUNCTION public.queue_chat_upload_blob_purge();

CREATE TRIGGER cleanup_job_notifications BEFORE DELETE ON public.jobs FOR EACH ROW EXECUTE FUNCTION public.cleanup_notifications_on_delete('job');

CREATE TRIGGER cleanup_project_notifications BEFORE DELETE ON public.projects FOR EACH ROW EXECUTE FUNCTION public.cleanup_notifications_on_delete('project');

CREATE TRIGGER cms_job_status AFTER UPDATE OF status ON public.jobs FOR EACH ROW WHEN ((old.status IS DISTINCT FROM new.status)) EXECUTE FUNCTION public.cms_job_status_changed();

CREATE TRIGGER job_translation_stats_del AFTER DELETE ON public.jobs REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION public.job_translation_stats_on_step_change();

CREATE TRIGGER job_translation_stats_del AFTER DELETE ON public.segments REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION public.job_translation_stats_on_segments();

CREATE TRIGGER job_translation_stats_del AFTER DELETE ON public.translation_step_statuses REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION public.job_translation_stats_on_step_change();

CREATE TRIGGER job_translation_stats_del AFTER DELETE ON public.translations REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION public.job_translation_stats_on_translations();

CREATE TRIGGER job_translation_stats_ins AFTER INSERT ON public.jobs REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION public.job_translation_stats_on_step_change();

CREATE TRIGGER job_translation_stats_ins AFTER INSERT ON public.translation_step_statuses REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION public.job_translation_stats_on_step_change();

CREATE TRIGGER job_translation_stats_ins AFTER INSERT ON public.translations REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION public.job_translation_stats_on_translations();

CREATE CONSTRAINT TRIGGER job_translation_stats_recount AFTER INSERT ON public.job_translation_stats_pending DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.job_translation_stats_on_pending();

CREATE TRIGGER job_translation_stats_upd AFTER UPDATE ON public.job_step_assignments REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION public.job_translation_stats_on_step_change();

CREATE TRIGGER job_translation_stats_upd AFTER UPDATE ON public.jobs REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION public.job_translation_stats_on_step_change();

CREATE TRIGGER job_translation_stats_upd AFTER UPDATE ON public.segments REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION public.job_translation_stats_on_segments();

CREATE TRIGGER job_translation_stats_upd AFTER UPDATE ON public.translation_step_statuses REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION public.job_translation_stats_on_step_change();

CREATE TRIGGER job_translation_stats_upd AFTER UPDATE ON public.translations REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION public.job_translation_stats_on_translations();

CREATE TRIGGER jsa_end_vendor_handin BEFORE UPDATE OF status, started_at, assigned_to, vendor_tenant_id ON public.job_step_assignments FOR EACH ROW WHEN (((old.vendor_ready_at IS NOT NULL) AND (NOT (new.vendor_ready_at IS DISTINCT FROM old.vendor_ready_at)) AND ((old.status IS DISTINCT FROM new.status) OR (old.started_at IS DISTINCT FROM new.started_at) OR (old.assigned_to IS DISTINCT FROM new.assigned_to) OR (old.vendor_tenant_id IS DISTINCT FROM new.vendor_tenant_id)))) EXECUTE FUNCTION public.jsa_end_vendor_handin();

CREATE TRIGGER jsa_end_vendor_return BEFORE UPDATE OF status, vendor_tenant_id ON public.job_step_assignments FOR EACH ROW WHEN (((old.vendor_returned_at IS NOT NULL) AND (NOT (new.vendor_returned_at IS DISTINCT FROM old.vendor_returned_at)) AND ((old.status IS DISTINCT FROM new.status) OR (old.vendor_tenant_id IS DISTINCT FROM new.vendor_tenant_id)))) EXECUTE FUNCTION public.jsa_end_vendor_return();

CREATE TRIGGER jsa_fit_vendor_deadline BEFORE INSERT OR UPDATE OF deadline, vendor_deadline, vendor_tenant_id ON public.job_step_assignments FOR EACH ROW WHEN ((new.vendor_deadline IS NOT NULL)) EXECUTE FUNCTION public.jsa_fit_vendor_deadline();

CREATE TRIGGER jsa_vendor_answer BEFORE INSERT OR UPDATE OF vendor_tenant_id, assigned_to, status, deadline ON public.job_step_assignments FOR EACH ROW EXECUTE FUNCTION public.jsa_vendor_answer();

CREATE TRIGGER memberships_mirror_test AFTER INSERT OR DELETE OR UPDATE OF role, extra_roles, portal_human, disabled_at, disabled_reason ON public.memberships FOR EACH ROW EXECUTE FUNCTION public.mirror_test_membership();

CREATE TRIGGER memberships_tracker_disabled AFTER UPDATE OF disabled_at ON public.memberships FOR EACH ROW WHEN (((old.disabled_at IS NULL) IS DISTINCT FROM (new.disabled_at IS NULL))) EXECUTE FUNCTION public.tracker_outbox_membership_disabled();

CREATE TRIGGER memberships_tracker_removed AFTER DELETE ON public.memberships FOR EACH ROW EXECUTE FUNCTION public.tracker_outbox_membership();

CREATE TRIGGER memberships_tracker_role AFTER UPDATE OF role ON public.memberships FOR EACH ROW WHEN (((old.role IS DISTINCT FROM new.role) AND (new.disabled_at IS NULL))) EXECUTE FUNCTION public.tracker_outbox_membership();

CREATE TRIGGER segments_clear_xlsx_mapping BEFORE INSERT ON public.segments FOR EACH ROW WHEN ((new.context ~~ '{"sheet":%'::text)) EXECUTE FUNCTION public.segments_clear_xlsx_mapping();

CREATE TRIGGER step_definitions_scope_fill BEFORE INSERT ON public.step_definitions FOR EACH ROW EXECUTE FUNCTION public.step_scope_fill();

CREATE TRIGGER task_view_progress_del AFTER DELETE ON public.translations REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION public.task_view_progress_on_translations();

CREATE TRIGGER task_view_progress_ins AFTER INSERT ON public.translations REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION public.task_view_progress_on_translations();

CREATE TRIGGER task_view_progress_upd AFTER UPDATE ON public.translations REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION public.task_view_progress_on_translations();

CREATE TRIGGER tenants_mark_first_run_setup_done AFTER INSERT ON public.tenants FOR EACH ROW WHEN ((new.kind <> 'demo'::text)) EXECUTE FUNCTION public.mark_first_run_setup_done();

CREATE TRIGGER tenants_seed_system_labels AFTER INSERT ON public.tenants FOR EACH ROW EXECUTE FUNCTION public.seed_tenant_system_labels();

CREATE TRIGGER tenants_tracker_deleted AFTER DELETE ON public.tenants FOR EACH ROW EXECUTE FUNCTION public.tracker_outbox_tenant();

CREATE TRIGGER tm_index_outbox_delete AFTER DELETE ON public.translation_memory REFERENCING OLD TABLE AS tm_old FOR EACH STATEMENT EXECUTE FUNCTION public.tm_index_outbox_on_delete();

CREATE TRIGGER tm_index_outbox_insert AFTER INSERT ON public.translation_memory REFERENCING NEW TABLE AS tm_new FOR EACH STATEMENT EXECUTE FUNCTION public.tm_index_outbox_on_insert();

CREATE TRIGGER tm_index_outbox_update AFTER UPDATE ON public.translation_memory REFERENCING OLD TABLE AS tm_old NEW TABLE AS tm_new FOR EACH STATEMENT EXECUTE FUNCTION public.tm_index_outbox_on_update();

CREATE TRIGGER translation_history_set_tenant BEFORE INSERT ON public.translation_history FOR EACH ROW EXECUTE FUNCTION public.translation_history_set_tenant();

CREATE TRIGGER translation_history_set_vendor BEFORE INSERT ON public.translation_history FOR EACH ROW EXECUTE FUNCTION public.translation_history_set_vendor();

CREATE TRIGGER translation_holds_notify AFTER INSERT OR DELETE OR UPDATE ON public.translation_holds FOR EACH ROW EXECUTE FUNCTION public.translation_holds_notify();

CREATE TRIGGER translations_language_row_ins AFTER INSERT ON public.translations REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION public.translations_language_row_check();

CREATE TRIGGER translations_language_row_upd AFTER UPDATE ON public.translations REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION public.translations_language_row_check();

CREATE TRIGGER workflow_steps_scope_fill BEFORE INSERT ON public.workflow_steps FOR EACH ROW EXECUTE FUNCTION public.step_scope_fill();

ALTER TABLE ONLY public.ai_connections
    ADD CONSTRAINT ai_connections_vendor_id_fkey FOREIGN KEY (vendor_id) REFERENCES public.ai_vendors(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.ai_deployments
    ADD CONSTRAINT ai_deployments_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.ai_connections(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.ai_engine_rows
    ADD CONSTRAINT ai_engine_rows_engine_id_fkey FOREIGN KEY (engine_id) REFERENCES public.ai_engines(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.ai_engine_rows
    ADD CONSTRAINT ai_engine_rows_system_prompt_id_fkey FOREIGN KEY (system_prompt_id) REFERENCES public.ai_prompts(id) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE ONLY public.ai_engine_rows
    ADD CONSTRAINT ai_engine_rows_token_id_fkey FOREIGN KEY (token_id) REFERENCES public.ai_vendor_tokens(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.ai_engines
    ADD CONSTRAINT ai_engines_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.ai_prompt_language_additions
    ADD CONSTRAINT ai_prompt_language_additions_prompt_id_fkey FOREIGN KEY (prompt_id) REFERENCES public.ai_prompts(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.ai_prompts
    ADD CONSTRAINT ai_prompts_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.ai_vendors
    ADD CONSTRAINT ai_providers_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.ai_router_rules
    ADD CONSTRAINT ai_router_rules_engine_id_fkey FOREIGN KEY (engine_id) REFERENCES public.ai_engines(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.ai_router_rules
    ADD CONSTRAINT ai_router_rules_router_id_fkey FOREIGN KEY (router_id) REFERENCES public.ai_routers(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.ai_routers
    ADD CONSTRAINT ai_routers_default_engine_id_fkey FOREIGN KEY (default_engine_id) REFERENCES public.ai_engines(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.ai_routers
    ADD CONSTRAINT ai_routers_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.ai_usage_events
    ADD CONSTRAINT ai_usage_events_ai_engine_id_fkey FOREIGN KEY (ai_engine_id) REFERENCES public.ai_engines(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.ai_usage_events
    ADD CONSTRAINT ai_usage_events_job_id_fkey FOREIGN KEY (job_id) REFERENCES public.jobs(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.ai_usage_events
    ADD CONSTRAINT ai_usage_events_project_id_fkey FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.ai_usage_events
    ADD CONSTRAINT ai_usage_events_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.ai_vendor_tokens
    ADD CONSTRAINT ai_vendor_tokens_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.ai_connections(id) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE ONLY public.ai_vendor_tokens
    ADD CONSTRAINT ai_vendor_tokens_vendor_id_fkey FOREIGN KEY (vendor_id) REFERENCES public.ai_vendors(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.analyses
    ADD CONSTRAINT analyses_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.analyses
    ADD CONSTRAINT analyses_project_id_fkey FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.analyses
    ADD CONSTRAINT analyses_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.analyses
    ADD CONSTRAINT analyses_vendor_tenant_id_fkey FOREIGN KEY (vendor_tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.analysis_weights
    ADD CONSTRAINT analysis_weights_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.api_tokens
    ADD CONSTRAINT api_tokens_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.api_tokens
    ADD CONSTRAINT api_tokens_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.app_store_connection
    ADD CONSTRAINT app_store_connection_connected_by_fkey FOREIGN KEY (connected_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.assignee_domain_limits
    ADD CONSTRAINT assignee_domain_limits_label_value_id_fkey FOREIGN KEY (label_value_id) REFERENCES public.label_values(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.assignee_domain_limits
    ADD CONSTRAINT assignee_domain_limits_membership_fkey FOREIGN KEY (user_id, tenant_id) REFERENCES public.memberships(user_id, tenant_id) ON DELETE CASCADE;

ALTER TABLE ONLY public.assignee_domain_limits
    ADD CONSTRAINT assignee_domain_limits_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.assignee_domain_limits
    ADD CONSTRAINT assignee_domain_limits_vendor_tenant_id_fkey FOREIGN KEY (vendor_tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.assignee_step_limits
    ADD CONSTRAINT assignee_step_limits_membership_fkey FOREIGN KEY (user_id, tenant_id) REFERENCES public.memberships(user_id, tenant_id) ON DELETE CASCADE;

ALTER TABLE ONLY public.assignee_step_limits
    ADD CONSTRAINT assignee_step_limits_step_definition_id_fkey FOREIGN KEY (step_definition_id) REFERENCES public.step_definitions(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.assignee_step_limits
    ADD CONSTRAINT assignee_step_limits_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.assignee_step_limits
    ADD CONSTRAINT assignee_step_limits_vendor_tenant_id_fkey FOREIGN KEY (vendor_tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.attach_batch_files
    ADD CONSTRAINT attach_batch_files_batch_id_fkey FOREIGN KEY (batch_id) REFERENCES public.attach_batches(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.attach_batch_files
    ADD CONSTRAINT attach_batch_files_file_id_fkey FOREIGN KEY (file_id) REFERENCES public.files(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.attach_batch_files
    ADD CONSTRAINT attach_batch_files_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.attach_batches
    ADD CONSTRAINT attach_batches_project_id_fkey FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.attach_batches
    ADD CONSTRAINT attach_batches_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.attach_batches
    ADD CONSTRAINT attach_batches_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.chat_conversations
    ADD CONSTRAINT chat_conversations_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.chat_conversations
    ADD CONSTRAINT chat_conversations_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.chat_messages
    ADD CONSTRAINT chat_messages_conversation_id_fkey FOREIGN KEY (conversation_id) REFERENCES public.chat_conversations(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.chat_uploads
    ADD CONSTRAINT chat_uploads_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.chat_uploads
    ADD CONSTRAINT chat_uploads_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.cms_connections
    ADD CONSTRAINT cms_connections_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.cms_connections
    ADD CONSTRAINT cms_connections_template_id_fkey FOREIGN KEY (template_id) REFERENCES public.templates(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.cms_connections
    ADD CONSTRAINT cms_connections_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.cms_deliveries
    ADD CONSTRAINT cms_deliveries_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.cms_connections(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.cms_deliveries
    ADD CONSTRAINT cms_deliveries_job_id_fkey FOREIGN KEY (job_id) REFERENCES public.jobs(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.cms_deliveries
    ADD CONSTRAINT cms_deliveries_project_id_fkey FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.cms_deliveries
    ADD CONSTRAINT cms_deliveries_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.cms_files
    ADD CONSTRAINT cms_files_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.cms_connections(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.cms_files
    ADD CONSTRAINT cms_files_file_id_fkey FOREIGN KEY (file_id) REFERENCES public.files(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.cms_files
    ADD CONSTRAINT cms_files_project_id_fkey FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.cms_files
    ADD CONSTRAINT cms_files_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.cms_items
    ADD CONSTRAINT cms_items_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.cms_connections(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.cms_items
    ADD CONSTRAINT cms_items_file_id_fkey FOREIGN KEY (file_id) REFERENCES public.files(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.cms_items
    ADD CONSTRAINT cms_items_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.cms_runs
    ADD CONSTRAINT cms_runs_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.cms_connections(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.cms_runs
    ADD CONSTRAINT cms_runs_project_id_fkey FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.cms_runs
    ADD CONSTRAINT cms_runs_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.cms_runs
    ADD CONSTRAINT cms_runs_triggered_by_fkey FOREIGN KEY (triggered_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.cost_rates
    ADD CONSTRAINT cost_rates_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.cost_rates
    ADD CONSTRAINT cost_rates_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.customers
    ADD CONSTRAINT customers_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.dashboard_charts
    ADD CONSTRAINT dashboard_charts_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.dashboard_charts
    ADD CONSTRAINT dashboard_charts_dashboard_id_fkey FOREIGN KEY (dashboard_id) REFERENCES public.dashboards(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.dashboard_charts
    ADD CONSTRAINT dashboard_charts_share_created_by_fkey FOREIGN KEY (share_created_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.dashboard_charts
    ADD CONSTRAINT dashboard_charts_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.dashboards
    ADD CONSTRAINT dashboards_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.dashboards
    ADD CONSTRAINT dashboards_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.dashboards
    ADD CONSTRAINT dashboards_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.demo_workspace_items
    ADD CONSTRAINT demo_workspace_items_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.email_change_tokens
    ADD CONSTRAINT email_change_tokens_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.extension_policies
    ADD CONSTRAINT extension_policies_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.extension_policies
    ADD CONSTRAINT extension_policies_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.extensions
    ADD CONSTRAINT extensions_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.extensions
    ADD CONSTRAINT extensions_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.files
    ADD CONSTRAINT files_project_id_fkey FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.filter_profile_defaults
    ADD CONSTRAINT filter_profile_defaults_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.filter_profile_defaults
    ADD CONSTRAINT filter_profile_defaults_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.filter_profiles
    ADD CONSTRAINT filter_profiles_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.filter_profiles
    ADD CONSTRAINT filter_profiles_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.get_started_member
    ADD CONSTRAINT get_started_member_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.get_started_member
    ADD CONSTRAINT get_started_member_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.get_started_org
    ADD CONSTRAINT get_started_org_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.hosted_papers_acceptances
    ADD CONSTRAINT hosted_papers_acceptances_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.hosted_papers_acceptances
    ADD CONSTRAINT hosted_papers_acceptances_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.invites
    ADD CONSTRAINT invites_invited_by_fkey FOREIGN KEY (invited_by) REFERENCES public.users(id);

ALTER TABLE ONLY public.invites
    ADD CONSTRAINT invites_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.job_analysis
    ADD CONSTRAINT job_analysis_analysis_id_fkey FOREIGN KEY (analysis_id) REFERENCES public.analyses(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.job_analysis
    ADD CONSTRAINT job_analysis_job_id_fkey FOREIGN KEY (job_id) REFERENCES public.jobs(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.job_run_outcomes
    ADD CONSTRAINT job_run_outcomes_job_id_fkey FOREIGN KEY (job_id) REFERENCES public.jobs(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.job_step_assignments
    ADD CONSTRAINT job_step_assignments_assigned_to_fkey FOREIGN KEY (assigned_to) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.job_step_assignments
    ADD CONSTRAINT job_step_assignments_job_id_fkey FOREIGN KEY (job_id) REFERENCES public.jobs(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.job_step_assignments
    ADD CONSTRAINT job_step_assignments_vendor_ready_by_fkey FOREIGN KEY (vendor_ready_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.job_step_assignments
    ADD CONSTRAINT job_step_assignments_vendor_returned_from_fkey FOREIGN KEY (vendor_returned_from) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.job_step_assignments
    ADD CONSTRAINT job_step_assignments_vendor_tenant_id_fkey FOREIGN KEY (vendor_tenant_id) REFERENCES public.tenants(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.job_step_assignments
    ADD CONSTRAINT job_step_assignments_workflow_step_id_fkey FOREIGN KEY (workflow_step_id) REFERENCES public.workflow_steps(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.job_step_parts
    ADD CONSTRAINT job_step_parts_assigned_to_fkey FOREIGN KEY (assigned_to) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.job_step_parts
    ADD CONSTRAINT job_step_parts_completed_by_fkey FOREIGN KEY (completed_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.job_step_parts
    ADD CONSTRAINT job_step_parts_job_step_assignment_id_fkey FOREIGN KEY (job_step_assignment_id) REFERENCES public.job_step_assignments(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.job_timings
    ADD CONSTRAINT job_timings_job_id_fkey FOREIGN KEY (job_id) REFERENCES public.jobs(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.job_timings
    ADD CONSTRAINT job_timings_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.job_translation_stats
    ADD CONSTRAINT job_translation_stats_file_id_fkey FOREIGN KEY (file_id) REFERENCES public.files(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.job_waits
    ADD CONSTRAINT job_waits_job_id_fkey FOREIGN KEY (job_id) REFERENCES public.jobs(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.job_waits
    ADD CONSTRAINT job_waits_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.jobs
    ADD CONSTRAINT jobs_current_step_id_fkey FOREIGN KEY (current_step_id) REFERENCES public.job_step_assignments(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.jobs
    ADD CONSTRAINT jobs_file_id_fkey FOREIGN KEY (file_id) REFERENCES public.files(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.job_step_assignments
    ADD CONSTRAINT jsa_vendor_declined_by_fk FOREIGN KEY (vendor_declined_by) REFERENCES public.tenants(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.job_step_assignments
    ADD CONSTRAINT jsa_vendor_sent_by_fk FOREIGN KEY (vendor_sent_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.label_definitions
    ADD CONSTRAINT label_definitions_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.label_values
    ADD CONSTRAINT label_values_label_definition_id_fkey FOREIGN KEY (label_definition_id) REFERENCES public.label_definitions(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.mcp_tool_calls
    ADD CONSTRAINT mcp_tool_calls_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.mcp_tool_calls
    ADD CONSTRAINT mcp_tool_calls_token_id_fkey FOREIGN KEY (token_id) REFERENCES public.api_tokens(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.mcp_tool_calls
    ADD CONSTRAINT mcp_tool_calls_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.memberships
    ADD CONSTRAINT memberships_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.memberships
    ADD CONSTRAINT memberships_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.mt_engines
    ADD CONSTRAINT mt_engines_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.mt_engines
    ADD CONSTRAINT mt_engines_token_id_fkey FOREIGN KEY (token_id) REFERENCES public.ai_vendor_tokens(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.mt_router_rules
    ADD CONSTRAINT mt_router_rules_ai_engine_id_fkey FOREIGN KEY (ai_engine_id) REFERENCES public.ai_engines(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.mt_router_rules
    ADD CONSTRAINT mt_router_rules_mt_engine_id_fkey FOREIGN KEY (mt_engine_id) REFERENCES public.mt_engines(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.mt_router_rules
    ADD CONSTRAINT mt_router_rules_router_id_fkey FOREIGN KEY (router_id) REFERENCES public.mt_routers(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.mt_routers
    ADD CONSTRAINT mt_routers_default_ai_engine_id_fkey FOREIGN KEY (default_ai_engine_id) REFERENCES public.ai_engines(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.mt_routers
    ADD CONSTRAINT mt_routers_default_mt_engine_id_fkey FOREIGN KEY (default_mt_engine_id) REFERENCES public.mt_engines(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.mt_routers
    ADD CONSTRAINT mt_routers_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.notification_preferences
    ADD CONSTRAINT notification_preferences_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.notifications
    ADD CONSTRAINT notifications_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.notifications
    ADD CONSTRAINT notifications_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.oauth_auth_codes
    ADD CONSTRAINT oauth_auth_codes_client_id_fkey FOREIGN KEY (client_id) REFERENCES public.oauth_clients(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.oauth_auth_codes
    ADD CONSTRAINT oauth_auth_codes_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.oauth_auth_codes
    ADD CONSTRAINT oauth_auth_codes_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.oauth_tokens
    ADD CONSTRAINT oauth_tokens_client_id_fkey FOREIGN KEY (client_id) REFERENCES public.oauth_clients(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.oauth_tokens
    ADD CONSTRAINT oauth_tokens_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.oauth_tokens
    ADD CONSTRAINT oauth_tokens_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.org_notification_rules
    ADD CONSTRAINT org_notification_rules_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.password_reset_tokens
    ADD CONSTRAINT password_reset_tokens_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.pinned_charts
    ADD CONSTRAINT pinned_charts_chart_id_fkey FOREIGN KEY (chart_id) REFERENCES public.dashboard_charts(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.pinned_charts
    ADD CONSTRAINT pinned_charts_pinned_dashboard_id_fkey FOREIGN KEY (pinned_dashboard_id) REFERENCES public.pinned_dashboards(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.pinned_charts
    ADD CONSTRAINT pinned_charts_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.pinned_dashboards
    ADD CONSTRAINT pinned_dashboards_source_dashboard_id_fkey FOREIGN KEY (source_dashboard_id) REFERENCES public.dashboards(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.pinned_dashboards
    ADD CONSTRAINT pinned_dashboards_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.pinned_dashboards
    ADD CONSTRAINT pinned_dashboards_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.plan_day_words
    ADD CONSTRAINT plan_day_words_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.portal_org_setups
    ADD CONSTRAINT portal_org_setups_template_id_fkey FOREIGN KEY (template_id) REFERENCES public.templates(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.portal_org_setups
    ADD CONSTRAINT portal_org_setups_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.portal_text_usage
    ADD CONSTRAINT portal_text_usage_template_id_fkey FOREIGN KEY (template_id) REFERENCES public.templates(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.portal_text_usage
    ADD CONSTRAINT portal_text_usage_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.portal_text_usage
    ADD CONSTRAINT portal_text_usage_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.portal_user_prefs
    ADD CONSTRAINT portal_user_prefs_last_template_id_fkey FOREIGN KEY (last_template_id) REFERENCES public.templates(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.portal_user_prefs
    ADD CONSTRAINT portal_user_prefs_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.portal_user_prefs
    ADD CONSTRAINT portal_user_prefs_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.project_events
    ADD CONSTRAINT project_events_actor_id_fkey FOREIGN KEY (actor_id) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.project_events
    ADD CONSTRAINT project_events_project_id_fkey FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.project_events
    ADD CONSTRAINT project_events_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.project_labels
    ADD CONSTRAINT project_labels_label_definition_id_fkey FOREIGN KEY (label_definition_id) REFERENCES public.label_definitions(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.project_labels
    ADD CONSTRAINT project_labels_label_value_id_label_definition_id_fkey FOREIGN KEY (label_value_id, label_definition_id) REFERENCES public.label_values(id, label_definition_id) ON DELETE CASCADE;

ALTER TABLE ONLY public.project_labels
    ADD CONSTRAINT project_labels_project_id_fkey FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.projects
    ADD CONSTRAINT projects_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.projects
    ADD CONSTRAINT projects_customer_id_fkey FOREIGN KEY (customer_id) REFERENCES public.customers(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.projects
    ADD CONSTRAINT projects_settings_profile_id_fkey FOREIGN KEY (settings_profile_id) REFERENCES public.settings_profiles(id);

ALTER TABLE ONLY public.projects
    ADD CONSTRAINT projects_template_id_fkey FOREIGN KEY (template_id) REFERENCES public.templates(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.projects
    ADD CONSTRAINT projects_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.qa_profiles
    ADD CONSTRAINT qa_profiles_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.qa_results
    ADD CONSTRAINT qa_results_ignored_by_fkey FOREIGN KEY (ignored_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.qa_results
    ADD CONSTRAINT qa_results_translation_id_fkey FOREIGN KEY (translation_id) REFERENCES public.translations(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.qa_rules
    ADD CONSTRAINT qa_rules_profile_id_fkey FOREIGN KEY (profile_id) REFERENCES public.qa_profiles(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.segment_comments
    ADD CONSTRAINT segment_comments_parent_fk FOREIGN KEY (parent_id) REFERENCES public.segment_comments(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.segment_comments
    ADD CONSTRAINT segment_comments_resolved_by_fk FOREIGN KEY (resolved_by) REFERENCES public.users(id);

ALTER TABLE ONLY public.segment_comments
    ADD CONSTRAINT segment_comments_translation_id_fkey FOREIGN KEY (translation_id) REFERENCES public.translations(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.segment_comments
    ADD CONSTRAINT segment_comments_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id);

ALTER TABLE ONLY public.segmentation_profiles
    ADD CONSTRAINT segmentation_profiles_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.segmentation_profiles
    ADD CONSTRAINT segmentation_profiles_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.segments
    ADD CONSTRAINT segments_file_id_fkey FOREIGN KEY (file_id) REFERENCES public.files(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.settings_profile_filter_profiles
    ADD CONSTRAINT settings_profile_filter_profiles_settings_profile_id_fkey FOREIGN KEY (settings_profile_id) REFERENCES public.settings_profiles(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.settings_profiles
    ADD CONSTRAINT settings_profiles_mt_router_id_fkey FOREIGN KEY (mt_router_id) REFERENCES public.mt_routers(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.settings_profiles
    ADD CONSTRAINT settings_profiles_qa_profile_id_fkey FOREIGN KEY (qa_profile_id) REFERENCES public.qa_profiles(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.settings_profiles
    ADD CONSTRAINT settings_profiles_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.settings_profiles
    ADD CONSTRAINT settings_profiles_tm_profile_id_fkey FOREIGN KEY (tm_profile_id) REFERENCES public.tm_profiles(id) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE ONLY public.settings_profiles
    ADD CONSTRAINT settings_profiles_workflow_id_fkey FOREIGN KEY (workflow_id) REFERENCES public.workflows(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.settings_terminology_assignments
    ADD CONSTRAINT settings_terminology_assignments_settings_profile_id_fkey FOREIGN KEY (settings_profile_id) REFERENCES public.settings_profiles(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.settings_terminology_assignments
    ADD CONSTRAINT settings_terminology_assignments_term_base_id_fkey FOREIGN KEY (term_base_id) REFERENCES public.term_bases(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.settings_tm_assignments
    ADD CONSTRAINT settings_tm_assignments_settings_profile_id_fkey FOREIGN KEY (settings_profile_id) REFERENCES public.settings_profiles(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.settings_tm_assignments
    ADD CONSTRAINT settings_tm_assignments_tm_id_fkey FOREIGN KEY (tm_id) REFERENCES public.tm_collections(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.shared_org_access
    ADD CONSTRAINT shared_org_access_ai_credit_on_by_fkey FOREIGN KEY (ai_credit_on_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.shared_org_access
    ADD CONSTRAINT shared_org_access_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.shared_org_terms
    ADD CONSTRAINT shared_org_terms_accepted_by_fkey FOREIGN KEY (accepted_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.shared_org_terms
    ADD CONSTRAINT shared_org_terms_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.shared_trial_waiting
    ADD CONSTRAINT shared_trial_waiting_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.sign_in_rules
    ADD CONSTRAINT sign_in_rules_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.sign_in_rules
    ADD CONSTRAINT sign_in_rules_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.sign_in_rules
    ADD CONSTRAINT sign_in_rules_vendor_tenant_id_fkey FOREIGN KEY (vendor_tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.spellcheck_dictionary
    ADD CONSTRAINT spellcheck_dictionary_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.spellcheck_dictionary
    ADD CONSTRAINT spellcheck_dictionary_project_id_fkey FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.spellcheck_dictionary
    ADD CONSTRAINT spellcheck_dictionary_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.step_definitions
    ADD CONSTRAINT step_definitions_ai_router_id_fkey FOREIGN KEY (ai_router_id) REFERENCES public.ai_routers(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.step_definitions
    ADD CONSTRAINT step_definitions_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.store_terms_acceptances
    ADD CONSTRAINT store_terms_acceptances_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.store_terms_acceptances
    ADD CONSTRAINT store_terms_acceptances_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.store_terms_signin_required
    ADD CONSTRAINT store_terms_signin_required_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.task_view_members
    ADD CONSTRAINT task_view_members_job_step_assignment_id_fkey FOREIGN KEY (job_step_assignment_id) REFERENCES public.job_step_assignments(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.task_view_members
    ADD CONSTRAINT task_view_members_task_view_id_fkey FOREIGN KEY (task_view_id) REFERENCES public.task_views(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.task_view_progress
    ADD CONSTRAINT task_view_progress_job_step_assignment_id_fkey FOREIGN KEY (job_step_assignment_id) REFERENCES public.task_view_members(job_step_assignment_id) ON DELETE CASCADE;

ALTER TABLE ONLY public.task_view_progress
    ADD CONSTRAINT task_view_progress_task_view_task_id_fkey FOREIGN KEY (task_view_task_id) REFERENCES public.task_view_tasks(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.task_view_rows
    ADD CONSTRAINT task_view_rows_job_step_assignment_id_fkey FOREIGN KEY (job_step_assignment_id) REFERENCES public.task_view_members(job_step_assignment_id) ON DELETE CASCADE;

ALTER TABLE ONLY public.task_view_rows
    ADD CONSTRAINT task_view_rows_task_view_task_id_fkey FOREIGN KEY (task_view_task_id) REFERENCES public.task_view_tasks(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.task_view_snapshots
    ADD CONSTRAINT task_view_snapshots_edited_by_fkey FOREIGN KEY (edited_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.task_view_snapshots
    ADD CONSTRAINT task_view_snapshots_task_view_id_fkey FOREIGN KEY (task_view_id) REFERENCES public.task_views(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.task_view_snapshots
    ADD CONSTRAINT task_view_snapshots_translation_id_fkey FOREIGN KEY (translation_id) REFERENCES public.translations(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.task_view_tasks
    ADD CONSTRAINT task_view_tasks_assigned_to_fkey FOREIGN KEY (assigned_to) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.task_view_tasks
    ADD CONSTRAINT task_view_tasks_completed_by_fkey FOREIGN KEY (completed_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.task_view_tasks
    ADD CONSTRAINT task_view_tasks_task_view_id_fkey FOREIGN KEY (task_view_id) REFERENCES public.task_views(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.task_views
    ADD CONSTRAINT task_views_cancelled_by_fkey FOREIGN KEY (cancelled_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.task_views
    ADD CONSTRAINT task_views_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.task_views
    ADD CONSTRAINT task_views_project_id_fkey FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.task_views
    ADD CONSTRAINT task_views_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.task_views
    ADD CONSTRAINT task_views_workflow_step_id_fkey FOREIGN KEY (workflow_step_id) REFERENCES public.workflow_steps(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.template_labels
    ADD CONSTRAINT template_labels_label_definition_id_fkey FOREIGN KEY (label_definition_id) REFERENCES public.label_definitions(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.template_labels
    ADD CONSTRAINT template_labels_label_value_id_label_definition_id_fkey FOREIGN KEY (label_value_id, label_definition_id) REFERENCES public.label_values(id, label_definition_id) ON DELETE CASCADE;

ALTER TABLE ONLY public.template_labels
    ADD CONSTRAINT template_labels_template_id_fkey FOREIGN KEY (template_id) REFERENCES public.templates(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.templates
    ADD CONSTRAINT templates_customer_id_fkey FOREIGN KEY (customer_id) REFERENCES public.customers(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.templates
    ADD CONSTRAINT templates_settings_profile_id_fkey FOREIGN KEY (settings_profile_id) REFERENCES public.settings_profiles(id);

ALTER TABLE ONLY public.templates
    ADD CONSTRAINT templates_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.tenant_delete_people
    ADD CONSTRAINT tenant_delete_people_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.tenants
    ADD CONSTRAINT tenants_client_tenant_id_fkey FOREIGN KEY (client_tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.tenants
    ADD CONSTRAINT tenants_test_of_fkey FOREIGN KEY (test_of) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.term_bases
    ADD CONSTRAINT term_bases_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.term_bases
    ADD CONSTRAINT term_bases_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.term_concept
    ADD CONSTRAINT term_concept_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.term
    ADD CONSTRAINT term_concept_id_fkey FOREIGN KEY (concept_id) REFERENCES public.term_concept(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.term_concept
    ADD CONSTRAINT term_concept_term_base_id_fkey FOREIGN KEY (term_base_id) REFERENCES public.term_bases(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.term_concept
    ADD CONSTRAINT term_concept_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.term
    ADD CONSTRAINT term_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.term
    ADD CONSTRAINT term_updated_by_fkey FOREIGN KEY (updated_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.tm_collections
    ADD CONSTRAINT tm_collections_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.tm_collections
    ADD CONSTRAINT tm_collections_customer_id_fkey FOREIGN KEY (customer_id) REFERENCES public.customers(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.tm_collections
    ADD CONSTRAINT tm_collections_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.tm_import_conflicts
    ADD CONSTRAINT tm_import_conflicts_entry_id_fkey FOREIGN KEY (entry_id) REFERENCES public.translation_memory(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.tm_import_conflicts
    ADD CONSTRAINT tm_import_conflicts_import_id_fkey FOREIGN KEY (import_id) REFERENCES public.tm_imports(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.tm_import_conflicts
    ADD CONSTRAINT tm_import_conflicts_resolved_by_fkey FOREIGN KEY (resolved_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.tm_import_conflicts
    ADD CONSTRAINT tm_import_conflicts_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.tm_import_conflicts
    ADD CONSTRAINT tm_import_conflicts_tm_id_fkey FOREIGN KEY (tm_id) REFERENCES public.tm_collections(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.tm_import_units
    ADD CONSTRAINT tm_import_units_import_id_fkey FOREIGN KEY (import_id) REFERENCES public.tm_imports(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.tm_imports
    ADD CONSTRAINT tm_imports_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.tm_imports
    ADD CONSTRAINT tm_imports_tm_id_fkey FOREIGN KEY (tm_id) REFERENCES public.tm_collections(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.tm_profiles
    ADD CONSTRAINT tm_profiles_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.tm_profiles
    ADD CONSTRAINT tm_profiles_settings_profile_id_fkey FOREIGN KEY (settings_profile_id) REFERENCES public.settings_profiles(id);

ALTER TABLE ONLY public.tm_profiles
    ADD CONSTRAINT tm_profiles_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.translation_history
    ADD CONSTRAINT translation_history_ai_engine_id_fkey FOREIGN KEY (ai_engine_id) REFERENCES public.ai_engines(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.translation_history
    ADD CONSTRAINT translation_history_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.translation_history
    ADD CONSTRAINT translation_history_job_step_assignment_id_fkey FOREIGN KEY (job_step_assignment_id) REFERENCES public.job_step_assignments(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.translation_history
    ADD CONSTRAINT translation_history_mt_engine_id_fkey FOREIGN KEY (mt_engine_id) REFERENCES public.mt_engines(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.translation_history
    ADD CONSTRAINT translation_history_tm_entry_id_fkey FOREIGN KEY (tm_entry_id) REFERENCES public.translation_memory(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.translation_history
    ADD CONSTRAINT translation_history_tm_id_fkey FOREIGN KEY (tm_id) REFERENCES public.tm_collections(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.translation_history
    ADD CONSTRAINT translation_history_translation_id_fkey FOREIGN KEY (translation_id) REFERENCES public.translations(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.translation_holds
    ADD CONSTRAINT translation_holds_job_id_fkey FOREIGN KEY (job_id) REFERENCES public.jobs(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.translation_holds
    ADD CONSTRAINT translation_holds_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.translation_holds
    ADD CONSTRAINT translation_holds_translation_id_fkey FOREIGN KEY (translation_id) REFERENCES public.translations(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.translation_holds
    ADD CONSTRAINT translation_holds_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.translation_memory_history
    ADD CONSTRAINT translation_memory_history_changed_by_user_id_fkey FOREIGN KEY (changed_by_user_id) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.translation_memory_history
    ADD CONSTRAINT translation_memory_history_entry_id_fkey FOREIGN KEY (entry_id) REFERENCES public.translation_memory(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.translation_memory
    ADD CONSTRAINT translation_memory_project_id_fkey FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.translation_memory
    ADD CONSTRAINT translation_memory_tm_id_fkey FOREIGN KEY (tm_id) REFERENCES public.tm_collections(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.translation_step_statuses
    ADD CONSTRAINT translation_step_statuses_job_step_assignment_id_fkey FOREIGN KEY (job_step_assignment_id) REFERENCES public.job_step_assignments(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.translation_step_statuses
    ADD CONSTRAINT translation_step_statuses_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.translation_step_statuses
    ADD CONSTRAINT translation_step_statuses_translation_id_fkey FOREIGN KEY (translation_id) REFERENCES public.translations(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.translations
    ADD CONSTRAINT translations_edited_by_fkey FOREIGN KEY (edited_by) REFERENCES public.users(id);

ALTER TABLE ONLY public.translations
    ADD CONSTRAINT translations_segment_id_fkey FOREIGN KEY (segment_id) REFERENCES public.segments(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.user_appearance
    ADD CONSTRAINT user_appearance_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.user_language_pairs
    ADD CONSTRAINT user_language_pairs_membership_fkey FOREIGN KEY (user_id, tenant_id) REFERENCES public.memberships(user_id, tenant_id) ON DELETE CASCADE;

ALTER TABLE ONLY public.user_language_pairs
    ADD CONSTRAINT user_language_pairs_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.user_recovery_codes
    ADD CONSTRAINT user_recovery_codes_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_last_tenant_id_fkey FOREIGN KEY (last_tenant_id) REFERENCES public.tenants(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.workflow_definition_steps
    ADD CONSTRAINT workflow_definition_steps_default_assignee_fkey FOREIGN KEY (default_assignee) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.workflow_definition_steps
    ADD CONSTRAINT workflow_definition_steps_step_definition_id_fkey FOREIGN KEY (step_definition_id) REFERENCES public.step_definitions(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.workflow_definition_steps
    ADD CONSTRAINT workflow_definition_steps_workflow_id_fkey FOREIGN KEY (workflow_id) REFERENCES public.workflows(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.workflow_step_assignments
    ADD CONSTRAINT workflow_step_assignments_workflow_step_id_fkey FOREIGN KEY (workflow_step_id) REFERENCES public.workflow_steps(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.workflow_steps
    ADD CONSTRAINT workflow_steps_ai_router_id_fkey FOREIGN KEY (ai_router_id) REFERENCES public.ai_routers(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.workflow_steps
    ADD CONSTRAINT workflow_steps_default_assignee_fkey FOREIGN KEY (default_assignee) REFERENCES public.users(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.workflow_steps
    ADD CONSTRAINT workflow_steps_default_vendor_tenant_id_fkey FOREIGN KEY (default_vendor_tenant_id) REFERENCES public.tenants(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.workflow_steps
    ADD CONSTRAINT workflow_steps_settings_profile_id_fkey FOREIGN KEY (settings_profile_id) REFERENCES public.settings_profiles(id) ON DELETE CASCADE;

ALTER TABLE ONLY public.workflow_steps
    ADD CONSTRAINT workflow_steps_step_definition_id_fkey FOREIGN KEY (step_definition_id) REFERENCES public.step_definitions(id) ON DELETE SET NULL;

ALTER TABLE ONLY public.workflows
    ADD CONSTRAINT workflows_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE;

-- Built-in profiles, with fixed ids. tm_index_state takes its defaults: its
-- db_id must differ in every database.
INSERT INTO public.filter_builtin_profiles (id, builtin_key, name, format, description, options) VALUES (1, 'builtin:html-default@1', 'Default', 'html', 'Text, image and link titles, form placeholders and the meta description. Code in <pre> stays as is.', '{}');
INSERT INTO public.filter_builtin_profiles (id, builtin_key, name, format, description, options) VALUES (2, 'builtin:xml-default@1', 'Default', 'xml', 'Every element with text. translate="no" and translatable="false" skip an element.', '{}');
INSERT INTO public.filter_builtin_profiles (id, builtin_key, name, format, description, options) VALUES (3, 'builtin:json_i18n-default@1', 'Default', 'json_i18n', 'Tags in strings become protected tags.', '{"inline_html": true}');
INSERT INTO public.filter_builtin_profiles (id, builtin_key, name, format, description, options) VALUES (4, 'builtin:json_i18n-plain@1', 'Plain text strings', 'json_i18n', 'Strings are plain text: no tags, exported as written.', '{"inline_html": false}');
INSERT INTO public.filter_builtin_profiles (id, builtin_key, name, format, description, options) VALUES (5, 'builtin:po-default@1', 'Default', 'po', 'Tags in strings become protected tags.', '{"inline_html": true}');
INSERT INTO public.filter_builtin_profiles (id, builtin_key, name, format, description, options) VALUES (6, 'builtin:po-plain@1', 'Plain text strings', 'po', 'Strings are plain text: no tags, exported as written.', '{"inline_html": false}');
INSERT INTO public.filter_builtin_profiles (id, builtin_key, name, format, description, options) VALUES (7, 'builtin:txt-default@1', 'Default', 'txt', 'Tags in lines become protected tags.', '{"inline_html": true}');
INSERT INTO public.filter_builtin_profiles (id, builtin_key, name, format, description, options) VALUES (8, 'builtin:txt-plain@1', 'Plain text strings', 'txt', 'Lines are plain text: no tags, exported as written.', '{"inline_html": false}');
INSERT INTO public.filter_builtin_profiles (id, builtin_key, name, format, description, options) VALUES (9, 'builtin:xlsx-default@1', 'Default', 'xlsx', 'Columns are read from row 1. Tags in cells become protected tags.', '{"inline_html": true}');
INSERT INTO public.filter_builtin_profiles (id, builtin_key, name, format, description, options) VALUES (10, 'builtin:xlsx-plain@1', 'Plain text strings', 'xlsx', 'Columns are read from row 1. Cells are plain text: no tags, exported as written.', '{"inline_html": false}');
INSERT INTO public.filter_builtin_profiles (id, builtin_key, name, format, description, options) VALUES (11, 'builtin:markdown-default@1', 'Default', 'markdown', 'Headings, paragraphs and list items. Template code in {% … %} and {{ … }} and HTML tags become protected tags.', '{"tag_patterns": [{"name": "Template tag", "pattern": "\\{%[\\s\\S]*?%\\}"}, {"name": "Template output", "pattern": "\\{\\{[\\s\\S]*?\\}\\}"}, {"name": "HTML tag", "pattern": "</?[A-Za-z][A-Za-z0-9-]*(?:\\s[^<>]*)?/?>"}]}');
INSERT INTO public.filter_builtin_profiles (id, builtin_key, name, format, description, options) VALUES (12, 'builtin:mdx-default@1', 'Default', 'mdx', 'Front matter title and description, Markdown blocks, text in JSX elements and their text attributes. HTML and JSX tags, { } expressions and HTML entities inside text become protected tags.', '{"tag_patterns": [{"name": "HTML or JSX tag", "pattern": "</?[A-Za-z][A-Za-z0-9.:_-]*(?:\\s[^<>]*)?/?>"}, {"name": "JSX expression", "pattern": "\\{[^{}\\n]*\\}"}, {"name": "HTML entity", "pattern": "&(?:[A-Za-z][A-Za-z0-9]*|#[0-9]+|#[xX][0-9A-Fa-f]+);"}]}');
INSERT INTO public.filter_builtin_profiles (id, builtin_key, name, format, description, options) VALUES (13, 'builtin:svg-default@1', 'Default', 'svg', 'Every text, and the drawing''s title and description. translate="no" skips an element.', '{"svg": {"no_translate": [{"name": "translate", "value": "no"}], "skip_elements": [], "title_and_desc": true}}');
INSERT INTO public.segmentation_builtin_profiles (id, builtin_key, name, source_language, description, definition) VALUES (3, 'builtin:de@1', 'German', 'de', 'German abbreviations (Unicode CLDR, curated) and sentence-ending punctuation.', '{"mode": "sentence", "rules": [{"after": "", "break": false, "before": "(?:^|\\P{L})\\p{Ll}\\."}, {"after": "[\\t\\n\\v\\f\\r\\x{85}\\p{Z}]+\\p{L}", "break": false, "before": "(?:^|[^\\p{L}\\p{N}])\\p{Nd}{1,3}\\."}, {"after": "[\\t\\n\\v\\f\\r\\x{85}\\p{Z}]+[\\p{Lu}\\p{Lt}\\p{Lo}\\p{Nd}\\p{Ps}\\p{Pi}\"''¿¡]", "break": true, "before": "[.!?…][\\p{Pe}\\p{Pf}\"'']*"}, {"after": "[^\\p{Pe}\\p{Pf}。！？｡]", "break": true, "before": "[。！？｡]"}], "abbreviations": ["Alt", "Di", "Ges", "frz", "entspr", "Gebr", "erw", "Frl", "Inh", "k.u.k", "Ca", "J.D", "Ausg", "evtl", "So", "i.B", "s.a", "kgl", "Sept", "o.B", "Sa", "ev", "Dez", "am", "i.R", "eigtl", "i.J", "u.U", "G", "z.Hd", "u.A.w.g", "Kl", "Spezif", "Obj", "Ing", "D. h", "Folg", "i.A", "Msp", "U.U", "Chr", "R", "Einh", "schwäb", "Vgl", "Aug", "Dipl.-Ing", "W", "B", "U. U", "J", "Fa", "Mo", "n.u.Z", "Op", "Mrd", "e.h", "Hr", "Hrn", "Ztr", "k. u. k", "Bibl", "d.Ä", "b", "M", "i.H", "v.R.w", "o.A", "St", "Dr", "Fn", "Abs", "Rd", "Dtzd", "Jahrh", "Z", "Std", "n. Chr", "möbl", "tägl", "gest", "gesch", "z.B", "Hbf", "Abt", "A.M", "e.Wz", "v.T", "Nov", "z", "Prot", "U.S", "Wg", "u.v.a", "Adr", "ggf", "ggfs", "Jan", "O", "Rel", "od", "Pfd", "a.a.O", "p.Adr", "P", "Gem", "v. Chr", "z.Z", "S.A", "i.V", "verh", "Ausschl", "m.W", "Dir", "Verf", "Sek", "r", "Chin", "Feb", "Int", "Sep", "Gesch", "schweiz", "Bed", "a.Rh", "jew", "vgl", "a.M", "Str", "exkl", "gek", "Erf", "u.Ä", "ehem", "näml", "u. Z", "v. u. Z", "sog", "C", "Dipl.-Kfm", "mtl", "Hrsg", "Qu", "röm", "u", "U", "Adj", "Kap", "hpts", "a.D", "gedr", "Best", "N", "v.u.Z", "Phys", "Fr", "d.J", "Reg.-Bez", "m.E", "schles", "Ltd", "südd", "inkl", "geb", "Ggf", "Inc", "kath", "kfm", "Nr", "Proz", "Dim", "verw", "Reg", "Dat", "Evtl", "led", "F", "Schr", "Do", "PIN", "Z. Zt", "v.Chr", "Tägl", "s", "amtl", "Temp", "Mind", "e.V", "Abw", "P.M", "F.f", "a.a.S", "Mod", "Co", "Min", "Allg", "Geograph", "Jr", "Urspr", "Apr", "Z. B", "v.H", "A", "einschl", "Trans", "zzgl", "StR", "Fam", "I", "jhrl", "u.a", "Ben", "o.g", "Kfm", "Konv", "Mi", "L", "beil", "T", "Ursprüngl", "röm.-kath", "Okt", "u.ä", "Tel", "D", "Ber", "Kop", "Mio", "Y", "U.S.A", "v. H", "Forts. f", "Rep", "Hptst", "österr"], "number_abbreviations": ["Nr", "Abb", "Art", "Bd", "Kap", "Tab", "Abschn"]}');
INSERT INTO public.segmentation_builtin_profiles (id, builtin_key, name, source_language, description, definition) VALUES (4, 'builtin:en@1', 'English', 'en', 'English abbreviations (Unicode CLDR, curated) and sentence-ending punctuation.', '{"mode": "sentence", "rules": [{"after": "", "break": false, "before": "(?:^|\\P{L})\\p{Ll}\\."}, {"after": "[\\t\\n\\v\\f\\r\\x{85}\\p{Z}]+[\\p{Lu}\\p{Lt}\\p{Lo}\\p{Nd}\\p{Ps}\\p{Pi}\"''¿¡]", "break": true, "before": "[.!?…][\\p{Pe}\\p{Pf}\"'']*"}, {"after": "[^\\p{Pe}\\p{Pf}。！？｡]", "break": true, "before": "[。！？｡]"}], "abbreviations": ["L.P", "Alt", "Approx", "E.G", "O", "Maj", "Misc", "P.O", "J.D", "Jam", "Dec", "Sept", "MR", "G", "D.C", "M.T", "Hz", "Mrs", "Var", "N.V", "Aug", "B", "S.A", "Num", "M.I.T", "Org", "Cont", "U", "Mart", "Fn", "Abs", "Lt", "Z", "E", "Kb", "Est", "A.M", "L.A", "Prof", "U.S", "Nov", "Ph.D", "Mar", "I.T", "exec", "Jan", "N.Y", "X", "Md", "vs", "D.A", "A.D", "R.L", "P.M", "M.R", "Cap", "Feb", "Exec", "I.e", "Sep", "Gb", "K", "U.S.C", "Mt", "S", "A.S", "C.O.D", "Capt", "Col", "C.F", "Adj", "I.D", "Mgr", "R.T", "B.V", "M", "Conn", "Yr", "Rev", "Phys", "pp", "Ms", "Sgt", "J.K", "Nr", "Jun", "Fri", "S.A.R", "Lev", "Lt.Cdr", "F", "Id", "Mr", "Dept", "Pvt", "Hon.B.A", "Q", "Mb", "Min", "J.B", "S.p.A", "a.m", "Comm", "VS", "L", "PP", "P.V", "T", "K.R", "Etc", "D", "Adv", "E.g", "U.S.A", "S.E", "Rep", "Sq", "e.g", "i.e", "etc", "cf", "al", "approx", "esp", "incl", "misc", "viz", "ca", "resp", "dept", "Dr", "Jr", "Sr", "Inc", "Ltd", "Co", "Corp", "Bros", "Gen", "Gov", "Sen", "St", "Apr", "Jul", "Oct", "Mon", "Tue", "Tues", "Wed", "Thu", "Thur", "Thurs", "Sat"], "number_abbreviations": ["No", "no", "Nos", "nos", "nr", "Fig", "fig", "Figs", "figs", "Vol", "vol", "Ch", "ch", "Sec", "sec", "Art", "art", "Eq", "eq", "Ref", "ref", "Tab", "tab", "Para", "para", "Pt", "pt", "Op", "op"]}');
INSERT INTO public.segmentation_builtin_profiles (id, builtin_key, name, source_language, description, definition) VALUES (5, 'builtin:es@1', 'Spanish', 'es', 'Spanish abbreviations (Unicode CLDR, curated) and sentence-ending punctuation.', '{"mode": "sentence", "rules": [{"after": "", "break": false, "before": "(?:^|\\P{L})\\p{Ll}\\."}, {"after": "[\\t\\n\\v\\f\\r\\x{85}\\p{Z}]+[\\p{Lu}\\p{Lt}\\p{Lo}\\p{Nd}\\p{Ps}\\p{Pi}\"''¿¡]", "break": true, "before": "[.!?…][\\p{Pe}\\p{Pf}\"'']*"}, {"after": "[^\\p{Pe}\\p{Pf}。！？｡]", "break": true, "before": "[。！？｡]"}], "abbreviations": ["Rdos", "JJ.OO", "Sres", "fig", "may", "RR.HH", "oct", "cap", "mié", "doc", "Excmo", "Trab", "Excmos", "Inc", "FF.CC", "DC", "ago", "trad", "SA", "Rvdos", "ed", "Exmo", "jul", "col", "Srtas", "ene", "Rol", "Fabric", "Comm", "vid", "Da", "dic", "ss", "abr", "ntra", "Sra", "dtor", "cf", "dom", "prov", "Emm", "Sr", "licdo", "p.ej", "bol", "figs", "Vda", "Dr", "ntro", "Desv", "O.M", "Ldo", "Drs", "sáb", "feb", "Ltda", "Lcda", "Exma", "C.V", "SS.MM", "Lda", "U.S", "hnos", "R.D", "Korn", "v.gr", "vs", "Ilmas", "Rdo", "ej", "vie", "jue", "a. C", "Ilmos", "e. c", "Excma", "afma", "licda", "Em", "K", "sras", "MM", "fund", "Mons", "Lcdo", "afmo", "C", "A.C", "dptos", "Col", "Srta", "Av", "Ant", "depto", "H.P", "D", "M", "C.P", "Rev", "Rvdmos", "Fr", "Ilmo", "afmos", "Ltd", "afmas", "prof", "lun", "SS.AA", "nov", "mss", "Dña", "Seg", "Rvdmo", "Reg", "ms", "Sras", "sres", "U.S.A", "Sta", "Sdad", "Dra", "srs", "R.U", "deptos", "dpto", "jun", "bco", "Cía", "Id", "Mr", "e.g", "C.S", "Excmas", "Dª", "Rvdo", "Lic", "cfr", "Corp", "Dto", "Ilma", "L", "PP", "d. C", "Ltdo", "mtro", "Mrs", "Desc", "Avda", "Exmas", "a. e. c", "Exmos", "AA", "Sto", "CA", "sept", "Exc", "c/c"], "number_abbreviations": ["núm", "Núm", "pág", "Pág", "cap", "Cap", "art", "Art", "vol", "Vol"]}');
INSERT INTO public.segmentation_builtin_profiles (id, builtin_key, name, source_language, description, definition) VALUES (6, 'builtin:fr@1', 'French', 'fr', 'French abbreviations (Unicode CLDR, curated) and sentence-ending punctuation.', '{"mode": "sentence", "rules": [{"after": "", "break": false, "before": "(?:^|\\P{L})\\p{Ll}\\."}, {"after": "[\\t\\n\\v\\f\\r\\x{85}\\p{Z}]+[\\p{Lu}\\p{Lt}\\p{Lo}\\p{Nd}\\p{Ps}\\p{Pi}\"''¿¡]", "break": true, "before": "[.!?…][\\p{Pe}\\p{Pf}\"'']*"}, {"after": "[^\\p{Pe}\\p{Pf}。！？｡]", "break": true, "before": "[。！？｡]"}], "abbreviations": ["aux", "config", "collab", "M", "dim", "imprim", "oct", "syst", "bull", "MM", "doc", "P.O", "hôp", "juil", "broch", "adr", "symb", "C", "anc", "voit", "Jr", "graph", "dir", "éd", "fig", "édit", "niv", "quart", "cam", "éval", "anon", "réf", "Prof", "févr", "indus", "DC", "équiv", "illustr", "acoust", "nov", "L", "U.S", "S.M.A.R.T", "sept", "avr", "dest", "P.-D. G", "ill", "coll", "encycl", "ven", "P", "lun", "Inc", "sam", "D", "append", "categ", "janv", "S.A", "imm", "U.S.A", "mar", "exempl", "déc", "ann", "U", "synth", "dict", "av. J.-C", "W", "Op", "ap. J.-C", "gouv", "trav. publ"], "number_abbreviations": ["no", "No", "p", "pp", "art", "Art", "vol", "Vol", "chap", "Chap"]}');
INSERT INTO public.segmentation_builtin_profiles (id, builtin_key, name, source_language, description, definition) VALUES (7, 'builtin:it@1', 'Italian', 'it', 'Italian abbreviations (Unicode CLDR, curated) and sentence-ending punctuation.', '{"mode": "sentence", "rules": [{"after": "", "break": false, "before": "(?:^|\\P{L})\\p{Ll}\\."}, {"after": "[\\t\\n\\v\\f\\r\\x{85}\\p{Z}]+[\\p{Lu}\\p{Lt}\\p{Lo}\\p{Nd}\\p{Ps}\\p{Pi}\"''¿¡]", "break": true, "before": "[.!?…][\\p{Pe}\\p{Pf}\"'']*"}, {"after": "[^\\p{Pe}\\p{Pf}。！？｡]", "break": true, "before": "[。！？｡]"}], "abbreviations": ["N.B", "div", "a.C", "fig", "d.p.R", "c.c.p", "Cfr", "vol", "Geom", "O.d.G", "S.p.A", "ver", "N.d.A", "dott", "arch", "d.C", "N.d.T", "rag", "Sig", "Mod", "pag", "dr", "tav", "N.d.E", "DC", "mitt", "Ing", "int", "C.P", "ag", "L", "U.S", "S.M.A.R.T", "p.i", "tab", "Ltd", "Liv", "D", "U.S.A", "sez", "avv", "S.A.R", "p"], "number_abbreviations": ["n", "N", "art", "Art", "cap", "Cap", "pag", "vol", "Vol"]}');
INSERT INTO public.segmentation_builtin_profiles (id, builtin_key, name, source_language, description, definition) VALUES (8, 'builtin:pt@1', 'Portuguese', 'pt', 'Portuguese abbreviations (Unicode CLDR, curated) and sentence-ending punctuation.', '{"mode": "sentence", "rules": [{"after": "", "break": false, "before": "(?:^|\\P{L})\\p{Ll}\\."}, {"after": "[\\t\\n\\v\\f\\r\\x{85}\\p{Z}]+[\\p{Lu}\\p{Lt}\\p{Lo}\\p{Nd}\\p{Ps}\\p{Pi}\"''¿¡]", "break": true, "before": "[.!?…][\\p{Pe}\\p{Pf}\"'']*"}, {"after": "[^\\p{Pe}\\p{Pf}。！？｡]", "break": true, "before": "[。！？｡]"}], "abbreviations": ["psicol", "fig", "compl", "rep", "cap", "doc", "fisiol", "dipl", "astron", "port", "eletrôn", "geom", "mov", "ago", "trad", "arquit", "dez", "ed", "apt", "Exmo", "col", "ff", "univ", "res", "R", "transp", "l", "des", "fev", "abr", "liter", "lat", "Dir", "cf", "adm", "fot", "p.m", "P.M", "créd", "jur", "anat", "dir", "end", "fís", "E", "Est", "cont", "matem", "Drs", "gên", "neol", "pág", "índ", "Ltda", "Exma", "esp", "ingl", "tecnol", "Mar", "símb", "Pe", "pal", "filos", "V.T", "fasc", "vs", "mai", "S.A", "profa", "N.Sra", "r.s.v.p", "cel", "mat", "abrev", "out", "long", "aux", "arit", "aer", "jul", "lin", "S", "méd", "odontol", "org", "A.C", "jun", "déb", "Av", "álg", "sup", "fl", "odont", "caps", "relat", "organiz", "hist", "Fr", "Ilmo", "fem", "ap", "Ltd", "pol", "séc", "prof", "cx", "nov", "quím", "mús", "agric", "W.C", "fr", "cat", "jan", "pron", "rel", "autom", "Sta", "Dra", "p", "tel", "div", "p. ex", "a.C", "bras", "Alm", "Dr", "comp", "pq", "arqueol", "náut", "biogr", "f", "círc", "fac", "d.C", "apart", "ex", "Jr", "set", "tec", "sociol", "gram", "ind", "Ilma", "vol", "eng", "rod", "Ph.D", "Dras", "pp", "elem", "máq", "cód", "eletr", "prod", "ref", "fil", "a.m", "obs", "N.T", "contab", "Sto", "lit", "educ", "desc", "próx"], "number_abbreviations": ["n", "N", "art", "Art", "cap", "Cap", "pág", "vol", "Vol"]}');
INSERT INTO public.segmentation_builtin_profiles (id, builtin_key, name, source_language, description, definition) VALUES (9, 'builtin:ru@1', 'Russian', 'ru', 'Russian abbreviations (Unicode CLDR, curated) and sentence-ending punctuation.', '{"mode": "sentence", "rules": [{"after": "", "break": false, "before": "(?:^|\\P{L})\\p{Ll}\\."}, {"after": "[\\t\\n\\v\\f\\r\\x{85}\\p{Z}]+[\\p{Lu}\\p{Lt}\\p{Lo}\\p{Nd}\\p{Ps}\\p{Pi}\"''¿¡]", "break": true, "before": "[.!?…][\\p{Pe}\\p{Pf}\"'']*"}, {"after": "[^\\p{Pe}\\p{Pf}。！？｡]", "break": true, "before": "[。！？｡]"}], "abbreviations": ["руб", "янв", "до н. э", "сент", "тел", "дек", "февр", "нояб", "апр", "н. э", "окт", "тыс", "авг", "проф", "н.э", "кв", "ул", "отд"], "number_abbreviations": ["с", "стр", "рис", "гл", "т", "ст", "п"]}');
INSERT INTO public.segmentation_builtin_profiles (id, builtin_key, name, source_language, description, definition) VALUES (10, 'builtin:th@1', 'Thai', 'th', 'Thai has no sentence-ending punctuation, so each paragraph is one segment.', '{"mode": "paragraph", "rules": [], "abbreviations": [], "number_abbreviations": []}');
INSERT INTO public.segmentation_builtin_profiles (id, builtin_key, name, source_language, description, definition) VALUES (1, 'builtin:default@1', 'Default', '', 'Sentence-ending punctuation of many scripts. Full-width 。！？ end a sentence without a following space.', '{"mode": "sentence", "rules": [{"after": "", "break": false, "before": "(?:^|\\P{L})\\p{Ll}\\."}, {"after": "[\\t\\n\\v\\f\\r\\x{85}\\p{Z}]+[\\p{Lu}\\p{Lt}\\p{Lo}\\p{Nd}\\p{Ps}\\p{Pi}\"''¿¡]", "break": true, "before": "[.!?…][\\p{Pe}\\p{Pf}\"'']*"}, {"after": "[^\\p{Pe}\\p{Pf}。！？｡]", "break": true, "before": "[。！？｡]"}, {"after": "[\\t\\n\\v\\f\\r\\x{85}\\p{Z}]+\\S", "break": true, "before": "[؟۔।॥][\\p{Pe}\\p{Pf}\"'']*"}], "abbreviations": [], "number_abbreviations": []}');
INSERT INTO public.segmentation_builtin_profiles (id, builtin_key, name, source_language, description, definition) VALUES (2, 'builtin:conservative@1', 'Conservative', '', 'Breaks only after . ! ? or : followed by a space and a capital letter, digit or opening bracket or quote. Few, long segments; suits technical documentation.', '{"mode": "sentence", "rules": [{"after": "", "break": false, "before": "(?:^|\\P{L})\\p{Ll}\\."}, {"after": "", "break": false, "before": "(?:^|\\P{L})(?:[Ee][Tt][Cc]|[Ff][Iiİ][Gg]|[Ff][Iiİ][Gg][Ss]|[Aa][Pp][Pp][Rr][Oo][Xx]|[Vv][Ss]|[Cc][Ff]|[Dd][Rr]|[Mm][Rr]|[Mm][Rr][Ss]|[Pp][Rr][Oo][Ff]|[Iiİ][Nn][Cc]|[Ll][Tt][Dd]|[Cc][Hh][Aa][Pp])\\."}, {"after": "[\\t\\n\\v\\f\\r\\x{85}\\p{Z}]+[\\p{Lu}\\p{Nd}(\\[{\"''«“‘]", "break": true, "before": "[.!?:]"}], "abbreviations": [], "number_abbreviations": []}');
INSERT INTO public.tm_index_state DEFAULT VALUES;
SELECT pg_catalog.setval('public.filter_profile_id_seq', 13, true);
SELECT pg_catalog.setval('public.segmentation_profile_id_seq', 10, true);

-- goose records the version in this transaction, by an unqualified table name.
RESET search_path;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    RAISE EXCEPTION 'the first migration cannot be rolled back: it would drop every table; restore a backup, or drop the database';
END
$$;
-- +goose StatementEnd
