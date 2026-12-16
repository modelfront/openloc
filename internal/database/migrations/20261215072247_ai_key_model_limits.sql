-- +goose NO TRANSACTION
-- +goose Up
-- Per-model monthly token limits on an AI key. A key has either its one
-- limit (ai_key_limits.tokens_limit) or limits per model (rows here), never
-- both: saving one kind clears the other.
CREATE TABLE IF NOT EXISTS ai_key_model_limits (
    token_id     bigint NOT NULL REFERENCES ai_vendor_tokens(id) ON DELETE CASCADE,
    tenant_id    bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    model        text   NOT NULL CHECK (model <> ''),
    tokens_limit bigint NOT NULL CHECK (tokens_limit > 0),
    updated_by   bigint REFERENCES users(id) ON DELETE SET NULL,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (token_id, model)
);

CREATE INDEX IF NOT EXISTS idx_ai_key_model_limits_tenant ON ai_key_model_limits (tenant_id);

-- The limit check sums one key's month per model: the model rides in the
-- index too, so the sum reads no table rows. CONCURRENTLY keeps writes
-- flowing while it builds; a failed build leaves an invalid index, so it is
-- dropped first.
DROP INDEX CONCURRENTLY IF EXISTS idx_ai_usage_events_token_model_time;
CREATE INDEX CONCURRENTLY idx_ai_usage_events_token_model_time
    ON ai_usage_events (token_id, created_at) INCLUDE (tenant_id, model, input_tokens, output_tokens)
    WHERE token_id IS NOT NULL;
DROP INDEX CONCURRENTLY IF EXISTS idx_ai_usage_events_token_time;

-- A warning is per model too; '' is the key's one limit.
-- deploy-safe: the running code inserts without the column (it defaults to
-- '') and its ON CONFLICT DO NOTHING names no constraint, so it works with
-- either primary key.
ALTER TABLE ai_key_limit_notices ADD COLUMN IF NOT EXISTS model text NOT NULL DEFAULT '';
-- One statement, so no claim lands while the table has no primary key.
ALTER TABLE ai_key_limit_notices DROP CONSTRAINT IF EXISTS ai_key_limit_notices_pkey,
    ADD PRIMARY KEY (token_id, month, model, level, limit_value);

-- Erasing a person checks every row that names them in updated_by: an index
-- keeps that from reading the whole table.
DROP INDEX CONCURRENTLY IF EXISTS idx_ai_key_limits_updated_by;
CREATE INDEX CONCURRENTLY idx_ai_key_limits_updated_by ON ai_key_limits (updated_by) WHERE updated_by IS NOT NULL;
DROP INDEX CONCURRENTLY IF EXISTS idx_ai_key_model_limits_updated_by;
CREATE INDEX CONCURRENTLY idx_ai_key_model_limits_updated_by ON ai_key_model_limits (updated_by) WHERE updated_by IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_ai_key_model_limits_updated_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_ai_key_limits_updated_by;
DELETE FROM ai_key_limit_notices WHERE model <> '';
ALTER TABLE ai_key_limit_notices DROP CONSTRAINT IF EXISTS ai_key_limit_notices_pkey,
    ADD PRIMARY KEY (token_id, month, level, limit_value);
ALTER TABLE ai_key_limit_notices DROP COLUMN IF EXISTS model;
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_ai_usage_events_token_time
    ON ai_usage_events (token_id, created_at) INCLUDE (tenant_id, input_tokens, output_tokens)
    WHERE token_id IS NOT NULL;
DROP INDEX CONCURRENTLY IF EXISTS idx_ai_usage_events_token_model_time;
DROP TABLE IF EXISTS ai_key_model_limits;
