-- +goose Up
-- test: the row is a test organization's. Its words count toward no plan
-- but its own, and the server's numbers leave it out. The rows keep it after
-- the organization is deleted, as they keep their words.
ALTER TABLE app_store_usage_daily ADD COLUMN test boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE app_store_usage_daily DROP COLUMN test;
