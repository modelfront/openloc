-- +goose NO TRANSACTION
-- +goose Up
-- 'file_import': a segment the uploaded bilingual file marked as confirmed.
-- Like an assistant confirm, no person in OpenLoc decided the text, so it is
-- never written to translation memory.
--
-- Same pattern as the column's first check: the NOT VALID add touches only
-- the catalog, and VALIDATE scans under SHARE UPDATE EXCLUSIVE.
ALTER TABLE translations DROP CONSTRAINT IF EXISTS translations_confirmed_via_check;

ALTER TABLE translations
    ADD CONSTRAINT translations_confirmed_via_check CHECK (confirmed_via IN ('user', 'assistant', 'file_import')) NOT VALID;

ALTER TABLE translations VALIDATE CONSTRAINT translations_confirmed_via_check;

-- +goose Down
-- 'assistant' is the remaining value that keeps these rows out of TM.
UPDATE translations SET confirmed_via = 'assistant' WHERE confirmed_via = 'file_import';

ALTER TABLE translations DROP CONSTRAINT IF EXISTS translations_confirmed_via_check;

ALTER TABLE translations
    ADD CONSTRAINT translations_confirmed_via_check CHECK (confirmed_via IN ('user', 'assistant')) NOT VALID;

ALTER TABLE translations VALIDATE CONSTRAINT translations_confirmed_via_check;
