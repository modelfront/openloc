-- +goose Up
-- origin_edited: a person changed the text after the automation fill that
-- origin and tm_match_percent describe (in OpenLoc, or in the CAT tool that
-- wrote an imported bilingual file). The editor then shows the match as edited.
ALTER TABLE translations ADD COLUMN origin_edited boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE translations DROP COLUMN origin_edited;
