-- +goose Up
-- The parts one task (a job's workflow step) is split into, so several
-- linguists work on one file at once. A part is a range of segment
-- positions: it starts at start_position and ends where the next part of
-- the same task starts; the last part runs to the end of the file. Storing
-- only the start keeps the parts free of gaps and overlaps, and segments a
-- re-import adds fall into the last part. Positions, not segment ids: a
-- segment split or join keeps the position and changes the ids.
-- A task with no rows here is not split.
-- deploy-safe: a new table and new functions; the old code never reads them.
CREATE TABLE job_step_parts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    job_step_assignment_id bigint NOT NULL REFERENCES job_step_assignments(id) ON DELETE CASCADE,
    start_position integer NOT NULL CHECK (start_position >= 0),
    assigned_to bigint REFERENCES users(id) ON DELETE SET NULL,
    deadline timestamp with time zone,
    status text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'completed')),
    completed_at timestamp with time zone,
    completed_by bigint REFERENCES users(id) ON DELETE SET NULL,
    created_at timestamp with time zone NOT NULL DEFAULT now(),
    updated_at timestamp with time zone NOT NULL DEFAULT now(),
    -- Deferred: a rebalance moves several starts in one transaction.
    UNIQUE (job_step_assignment_id, start_position) DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX idx_job_step_parts_user ON job_step_parts (assigned_to, status);

-- Whether a user holds a task: its assignee, or the assignee of one of its
-- parts. The access gates call it, so a part's linguist opens the job.
-- +goose StatementBegin
CREATE FUNCTION task_held_by(task_id bigint, task_assignee bigint, user_id bigint) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT task_assignee = user_id
        OR EXISTS (SELECT 1 FROM job_step_parts p
                   WHERE p.job_step_assignment_id = task_id AND p.assigned_to = user_id)
$$;
-- +goose StatementEnd

-- Whether a write by p_actor_id must leave a translation alone: its job's
-- task in progress is split, and the row's position is in no open part of
-- p_actor_id. A part holds the positions from its start up to the next
-- part's start. A NULL p_actor_id writes anywhere (a manager).
-- +goose StatementBegin
CREATE FUNCTION translation_outside_part(p_translation_id bigint, p_actor_id bigint) RETURNS boolean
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

-- +goose Down
DROP FUNCTION IF EXISTS translation_outside_part(bigint, bigint);
DROP FUNCTION IF EXISTS task_held_by(bigint, bigint, bigint);
DROP TABLE IF EXISTS job_step_parts;
