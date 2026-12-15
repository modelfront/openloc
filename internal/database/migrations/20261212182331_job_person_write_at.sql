-- +goose Up
-- When a person last wrote to a translation of the job in a way that leaves no
-- other mark on the row (a lock, an unlock, a bulk confirm of machine-approved
-- rows). The machine-only project sweep keeps a project with a marked job.
-- A job starts unmarked. Server-side only. The lock timeout makes the ALTER
-- fail fast instead of queueing behind a long transaction.
SET LOCAL lock_timeout = '10s';
ALTER TABLE jobs ADD COLUMN person_write_at timestamptz;

-- +goose Down
SET LOCAL lock_timeout = '10s';
ALTER TABLE jobs DROP COLUMN person_write_at;
