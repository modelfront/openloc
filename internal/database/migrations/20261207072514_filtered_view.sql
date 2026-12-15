-- +goose Up
-- A filtered view joins the segments of several tasks (one workflow step of
-- several jobs of one project and target language) into one pool, and
-- shares the pool out as new tasks by filter: repetitions, a TM match range,
-- and the rest. The joined tasks ("initial tasks") have no assignee of their
-- own while in a view; the created tasks have.
-- deploy-safe: new tables and functions; the old code never reads them.
CREATE TABLE task_views (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    project_id bigint NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    target_language text NOT NULL,
    workflow_step_id bigint NOT NULL REFERENCES workflow_steps(id) ON DELETE CASCADE,
    created_by bigint REFERENCES users(id) ON DELETE SET NULL,
    -- creating: the worker is matching the segments to the created tasks;
    -- ready: the tasks can be worked; failed: failure_reason says why, and a
    -- manager cancels the view; cancelling: the worker is putting the
    -- segments back, then removes the view; a cancelling view always ends
    -- removed.
    state text NOT NULL DEFAULT 'creating' CHECK (state IN ('creating', 'ready', 'failed', 'cancelling')),
    failure_reason text,
    -- When the view became ready: the periodic sweep counts the confirmed
    -- segments of recently ready views again.
    ready_at timestamp with time zone,
    -- When the view's files began to move on, every created task completed.
    -- A done view is never cancelled, even after a send back reopens its
    -- joined tasks.
    done_at timestamp with time zone,
    -- When a segment of the view's files was first split or joined (or a
    -- join undone) while the view was in progress: the view's copy no
    -- longer matches the file, so the view is never cancelled.
    segments_changed_at timestamp with time zone,
    -- Who cancelled the view, for its History line; NULL for nobody.
    cancelled_by bigint REFERENCES users(id) ON DELETE SET NULL,
    created_at timestamp with time zone NOT NULL DEFAULT now(),
    updated_at timestamp with time zone NOT NULL DEFAULT now()
);
CREATE INDEX idx_task_views_project ON task_views (tenant_id, project_id);
CREATE INDEX idx_task_views_ready_at ON task_views (ready_at) WHERE state = 'ready';
CREATE INDEX idx_task_views_cancelling ON task_views (updated_at) WHERE state = 'cancelling';

-- The initial tasks of a view. A task is in at most one view.
-- rest_segments: how many of the task's segments are in the view's rest
-- task (no row in task_view_rows), counted when the view is created, so
-- finding the rest task's files reads no segment.
CREATE TABLE task_view_members (
    task_view_id bigint NOT NULL REFERENCES task_views(id) ON DELETE CASCADE,
    job_step_assignment_id bigint NOT NULL UNIQUE REFERENCES job_step_assignments(id) ON DELETE CASCADE,
    rest_segments integer NOT NULL DEFAULT 0 CHECK (rest_segments >= 0),
    PRIMARY KEY (task_view_id, job_step_assignment_id)
);

-- The tasks a view created, in the order the manager listed them. A segment
-- that matches several filters is in the first of them. segments and words
-- are counted when the view is created: membership never changes after.
CREATE TABLE task_view_tasks (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    task_view_id bigint NOT NULL REFERENCES task_views(id) ON DELETE CASCADE,
    task_order integer NOT NULL CHECK (task_order >= 0),
    kind text NOT NULL CHECK (kind IN ('repetitions', 'tm_match', 'rest')),
    min_match smallint,
    max_match smallint,
    assigned_to bigint REFERENCES users(id) ON DELETE SET NULL,
    deadline timestamp with time zone,
    status text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'completed')),
    completed_at timestamp with time zone,
    completed_by bigint REFERENCES users(id) ON DELETE SET NULL,
    segments integer NOT NULL DEFAULT 0 CHECK (segments >= 0),
    words integer NOT NULL DEFAULT 0 CHECK (words >= 0),
    created_at timestamp with time zone NOT NULL DEFAULT now(),
    updated_at timestamp with time zone NOT NULL DEFAULT now(),
    UNIQUE (task_view_id, task_order),
    CHECK ((kind = 'tm_match') = (min_match IS NOT NULL AND max_match IS NOT NULL)),
    CHECK (min_match IS NULL OR (min_match >= 0 AND max_match <= 101 AND min_match <= max_match))
);
CREATE UNIQUE INDEX idx_task_view_tasks_one_rest ON task_view_tasks (task_view_id) WHERE kind = 'rest';
CREATE INDEX idx_task_view_tasks_user ON task_view_tasks (assigned_to, status);

