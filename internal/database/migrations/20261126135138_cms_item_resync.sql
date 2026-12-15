-- +goose Up
-- Sync all files again marks a connection's items: the syncs that follow
-- take each one in again, whatever its version, and clear the mark.
-- deploy-safe: the default fills it for the old code's inserts.
ALTER TABLE cms_items ADD COLUMN resync boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE cms_items DROP COLUMN resync;
