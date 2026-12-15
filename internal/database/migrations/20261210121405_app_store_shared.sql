-- +goose Up
-- The Store's answer that this server is one we host and share.
-- deploy-safe: the default fills the column for code that does not write it.
ALTER TABLE app_store_connection ADD COLUMN shared boolean NOT NULL DEFAULT false;
-- A server with the plan hosted shares until its next report says otherwise.
-- deploy-safe: older code neither reads nor writes the column.
UPDATE app_store_connection SET shared = (plan = 'hosted');

-- +goose Down
ALTER TABLE app_store_connection DROP COLUMN shared;