-- Which created task holds each segment position of an initial task.
-- Written once, when the view is created. A position with no row is in the
-- view's rest task.
CREATE TABLE task_view_rows (
    job_step_assignment_id bigint NOT NULL REFERENCES task_view_members(job_step_assignment_id) ON DELETE CASCADE,
    position integer NOT NULL,
    task_view_task_id bigint NOT NULL REFERENCES task_view_tasks(id) ON DELETE CASCADE,
    PRIMARY KEY (job_step_assignment_id, position)
);
CREATE INDEX idx_task_view_rows_task ON task_view_rows (task_view_task_id);

-- The confirmed segments (status other than needs_review) of each created
-- task, per joined task, so a list reads a few stored numbers. The build of
-- the view counts them; the triggers below keep them up to date in the same
-- transaction as every change of a translation's status.
CREATE TABLE task_view_progress (
    job_step_assignment_id bigint NOT NULL REFERENCES task_view_members(job_step_assignment_id) ON DELETE CASCADE,
    task_view_task_id bigint NOT NULL REFERENCES task_view_tasks(id) ON DELETE CASCADE,
    confirmed integer NOT NULL DEFAULT 0,
    PRIMARY KEY (job_step_assignment_id, task_view_task_id)
);
CREATE INDEX idx_task_view_progress_task ON task_view_progress (task_view_task_id);

-- The created task that holds a segment position of an initial task: its
-- row, else the view's rest task. NULL when the task is in no view.
-- +goose StatementBegin
CREATE FUNCTION task_view_task_of(p_task_id bigint, p_position integer) RETURNS bigint
LANGUAGE sql STABLE AS $$
    SELECT COALESCE(
        (SELECT r.task_view_task_id FROM task_view_rows r
         WHERE r.job_step_assignment_id = p_task_id AND r.position = p_position),
        (SELECT vt.id FROM task_view_members m
         JOIN task_view_tasks vt ON vt.task_view_id = m.task_view_id AND vt.kind = 'rest'
         WHERE m.job_step_assignment_id = p_task_id))
$$;
-- +goose StatementEnd

-- The created task of a ready filtered view that holds each segment, per
-- language: its row in task_view_rows, else the view's rest task. Only a
-- job whose current task is joined in the view has one, as the editor reads
-- it. A plain view, so the planner inlines it. A query keeps to some tasks
-- with `(@ids IS NULL OR (SELECT x.view_task_id FROM segment_view_task x
-- WHERE x.segment_id = s.id AND x.target_language = …) = ANY(@ids))`: a
-- scalar subquery, a probe by the segment's key per row, because an EXISTS
-- can plan as a hash of the whole view; with no tasks it never runs.
CREATE VIEW segment_view_task AS
SELECT s.id AS segment_id, s.file_id, j.target_language, COALESCE(r.task_view_task_id, rest.id) AS view_task_id
FROM segments s
JOIN jobs j ON j.file_id = s.file_id
JOIN task_view_members m ON m.job_step_assignment_id = j.current_step_id
JOIN task_views v ON v.id = m.task_view_id AND v.state = 'ready'
LEFT JOIN task_view_rows r ON r.job_step_assignment_id = m.job_step_assignment_id AND r.position = s.position
LEFT JOIN task_view_tasks rest ON rest.task_view_id = v.id AND rest.kind = 'rest' AND r.task_view_task_id IS NULL;

-- The pool of p_task_ids (each job's rows: its file's segments with a
-- translation in its language), one row per segment position, with the
-- first filter it matches (0-based; -1 for none: the rest). A filter is
-- p_kinds[i] with p_mins[i] and p_maxs[i]: 'repetitions' matches a position
-- whose non-empty source text occurs more than once in the pool (every
-- occurrence), 'tm_match' one whose TM match percent is in [min, max].
-- Internal: the caller checked the tasks are the tenant's. The preview and
-- the creation of a view both read it, so they never disagree.
-- +goose StatementBegin
CREATE FUNCTION task_view_match(p_task_ids bigint[], p_kinds text[], p_mins integer[], p_maxs integer[])
RETURNS TABLE (member_task_id bigint, seg_position integer, filter_index integer, segments integer, words integer)
LANGUAGE sql STABLE AS $$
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
-- +goose StatementEnd

