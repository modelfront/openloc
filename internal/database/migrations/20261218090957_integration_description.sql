-- +goose Up
-- An integration's description, shown with its name and logo. It comes from
-- the Store catalog, the Store's signed listing, the person who uploaded the
-- zip, or the manifest.
-- deploy-safe: a new column with a default; the old code never reads it.
ALTER TABLE extensions ADD COLUMN description text NOT NULL DEFAULT '';
-- deploy-safe: a new column with a default; the old code never reads it.
ALTER TABLE server_extensions ADD COLUMN description text NOT NULL DEFAULT '';

UPDATE extensions SET description = COALESCE(manifest->>'description', '');
UPDATE server_extensions SET description = COALESCE(manifest->>'description', '');

-- +goose Down
ALTER TABLE server_extensions DROP COLUMN description;
ALTER TABLE extensions DROP COLUMN description;
