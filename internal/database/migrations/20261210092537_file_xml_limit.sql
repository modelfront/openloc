-- +goose Up
-- +goose StatementBegin

-- The uploader's answer to where a generic XML file stores its character
-- limit (parser.XMLLimit: an attribute or a tag, or neither for no limit).
-- NULL: nobody answered, so the file's filter profile decides.
ALTER TABLE files ADD COLUMN xml_limit jsonb;

-- The same answer for a file of an attach batch, until the batch adds it.
ALTER TABLE attach_batch_files ADD COLUMN xml_limit jsonb;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE attach_batch_files DROP COLUMN xml_limit;
ALTER TABLE files DROP COLUMN xml_limit;

-- +goose StatementEnd
