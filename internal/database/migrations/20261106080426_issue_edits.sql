-- +goose Up
-- The reporter and the support team edit an issue's title and description
-- after it is filed. Each edit is an entry of the conversation (field 'edit')
-- that both sides see, and its issue_edits row keeps the text it replaced
-- and the text it put in, so the page shows what changed. The reporter's
-- side also changes the area: like its severity changes, that is an internal
-- entry, so the support team keeps the area's history.
ALTER TABLE issue_comments DROP CONSTRAINT issue_comments_field_check;
ALTER TABLE issue_comments ADD CONSTRAINT issue_comments_field_check
    CHECK (field IN ('assignee', 'priority', 'severity', 'area', 'tags', 'duplicate', 'confirmed', 'kind', 'edit'));
ALTER TABLE issue_comments DROP CONSTRAINT issue_comments_internal_side_check;
ALTER TABLE issue_comments ADD CONSTRAINT issue_comments_internal_side_check
    CHECK (NOT internal OR author_side = 'operator' OR field IN ('severity', 'area'));

-- An edit's title and description, each only when the edit changed it
-- (title_edited, description_edited): the text before and after. The support
-- team may erase an edit's texts (a password pasted into a report, say): the
-- row stays, with no text but what the edit changed, and says when and by
-- whom.
CREATE TABLE issue_edits (
    comment_id bigint PRIMARY KEY REFERENCES issue_comments(id) ON DELETE CASCADE,
    title_edited boolean NOT NULL,
    description_edited boolean NOT NULL,
    title_from text CHECK (char_length(title_from) BETWEEN 1 AND 200),
    title_to text CHECK (char_length(title_to) BETWEEN 1 AND 200),
    description_from text CHECK (char_length(description_from) BETWEEN 1 AND 10000),
    description_to text CHECK (char_length(description_to) BETWEEN 1 AND 10000),
    texts_removed_at timestamptz,
    texts_removed_by bigint REFERENCES users(id) ON DELETE SET NULL,
    CHECK (title_edited OR description_edited),
    CHECK ((title_from IS NULL) = (title_to IS NULL)),
    CHECK ((description_from IS NULL) = (description_to IS NULL)),
    CHECK (CASE WHEN texts_removed_at IS NULL
                THEN title_edited = (title_from IS NOT NULL) AND description_edited = (description_from IS NOT NULL)
                ELSE title_from IS NULL AND description_from IS NULL END)
);
-- The ON DELETE SET NULL of texts_removed_by looks rows up by it.
CREATE INDEX issue_edits_texts_removed_by_idx ON issue_edits (texts_removed_by) WHERE texts_removed_by IS NOT NULL;

-- The title at filing: every email about an issue keeps it in its subject,
-- so a renamed issue stays one conversation in mail apps.
ALTER TABLE issues ADD COLUMN filed_title text;
UPDATE issues SET filed_title = title;
ALTER TABLE issues ALTER COLUMN filed_title SET NOT NULL;
ALTER TABLE issues ADD CONSTRAINT issues_filed_title_check CHECK (char_length(filed_title) BETWEEN 1 AND 200);

-- +goose Down
ALTER TABLE issues DROP COLUMN filed_title;
DROP TABLE issue_edits;
DELETE FROM issue_comments WHERE field = 'edit';
DELETE FROM issue_comments WHERE field = 'area' AND author_side = 'reporter';
ALTER TABLE issue_comments DROP CONSTRAINT issue_comments_internal_side_check;
ALTER TABLE issue_comments ADD CONSTRAINT issue_comments_internal_side_check
    CHECK (NOT internal OR author_side = 'operator' OR field = 'severity');
ALTER TABLE issue_comments DROP CONSTRAINT issue_comments_field_check;
ALTER TABLE issue_comments ADD CONSTRAINT issue_comments_field_check
    CHECK (field IN ('assignee', 'priority', 'severity', 'area', 'tags', 'duplicate', 'confirmed', 'kind'));
