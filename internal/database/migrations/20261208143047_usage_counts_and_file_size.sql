-- +goose Up
-- The daily usage numbers of the report and the Usage page: four word counts,
-- new human words, processed words and storage.
ALTER TABLE app_store_usage_daily
    ADD COLUMN words_exact     bigint NOT NULL DEFAULT 0,
    ADD COLUMN words_fuzzy     bigint NOT NULL DEFAULT 0,
    ADD COLUMN words_no_match  bigint NOT NULL DEFAULT 0,
    ADD COLUMN new_human_words bigint NOT NULL DEFAULT 0,
    ADD COLUMN processed_words bigint NOT NULL DEFAULT 0,
    ADD COLUMN storage_bytes   bigint NOT NULL DEFAULT 0;

UPDATE app_store_usage_daily
SET words_exact = words_ice + words_100,
    words_fuzzy = words_85_99 + words_65_84,
    words_no_match = words_new,
    processed_words = words_ice + words_100 + words_85_99 + words_65_84 + words_repetitions + words_new;

-- deploy-safe: the code on master reads these columns only in the daily report task at 01:00 UTC and in the platform admin's report preview; a call in the rollout minutes fails once and the next one runs on the new code.
ALTER TABLE app_store_usage_daily
    DROP COLUMN words_ice,
    DROP COLUMN words_100,
    DROP COLUMN words_85_99,
    DROP COLUMN words_65_84,
    DROP COLUMN words_new;

-- The Usage page reads one organization's days.
CREATE INDEX app_store_usage_daily_tenant_day ON app_store_usage_daily (tenant_id, day);

-- The size of a file as uploaded. Files uploaded before this column take the
-- size their upload event recorded.
ALTER TABLE files ADD COLUMN size_bytes bigint NOT NULL DEFAULT 0;

UPDATE files f
SET size_bytes = (e.details->>'size_bytes')::bigint
FROM project_events e
WHERE e.file_id = f.id AND e.event_type = 'file.uploaded'
  AND jsonb_typeof(e.details->'size_bytes') = 'number';

-- +goose Down
ALTER TABLE files DROP COLUMN size_bytes;

DROP INDEX app_store_usage_daily_tenant_day;

ALTER TABLE app_store_usage_daily
    ADD COLUMN words_ice   bigint NOT NULL DEFAULT 0,
    ADD COLUMN words_100   bigint NOT NULL DEFAULT 0,
    ADD COLUMN words_85_99 bigint NOT NULL DEFAULT 0,
    ADD COLUMN words_65_84 bigint NOT NULL DEFAULT 0,
    ADD COLUMN words_new   bigint NOT NULL DEFAULT 0;

UPDATE app_store_usage_daily
SET words_100 = words_exact, words_85_99 = words_fuzzy, words_new = words_no_match;

ALTER TABLE app_store_usage_daily
    DROP COLUMN words_exact,
    DROP COLUMN words_fuzzy,
    DROP COLUMN words_no_match,
    DROP COLUMN new_human_words,
    DROP COLUMN processed_words,
    DROP COLUMN storage_bytes;
