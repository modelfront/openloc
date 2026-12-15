-- +goose Up
-- Where the fuzzy bands of a saved analysis start: each cut is the lowest
-- match percent of one band, highest first ({85,65} gives 85–99% and 65–84%).
-- A settings row (a project's or a template's) with NULL follows its
-- organization's cuts.
ALTER TABLE tenants
    ADD COLUMN analysis_fuzzy_cuts integer[] NOT NULL DEFAULT '{85,65}'
        CHECK (cardinality(analysis_fuzzy_cuts) BETWEEN 1 AND 6);
ALTER TABLE settings_profiles
    ADD COLUMN analysis_fuzzy_cuts integer[]
        CHECK (analysis_fuzzy_cuts IS NULL OR cardinality(analysis_fuzzy_cuts) BETWEEN 1 AND 6);

-- The fuzzy bands of one breakdown row, with the numbers of each:
-- [{"min":85,"max":99,"segments":…,"words":…,"characters":…,
--   "segments_auto_approved":…,"words_auto_approved":…,"characters_auto_approved":…}].
-- An empty array is a row written before the bands could be set; its fuzzy
-- numbers are in the tm_85_99_* and tm_65_84_* columns.
ALTER TABLE job_analysis
    ADD COLUMN fuzzy_bands jsonb NOT NULL DEFAULT '[]';

-- +goose Down
ALTER TABLE job_analysis DROP COLUMN fuzzy_bands;
ALTER TABLE settings_profiles DROP COLUMN analysis_fuzzy_cuts;
ALTER TABLE tenants DROP COLUMN analysis_fuzzy_cuts;
