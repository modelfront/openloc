-- +goose Up
-- The support team members who hear of an issue by Slack direct message
-- besides its assignee. A row is a link: unwatching deletes it.
CREATE TABLE issue_watchers (
    issue_id bigint NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    -- Who started the watch: the watcher, or a colleague who added them.
    added_by bigint REFERENCES users(id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (issue_id, user_id)
);

-- The list filter "issues X watches".
CREATE INDEX issue_watchers_user_idx ON issue_watchers (user_id);

-- Every assignee watches the issues assigned to them.
INSERT INTO issue_watchers (issue_id, user_id, added_by)
SELECT id, assignee_id, assignee_id FROM issues WHERE assignee_id IS NOT NULL;

-- +goose Down
DROP TABLE issue_watchers;
