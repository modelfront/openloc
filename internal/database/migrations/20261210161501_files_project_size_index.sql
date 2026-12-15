-- +goose NO TRANSACTION
-- +goose Up
-- The storage a plan counts is the sum of size_bytes over the files of an
-- organization's projects, read at every new file. With size_bytes in the
-- index, that sum reads the index alone. A failed concurrent build leaves an
-- invalid index, so it is dropped first and a re-run builds it again.
DROP INDEX CONCURRENTLY IF EXISTS idx_files_project_size;
CREATE INDEX CONCURRENTLY idx_files_project_size ON files (project_id) INCLUDE (size_bytes);
-- deploy-safe: idx_files_project_size has the same key, so every lookup by project_id goes on using an index.
DROP INDEX CONCURRENTLY IF EXISTS idx_files_project_id;

-- +goose Down
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_files_project_id ON files USING btree (project_id);
DROP INDEX CONCURRENTLY IF EXISTS idx_files_project_size;
