-- +goose Up
-- InDesign Markup Language (.idml) source files.
-- IF NOT EXISTS keeps this re-runnable: the Down below can't remove the
-- label, so a down+re-up cycle would otherwise fail with "enum label already
-- exists".
-- deploy-safe: a new enum label; the code on master never writes or reads it.
ALTER TYPE file_format ADD VALUE IF NOT EXISTS 'idml';

-- +goose Down
-- PostgreSQL does not support removing enum values.
-- To roll back, recreate the enum without 'idml' (requires dropping dependent columns).
