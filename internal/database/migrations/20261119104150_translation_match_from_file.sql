-- +goose Up
-- match_from_file: the origin and tm_match_percent were recorded by the CAT
-- tool that wrote an imported bilingual file, not by OpenLoc's own TM. The
-- editor then shows a repetition's match percent instead of its R chip.
-- deploy-safe: a new column with a default; the running code never writes it.
ALTER TABLE translations ADD COLUMN match_from_file boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE translations DROP COLUMN match_from_file;
