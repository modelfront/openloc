-- +goose Up
-- An outbox row the index has taken stays until a refresh makes it
-- searchable: written_at is when the drain wrote it (the database's clock,
-- after the write returned). Queued means written_at IS NULL; a lookup that
-- finds written rows of its TMs waits for a refresh before it searches.
ALTER TABLE tm_index_outbox ADD COLUMN written_at timestamptz;
-- Queued and written rows are read apart, so neither walks past the other:
-- a large import leaves many rows queued while a few wait for a refresh.
DROP INDEX idx_tm_index_outbox_tm;
CREATE INDEX idx_tm_index_outbox_queued ON tm_index_outbox (seq) WHERE written_at IS NULL;
CREATE INDEX idx_tm_index_outbox_tm_queued ON tm_index_outbox (tm_id, seq) WHERE written_at IS NULL;
CREATE INDEX idx_tm_index_outbox_written ON tm_index_outbox (written_at) WHERE written_at IS NOT NULL;
CREATE INDEX idx_tm_index_outbox_tm_written ON tm_index_outbox (tm_id, written_at) WHERE written_at IS NOT NULL;

-- +goose Down
-- Written rows are already in the index; without the column they would read
-- as queued and be written again.
DELETE FROM tm_index_outbox WHERE written_at IS NOT NULL;
DROP INDEX idx_tm_index_outbox_queued;
DROP INDEX idx_tm_index_outbox_tm_queued;
DROP INDEX idx_tm_index_outbox_written;
DROP INDEX idx_tm_index_outbox_tm_written;
ALTER TABLE tm_index_outbox DROP COLUMN written_at;
CREATE INDEX idx_tm_index_outbox_tm ON tm_index_outbox (tm_id, seq);
