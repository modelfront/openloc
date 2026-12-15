-- +goose Up

-- What an import does with a unit whose source the TM already holds with
-- another target (translationmemory.OnConflict). An import from before the
-- choice kept both.
ALTER TABLE tm_imports ADD COLUMN on_conflict text NOT NULL DEFAULT 'both'
    CHECK (on_conflict IN ('newest', 'existing', 'both', 'review'));

-- The units an import with on_conflict = 'review' held for a person to
-- decide on. A held unit stays until someone decides; a decided one keeps
-- its decision until its import leaves the TM's latest 10 imports.
CREATE TABLE tm_import_conflicts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    tm_id bigint NOT NULL REFERENCES tm_collections(id) ON DELETE CASCADE,
    import_id bigint REFERENCES tm_imports(id) ON DELETE SET NULL,
    -- The entry the unit conflicts with: the newest confirmed entry with the
    -- unit's languages, source and source tags.
    entry_id bigint REFERENCES translation_memory(id) ON DELETE SET NULL,
    -- The unit's place in the file, from 1, and its own id there.
    position integer NOT NULL,
    unit_id text NOT NULL DEFAULT '',
    source_language text NOT NULL,
    target_language text NOT NULL,
    source_text text NOT NULL,
    target_text text NOT NULL,
    -- The texts with their inline tags; '' for a text without any.
    source_rich_text text NOT NULL DEFAULT '',
    target_rich_text text NOT NULL DEFAULT '',
    -- What the file says of the unit: its tuid, authors and dates.
    tu_id text NOT NULL DEFAULT '',
    creator text NOT NULL DEFAULT '',
    change_user text NOT NULL DEFAULT '',
    file_created_at timestamptz,
    file_changed_at timestamptz,
    -- md5 of the unit's languages, texts and tag forms: one open conflict per
    -- unit and TM, however often a file repeats it.
    unit_key text NOT NULL,
    -- keep_existing, take_incoming or keep_both; NULL while it waits.
    resolution text,
    resolved_at timestamptz,
    resolved_by bigint REFERENCES users(id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (resolution IN ('keep_existing', 'take_incoming', 'keep_both')),
    CHECK ((resolution IS NULL) = (resolved_at IS NULL))
);
CREATE UNIQUE INDEX idx_tm_import_conflicts_open
    ON tm_import_conflicts (tm_id, unit_key) WHERE resolved_at IS NULL;
CREATE INDEX idx_tm_import_conflicts_queue
    ON tm_import_conflicts (tm_id, id) WHERE resolved_at IS NULL;
CREATE INDEX idx_tm_import_conflicts_import ON tm_import_conflicts (import_id);
-- For the trim of a TM's decided rows at each import start, and for the
-- cascade from tm_collections; a partial index would serve only the trim.
CREATE INDEX idx_tm_import_conflicts_tm ON tm_import_conflicts (tm_id);
CREATE INDEX idx_tm_import_conflicts_entry ON tm_import_conflicts (entry_id);

-- +goose Down
DROP TABLE tm_import_conflicts;
ALTER TABLE tm_imports DROP COLUMN on_conflict;
