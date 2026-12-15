-- +goose Up
-- A comment may quote an earlier message of the same issue, as a chat reply.
-- NULL when it quotes nothing, and once the quoted row is gone.
ALTER TABLE issue_comments
    ADD COLUMN reply_to_id bigint REFERENCES issue_comments(id) ON DELETE SET NULL;

-- Deleting a comment looks up the replies that quote it (ON DELETE SET NULL).
CREATE INDEX issue_comments_reply_to_idx ON issue_comments (reply_to_id)
    WHERE reply_to_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS issue_comments_reply_to_idx;
ALTER TABLE issue_comments DROP COLUMN reply_to_id;
