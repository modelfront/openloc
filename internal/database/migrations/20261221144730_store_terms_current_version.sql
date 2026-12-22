-- +goose Up
-- The version of the Store Terms the Store serves now, as a connected server
-- last read it after its daily report; NULL: not known.
ALTER TABLE app_store_connection ADD COLUMN store_terms_version text;

-- +goose Down
ALTER TABLE app_store_connection DROP COLUMN store_terms_version;
