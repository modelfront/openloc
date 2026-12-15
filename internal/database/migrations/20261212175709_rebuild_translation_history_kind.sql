-- +goose Up
-- An enum value cannot be dropped, so the type is rebuilt without `reapproved`,
-- in one transaction. The column rewrite holds an ACCESS EXCLUSIVE lock on
-- translation_history only: history reads and writes wait while it runs. The
-- lock timeout makes it fail fast instead of queueing behind a long transaction.
SET LOCAL lock_timeout = '10s';
-- Compared as text: on a type that already lacks the value, the literal
-- would not cast.
DELETE FROM translation_history WHERE kind::text = 'reapproved';
-- deploy-safe: the rebuilt type below takes this name back; old pods that write `reapproved` fail until the rollout ends. The owner accepted that short outage.
ALTER TYPE translation_history_kind RENAME TO translation_history_kind_old;
CREATE TYPE translation_history_kind AS ENUM (
    'tm', 'mt', 'ape', 'human', 'propagation', 'file_import', 'cleared',
    'approved', 'auto_approved', 'unconfirmed', 'split', 'joined'
);
-- deploy-safe: the same values without `reapproved`, which no row holds any more.
ALTER TABLE translation_history
    ALTER COLUMN kind TYPE translation_history_kind
    USING kind::text::translation_history_kind;
-- deploy-safe: no column uses the old type any more.
DROP TYPE translation_history_kind_old;

-- +goose Down
ALTER TYPE translation_history_kind ADD VALUE IF NOT EXISTS 'reapproved';
