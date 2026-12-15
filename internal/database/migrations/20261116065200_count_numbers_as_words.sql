-- +goose Up
-- Whether a standalone number ("12345", "1,000.50", "$100") counts as one
-- word. The organization's choice applies to files uploaded after it; each
-- file keeps the choice it was counted with, so a later split or join of its
-- segments counts the same way.
ALTER TABLE tenants ADD COLUMN count_numbers_as_words boolean NOT NULL DEFAULT true;
-- Files stored before the choice existed were counted without numbers. The
-- default stays false: a binary that does not set the column counts that way,
-- and CreateFile sets it explicitly.
ALTER TABLE files ADD COLUMN count_numbers_as_words boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE files DROP COLUMN count_numbers_as_words;
ALTER TABLE tenants DROP COLUMN count_numbers_as_words;
