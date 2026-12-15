-- +goose Up
-- A hash of the content a synced file was made from. A sync skips an item
-- whose new version has the same content as its last file, so a change
-- that leaves the text alone makes no project.
-- deploy-safe: nullable; a file without a hash never counts as unchanged.
ALTER TABLE cms_files ADD COLUMN content_hash text;

-- +goose Down
ALTER TABLE cms_files DROP COLUMN content_hash;
