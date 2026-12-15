-- +goose NO TRANSACTION
-- +goose Up
-- Fuzzy TM candidates come from Elasticsearch, so no fuzzy lookup uses the
-- GiST trigram index on (tm_id, source_text). The planner still prefers it
-- over the GIN index idx_tm_source_trgm for source_text LIKE, ILIKE and regex
-- (the TM browser, concordance and find-and-replace), without its tm_id key,
-- so every such search reads the whole index. Without it those searches use
-- idx_tm_source_trgm, which reads only the matching trigrams. The index also
-- slows TM writes and takes disk and memory.
--
-- btree_gist exists for that index's bigint key alone. The extension drop has
-- no CASCADE: if anything else uses btree_gist, it fails and the migration
-- stops.
--
-- An app image that looks up fuzzy candidates with pg_trgm needs this index:
-- run Down before rolling back to one.
DROP INDEX CONCURRENTLY IF EXISTS idx_tm_tenant_source_trgm;
DROP EXTENSION IF EXISTS btree_gist;

-- +goose Down
-- Rebuilds the index while writes keep flowing (about a minute per 1.1M TM
-- rows). A failed concurrent build leaves an invalid index behind, so it is
-- dropped first: a re-run after a partial failure builds it again.
CREATE EXTENSION IF NOT EXISTS btree_gist;
DROP INDEX CONCURRENTLY IF EXISTS idx_tm_tenant_source_trgm;
CREATE INDEX CONCURRENTLY idx_tm_tenant_source_trgm
    ON translation_memory USING gist (tm_id, source_text gist_trgm_ops);
