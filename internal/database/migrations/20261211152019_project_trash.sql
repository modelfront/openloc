-- +goose Up
-- A deleted project with purge_after set is in Trash: every read still leaves
-- it out, an owner or admin may restore it until purge_after, and the purge
-- sweep removes it after. A deleted project without purge_after (a discarded
-- draft, a removed portal request) is purged at once.
-- deploy-safe: a new nullable column the old code never reads or writes
ALTER TABLE projects ADD COLUMN purge_after timestamptz,
    ADD CONSTRAINT projects_purge_after_deleted CHECK (purge_after IS NULL OR deleted_at IS NOT NULL);
-- The Trash list, newest first.
CREATE INDEX idx_projects_tenant_trash ON projects (tenant_id, id DESC)
    WHERE purge_after IS NOT NULL;

-- +goose Down
-- Projects still in Trash stay deleted and the sweep purges them, as every
-- deleted project was before Trash.
DROP INDEX IF EXISTS idx_projects_tenant_trash;
ALTER TABLE projects DROP CONSTRAINT IF EXISTS projects_purge_after_deleted,
    DROP COLUMN IF EXISTS purge_after;
