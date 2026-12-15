-- +goose Up
-- The name of a reviewer without an account whose comment came in with an
-- imported review file. user_id stays the member who ran the import.
ALTER TABLE segment_comments ADD COLUMN external_author text
    CHECK (external_author IS NULL OR length(external_author) BETWEEN 1 AND 200);

-- +goose Down
ALTER TABLE segment_comments DROP COLUMN external_author;
