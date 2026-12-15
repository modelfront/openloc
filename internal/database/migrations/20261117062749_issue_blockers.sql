-- +goose Up
-- What an issue waits on besides its own work: another issue, or a reason the
-- support team writes. Blockers are the support team's own: the reporter's org
-- never reads them. A row is a link: removing a blocker deletes it, and the
-- issue's internal history entries keep the trail.
CREATE TABLE issue_blockers (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    issue_id bigint NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
    blocking_issue_id bigint REFERENCES issues(id) ON DELETE CASCADE,
    reason text CHECK (char_length(reason) BETWEEN 1 AND 500),
    added_by bigint REFERENCES users(id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((blocking_issue_id IS NULL) <> (reason IS NULL)),
    CHECK (blocking_issue_id <> issue_id)
);

CREATE UNIQUE INDEX issue_blockers_link_idx ON issue_blockers (issue_id, blocking_issue_id)
    WHERE blocking_issue_id IS NOT NULL;
CREATE INDEX issue_blockers_issue_idx ON issue_blockers (issue_id);
-- The issues a given issue blocks (and its delete cascading to them).
CREATE INDEX issue_blockers_blocking_idx ON issue_blockers (blocking_issue_id)
    WHERE blocking_issue_id IS NOT NULL;
-- The ON DELETE SET NULL of added_by looks rows up by it.
CREATE INDEX issue_blockers_added_by_idx ON issue_blockers (added_by) WHERE added_by IS NOT NULL;

-- Each blocker with the issue it waits on (target_id: a linked duplicate's
-- original, else the linked issue) and whether it blocks now. A reason always
-- blocks. A linked issue blocks while it and its target are not deleted, the
-- target is open, in progress or needs info, neither org is being deleted,
-- and the target is not the blocked issue itself. The one definition of an
-- active blocker: issue_blocked and the support team's views read it.
CREATE VIEW issue_blocker_states AS
SELECT b.id, b.issue_id, b.blocking_issue_id, b.reason, b.added_by, b.created_at,
       t.id AS target_id,
       COALESCE(b.reason IS NOT NULL OR (
           l.deleted_at IS NULL AND t.deleted_at IS NULL
           AND t.status IN ('open', 'in_progress', 'needs_info')
           AND lt.status <> 'deleting' AND tt.status <> 'deleting'
           AND t.id <> b.issue_id), false)::boolean AS active
FROM issue_blockers b
LEFT JOIN issues l ON l.id = b.blocking_issue_id
LEFT JOIN tenants lt ON lt.id = l.tenant_id
LEFT JOIN issues t ON t.id = CASE WHEN l.status = 'duplicate' THEN l.duplicate_of_id ELSE l.id END
LEFT JOIN tenants tt ON tt.id = t.tenant_id;

-- An issue is blocked while it is open, in progress or needs info and has an
-- active blocker. A resolved, declined or duplicate issue keeps its blockers
-- but is not blocked.
-- +goose StatementBegin
CREATE FUNCTION issue_blocked(issue_id bigint, status text) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT status IN ('open', 'in_progress', 'needs_info')
       AND EXISTS (SELECT 1 FROM issue_blocker_states s WHERE s.issue_id = $1 AND s.active)
$$;
-- +goose StatementEnd

-- Blocker entries are internal: blocked_by (an issue added or removed),
-- block_reason (a reason added or removed) and blocker_status (a linked issue
-- stopped or started blocking, written by the system).
ALTER TABLE issue_comments DROP CONSTRAINT issue_comments_field_check;
-- deploy-safe: the check only adds the three blocker fields; every field the code on master writes is still allowed.
ALTER TABLE issue_comments ADD CONSTRAINT issue_comments_field_check
    CHECK (field IN ('assignee', 'priority', 'severity', 'area', 'tags', 'duplicate', 'confirmed', 'kind', 'edit',
                     'blocked_by', 'block_reason', 'blocker_status'));
ALTER TABLE issue_comments DROP CONSTRAINT issue_comments_internal_field_check;
-- deploy-safe: for every field the code on master writes, the rule is unchanged; only the new blocker fields are added as internal.
ALTER TABLE issue_comments ADD CONSTRAINT issue_comments_internal_field_check
    CHECK (field IS NULL OR internal = (
        field IN ('priority', 'severity', 'area', 'tags', 'blocked_by', 'block_reason', 'blocker_status')
        OR (field = 'kind' AND author_side = 'operator')));

-- +goose Down
DELETE FROM issue_comments WHERE field IN ('blocked_by', 'block_reason', 'blocker_status');
ALTER TABLE issue_comments DROP CONSTRAINT issue_comments_internal_field_check;
ALTER TABLE issue_comments ADD CONSTRAINT issue_comments_internal_field_check
    CHECK (field IS NULL OR internal = (
        field IN ('priority', 'severity', 'area', 'tags') OR (field = 'kind' AND author_side = 'operator')));
ALTER TABLE issue_comments DROP CONSTRAINT issue_comments_field_check;
ALTER TABLE issue_comments ADD CONSTRAINT issue_comments_field_check
    CHECK (field IN ('assignee', 'priority', 'severity', 'area', 'tags', 'duplicate', 'confirmed', 'kind', 'edit'));
DROP FUNCTION issue_blocked(bigint, text);
DROP VIEW issue_blocker_states;
DROP TABLE issue_blockers;
