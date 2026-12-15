-- +goose Up
-- How many placeables and terms the TM fill or insert behind the row's
-- tm_match_percent took from the segment (placeable.Adapt); NULL when none.
-- The editor's Match column marks such a match. Nullable so a join undo
-- that restores a saved row without this column still inserts it.
-- deploy-safe: a new nullable column; the old code never reads or writes it.
ALTER TABLE translations ADD COLUMN tm_placeables_replaced smallint;

-- +goose Down
ALTER TABLE translations DROP COLUMN tm_placeables_replaced;
