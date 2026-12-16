-- +goose NO TRANSACTION
-- +goose Up
-- Every statement also runs on a database that has these tables already: some
-- recorded them under another version. The index for the limit check is in
-- 20261215072247_ai_key_model_limits.sql.
--
-- Monthly token limits per AI key.
--
-- 1. The key a provider call spent. Nullable: a call on a key the server
--    supplies has none, and a deleted key keeps its rows as "unknown key".
ALTER TABLE ai_usage_events
    ADD COLUMN IF NOT EXISTS token_id bigint REFERENCES ai_vendor_tokens(id) ON DELETE SET NULL;

-- 2. A key's limit: input and output tokens together per UTC month. NULL is
--    no limit. A cascade child of the key: deleting the key deletes its limit.
CREATE TABLE IF NOT EXISTS ai_key_limits (
    token_id     bigint PRIMARY KEY REFERENCES ai_vendor_tokens(id) ON DELETE CASCADE,
    tenant_id    bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    tokens_limit bigint CHECK (tokens_limit > 0),
    updated_by   bigint REFERENCES users(id) ON DELETE SET NULL,
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_ai_key_limits_tenant ON ai_key_limits (tenant_id);

-- 3. The warnings already sent: one per key, month, level and limit, so
--    owners and admins hear each one once, and again at the levels of a
--    limit raised in the month.
CREATE TABLE IF NOT EXISTS ai_key_limit_notices (
    token_id    bigint   NOT NULL REFERENCES ai_vendor_tokens(id) ON DELETE CASCADE,
    month       date     NOT NULL,
    level       smallint NOT NULL CHECK (level IN (80, 100)),
    limit_value bigint   NOT NULL,
    sent_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (token_id, month, level, limit_value)
);

-- +goose Down
DROP TABLE IF EXISTS ai_key_limit_notices;
DROP TABLE IF EXISTS ai_key_limits;
DROP INDEX CONCURRENTLY IF EXISTS idx_ai_usage_events_token_time;
ALTER TABLE ai_usage_events DROP COLUMN IF EXISTS token_id;
