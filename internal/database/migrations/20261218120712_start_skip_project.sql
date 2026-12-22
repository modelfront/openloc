-- +goose Up
-- "Skip for now" on the Start page's first project, for its owners and admins.
-- The assistant's key has no skip: the trial AI credit is its other way.
ALTER TABLE get_started_org ADD COLUMN project_skipped_at timestamptz;
-- deploy-safe: only the Start code of the same pull request reads it, never master
ALTER TABLE get_started_org DROP COLUMN assistant_skipped_at;

-- +goose Down
ALTER TABLE get_started_org ADD COLUMN assistant_skipped_at timestamptz;
ALTER TABLE get_started_org DROP COLUMN project_skipped_at;
