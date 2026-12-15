-- +goose Up
-- A copy of every translation of a filtered view's files, taken when the view
-- is built, so cancelling the view puts each segment back as it was: text,
-- status and the fields that go with them. One row per translation. A cancel
-- restores and removes the rows in batches; once the view's files move on,
-- the rows are removed in batches too; a translation's delete takes its row.
-- A build that fails leaves none: the copy is in the build's transaction.
-- The columns mirror the translation fields a segment's state is made of;
-- TestViewSnapshotCoversTranslations fails when translations gains a column
-- this copy neither keeps nor names as left out. Tenant-scoped through
-- task_views.
CREATE TABLE task_view_snapshots (
    task_view_id           bigint NOT NULL REFERENCES task_views(id) ON DELETE CASCADE,
    translation_id         bigint NOT NULL REFERENCES translations(id) ON DELETE CASCADE,
    status                 translation_status NOT NULL,
    predict_outcome        predict_outcome,
    active_text            text,
    active_rich_text       text,
    edited_by              bigint REFERENCES users(id) ON DELETE SET NULL,
    locked                 boolean NOT NULL,
    origin                 translation_origin,
    tm_match_percent       smallint,
    qe_note                text,
    confirmed_via          text NOT NULL,
    step_edited            boolean NOT NULL,
    status_from_file       boolean NOT NULL,
    origin_edited          boolean NOT NULL,
    match_from_file        boolean NOT NULL,
    tm_placeables_replaced smallint,
    edit_distance          integer NOT NULL,
    editing_time_ms        bigint NOT NULL,
    PRIMARY KEY (task_view_id, translation_id)
);

-- A translation's copies, for the cascade when it is deleted.
CREATE INDEX idx_task_view_snapshots_translation ON task_view_snapshots (translation_id);

-- +goose Down
DROP TABLE IF EXISTS task_view_snapshots;
