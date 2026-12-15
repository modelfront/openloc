-- +goose NO TRANSACTION
-- +goose Up
-- Trigram index on translation_memory keyed by tm_id first, for the fuzzy TM
-- lookup (FuzzyLookupTM). idx_tm_source_trgm has no tm_id, so a lookup in one
-- TM rechecks the trigram candidates of every TM in the database and drops the
-- other TMs' rows only after reading them from the heap. With tm_id in the
-- same index the scan holds only the queried TM's candidates.
--
-- GiST, not GIN: its trigram signatures leave far fewer candidates to recheck
-- than GIN's posting lists. It is also larger than the table's heap, so the
-- database needs the memory and disk to hold it.
--
-- btree_gist gives GiST an operator class for bigint. The tm_id key is used
-- only when the compared value is bigint too: the generated query binds tm_id
-- as int8, which matches.
--
-- idx_tm_source_trgm stays: the TM browser, find-and-replace and concordance
-- search source_text with LIKE, ILIKE and regex through it.
--
-- CONCURRENTLY keeps writes flowing while the index builds. A failed
-- concurrent build leaves an invalid index behind, so it is dropped first: a
-- re-run after a partial failure builds it again.
CREATE EXTENSION IF NOT EXISTS btree_gist;
DROP INDEX CONCURRENTLY IF EXISTS idx_tm_tenant_source_trgm;
CREATE INDEX CONCURRENTLY idx_tm_tenant_source_trgm
    ON translation_memory USING gist (tm_id, source_text gist_trgm_ops);

-- +goose Down
-- btree_gist stays: it may have been installed before this migration, or be
-- in use by something else.
DROP INDEX CONCURRENTLY IF EXISTS idx_tm_tenant_source_trgm;
