-- +goose NO TRANSACTION
-- +goose Up
-- Erasing a person looks up the packages they uploaded (created_by is SET
-- NULL); without an index that lookup reads the whole table.
--
-- CONCURRENTLY cannot run inside a transaction. A failed concurrent build
-- leaves an invalid index behind, so it is dropped first: a re-run builds it
-- again.
DROP INDEX CONCURRENTLY IF EXISTS idx_flare_packages_created_by;
CREATE INDEX CONCURRENTLY idx_flare_packages_created_by ON flare_packages (created_by) WHERE created_by IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_flare_packages_created_by;
