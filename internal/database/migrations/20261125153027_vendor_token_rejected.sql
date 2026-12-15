-- +goose Up
-- A key the provider refused (401/403) on its last call. Set by the calls
-- that spend the key, cleared by the next call it passes or by a change to the
-- key or its endpoint. The reason is client-safe: it never quotes the
-- provider's response.
-- deploy-safe: nullable and defaulted columns; the old code neither reads nor writes them.
ALTER TABLE ai_vendor_tokens
    ADD COLUMN rejected_at     timestamptz,
    ADD COLUMN rejected_reason text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE ai_vendor_tokens
    DROP COLUMN rejected_reason,
    DROP COLUMN rejected_at;
