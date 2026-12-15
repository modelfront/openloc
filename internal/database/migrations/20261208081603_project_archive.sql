-- +goose Up
-- An archived project is read-only and left out of the project list, the task
-- lists and the reminders until someone unarchives it. Archiving does not
-- touch status, so unarchiving gives the project back the status it had.
-- A draft is never archived: it is discarded instead.
-- deploy-safe: a new nullable column the old code never reads or writes
ALTER TABLE projects ADD COLUMN archived_at timestamptz,
    ADD CONSTRAINT projects_archived_not_draft CHECK (archived_at IS NULL OR status <> 'draft');
-- The Archived filter of the project list, newest first.
CREATE INDEX idx_projects_tenant_archived ON projects (tenant_id, id DESC)
    WHERE archived_at IS NOT NULL AND deleted_at IS NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_projects_tenant_archived;
ALTER TABLE projects DROP CONSTRAINT IF EXISTS projects_archived_not_draft,
    DROP COLUMN IF EXISTS archived_at;
