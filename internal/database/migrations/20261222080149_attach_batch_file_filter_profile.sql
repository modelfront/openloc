-- +goose Up
-- The file configuration an attached file of a batch is read with, when the
-- sender picked one; NULL reads it with the project's for its format.
-- deploy-safe: a new nullable column; code that does not know it never reads it.
ALTER TABLE attach_batch_files ADD COLUMN filter_profile_id bigint;

-- +goose Down
ALTER TABLE attach_batch_files DROP COLUMN filter_profile_id;
