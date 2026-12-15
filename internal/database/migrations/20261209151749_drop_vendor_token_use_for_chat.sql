-- +goose Up
-- deploy-safe: no code reads or writes use_for_chat; every query on ai_vendor_tokens names its columns, and the catalog trigger watches purpose instead.
ALTER TABLE ai_vendor_tokens DROP COLUMN use_for_chat;

-- +goose Down
-- The key purpose migration's Down marks the chat keys again.
ALTER TABLE ai_vendor_tokens ADD COLUMN use_for_chat boolean NOT NULL DEFAULT false;
