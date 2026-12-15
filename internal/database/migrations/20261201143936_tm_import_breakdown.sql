-- +goose Up

-- What became of the units an import did not add, by reason
-- (translationmemory.ImportBreakdown). Its counts add up to tm_imports.skipped.
ALTER TABLE tm_imports ADD COLUMN breakdown jsonb NOT NULL DEFAULT '{}'::jsonb;

-- The units an import did not add, for the download of an import's report.
-- An import keeps at most translationmemory.maxReportUnits of them, and a TM
-- keeps them for the imports its history lists.
CREATE TABLE tm_import_units (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    import_id bigint NOT NULL REFERENCES tm_imports(id) ON DELETE CASCADE,
    -- The unit's place in the file, from 1.
    position integer NOT NULL,
    -- The unit's own id in the file (TMX tuid, XLIFF unit id); '' when it has none.
    unit_id text NOT NULL DEFAULT '',
    reason text NOT NULL,
    -- The status the file gives the unit, for a unit left out as not confirmed.
    file_status text NOT NULL DEFAULT '',
    source_text text NOT NULL DEFAULT '',
    target_text text NOT NULL DEFAULT ''
);
CREATE INDEX idx_tm_import_units_import ON tm_import_units (import_id, position, id);

-- +goose Down
DROP TABLE tm_import_units;
ALTER TABLE tm_imports DROP COLUMN breakdown;