-- The counters' trigger. Each translation whose confirmed state changed adds
-- +1 or -1 to the created task holding it, for every ready view a task of
-- its job is joined in. The statement's distinct files and languages are
-- found first, then the joined tasks on them: a write to files in no view
-- stops there, before any per-row counting. The changed rows come from the
-- transition tables, whose sizes the planner knows; EXECUTE keeps one query
-- for the three kinds of statement.
-- +goose StatementBegin
CREATE FUNCTION task_view_progress_on_translations() RETURNS trigger
LANGUAGE plpgsql AS $$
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
END $$;
-- +goose StatementEnd

-- deploy-safe: new triggers that only write the new task_view_progress table.
CREATE TRIGGER task_view_progress_ins AFTER INSERT ON translations
    REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION task_view_progress_on_translations();
CREATE TRIGGER task_view_progress_upd AFTER UPDATE ON translations
    REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION task_view_progress_on_translations();
CREATE TRIGGER task_view_progress_del AFTER DELETE ON translations
    REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION task_view_progress_on_translations();

-- Whether a task is shared between linguists: split into parts, or an
-- initial task of a filtered view. Such a task has no assignee of its own.
-- +goose StatementBegin
CREATE FUNCTION task_is_shared(p_task_id bigint) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM job_step_parts sp WHERE sp.job_step_assignment_id = p_task_id)
        OR EXISTS (SELECT 1 FROM task_view_members m WHERE m.job_step_assignment_id = p_task_id)
$$;
-- +goose StatementEnd

-- Whether a user holds a task: its assignee, the assignee of one of its
-- parts, or the linguist of a task its filtered view created. The access
-- gates call it, so these linguists open the job.
-- deploy-safe: same signature; the old code calls it the same way.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION task_held_by(task_id bigint, task_assignee bigint, user_id bigint) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT task_assignee = user_id
        OR EXISTS (SELECT 1 FROM job_step_parts p
                   WHERE p.job_step_assignment_id = task_id AND p.assigned_to = user_id)
        OR EXISTS (SELECT 1 FROM task_view_members m
                   JOIN task_view_tasks vt ON vt.task_view_id = m.task_view_id
                   WHERE m.job_step_assignment_id = task_id AND vt.assigned_to = user_id)
$$;
-- +goose StatementEnd

-- Whether a write by p_actor_id must leave a translation alone. Its job's
-- task in progress is split into parts and the row's position is in no open
-- part of p_actor_id; or that task is in a filtered view and the created
-- task holding the row is not an open task of p_actor_id in a view that is
-- ready (while the view is being created, its linguists write nothing). A part holds the
-- positions from its start up to the next part's start. A NULL p_actor_id
-- writes anywhere (a manager).
-- deploy-safe: same signature; the old code calls it the same way.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION translation_outside_part(p_translation_id bigint, p_actor_id bigint) RETURNS boolean
LANGUAGE sql STABLE AS $$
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
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION translation_outside_part(p_translation_id bigint, p_actor_id bigint) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT p_actor_id IS NOT NULL AND EXISTS (
        SELECT 1
        FROM translations t
        JOIN segments s ON s.id = t.segment_id
        JOIN jobs j ON j.file_id = s.file_id AND j.target_language = t.target_language
        JOIN job_step_assignments jsa ON jsa.id = j.current_step_id AND jsa.status = 'in_progress'
        WHERE t.id = p_translation_id
          AND EXISTS (SELECT 1 FROM job_step_parts sp WHERE sp.job_step_assignment_id = jsa.id)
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
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION task_held_by(task_id bigint, task_assignee bigint, user_id bigint) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT task_assignee = user_id
        OR EXISTS (SELECT 1 FROM job_step_parts p
                   WHERE p.job_step_assignment_id = task_id AND p.assigned_to = user_id)
$$;
-- +goose StatementEnd
DROP TRIGGER IF EXISTS task_view_progress_ins ON translations;
DROP TRIGGER IF EXISTS task_view_progress_upd ON translations;
DROP TRIGGER IF EXISTS task_view_progress_del ON translations;
DROP FUNCTION IF EXISTS task_view_progress_on_translations();
DROP TABLE IF EXISTS task_view_progress;
DROP FUNCTION IF EXISTS task_is_shared(bigint);
DROP FUNCTION IF EXISTS task_view_match(bigint[], text[], integer[], integer[]);
DROP VIEW IF EXISTS segment_view_task;
DROP FUNCTION IF EXISTS task_view_task_of(bigint, integer);
DROP TABLE IF EXISTS task_view_rows;
DROP TABLE IF EXISTS task_view_tasks;
DROP TABLE IF EXISTS task_view_members;
DROP TABLE IF EXISTS task_views;
