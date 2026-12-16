-- name: GetAIKeyLimitState :one
-- One key's limit and its input and output tokens together in
-- [from_at, to_at), for the check before each provider call. No row when the
-- key has no limit. Sums through the (token_id, created_at) index.
SELECT l.tokens_limit,
       COALESCE(u.tokens, 0)::bigint AS tokens
FROM ai_key_limits l
LEFT JOIN LATERAL (
    SELECT sum(e.input_tokens + e.output_tokens) AS tokens
    FROM ai_usage_events e
    WHERE e.token_id = l.token_id AND e.tenant_id = l.tenant_id
      AND e.created_at >= @from_at::timestamptz AND e.created_at < @to_at::timestamptz
) u ON true
WHERE l.token_id = @token_id AND l.tenant_id = @tenant_id;

-- name: ListAIKeyUsage :many
-- Every key of an organization with its limit and its tokens in
-- [from_at, to_at): the Integrations page's key rows.
SELECT t.id AS token_id, v.provider,
       l.tokens_limit,
       COALESCE(u.input_tokens, 0)::bigint AS input_tokens,
       COALESCE(u.output_tokens, 0)::bigint AS output_tokens
FROM ai_vendor_tokens t
JOIN ai_vendors v ON v.id = t.vendor_id
LEFT JOIN ai_key_limits l ON l.token_id = t.id AND l.tenant_id = v.tenant_id
LEFT JOIN LATERAL (
    SELECT sum(e.input_tokens) AS input_tokens, sum(e.output_tokens) AS output_tokens
    FROM ai_usage_events e
    WHERE e.token_id = t.id AND e.tenant_id = v.tenant_id
      AND e.created_at >= @from_at::timestamptz AND e.created_at < @to_at::timestamptz
) u ON true
WHERE v.tenant_id = @tenant_id
ORDER BY t.id;

-- name: ListAIKeyUsageByModel :many
-- One key's tokens in [from_at, to_at) per model and purpose, the most used
-- first.
SELECT e.model, e.purpose,
       sum(e.input_tokens)::bigint AS input_tokens,
       sum(e.output_tokens)::bigint AS output_tokens,
       count(*)::bigint AS calls
FROM ai_usage_events e
WHERE e.token_id = @token_id::bigint AND e.tenant_id = @tenant_id
  AND e.created_at >= @from_at::timestamptz AND e.created_at < @to_at::timestamptz
GROUP BY e.model, e.purpose
ORDER BY sum(e.input_tokens + e.output_tokens) DESC, e.model, e.purpose;

-- name: GetAIKeyLimit :one
SELECT tokens_limit
FROM ai_key_limits
WHERE token_id = @token_id AND tenant_id = @tenant_id;

-- name: UpsertAIKeyLimit :exec
-- Sets a key's limit; NULL is no limit. The caller checks the key belongs
-- to tenant_id.
INSERT INTO ai_key_limits (token_id, tenant_id, tokens_limit, updated_by)
VALUES (@token_id, @tenant_id, sqlc.narg('tokens_limit')::bigint, sqlc.narg('updated_by')::bigint)
ON CONFLICT (token_id) DO UPDATE
SET tokens_limit = EXCLUDED.tokens_limit,
    updated_by = EXCLUDED.updated_by,
    updated_at = now()
WHERE ai_key_limits.tenant_id = EXCLUDED.tenant_id;

-- name: ClaimAIKeyLimitNotice :many
-- Internal: aiusage.Limiter, after GetAIKeyLimitState found the key in its
-- organization. Takes the right to send one warning ('' model: the key's one
-- limit): a row back means this caller sends it, none means it was sent
-- already.
INSERT INTO ai_key_limit_notices (token_id, month, model, level, limit_value)
VALUES (@token_id, @month::date, @model, @level, @limit_value)
ON CONFLICT DO NOTHING
RETURNING token_id;

-- name: ReleaseAIKeyLimitNotice :exec
-- Internal: aiusage.Limiter. Gives back a claimed warning that could not be
-- sent, so a later call sends it.
DELETE FROM ai_key_limit_notices
WHERE token_id = @token_id AND month = @month::date AND model = @model AND level = @level AND limit_value = @limit_value;

-- name: ListAIKeyModelLimitUsage :many
-- The models an organization's keys may call, or one key's when token_id is
-- set, each with its limit (NULL is none) and its input and output tokens together in
-- [from_at, to_at): the limit chips, the Usage box and the check before each
-- provider call. Sums through the (token_id, created_at) index, which carries
-- the model.
SELECT ml.token_id, ml.model, ml.tokens_limit,
       COALESCE(u.tokens, 0)::bigint AS tokens
FROM ai_key_model_limits ml
LEFT JOIN LATERAL (
    SELECT sum(e.input_tokens + e.output_tokens) AS tokens
    FROM ai_usage_events e
    WHERE e.token_id = ml.token_id AND e.tenant_id = ml.tenant_id AND e.model = ml.model
      AND e.created_at >= @from_at::timestamptz AND e.created_at < @to_at::timestamptz
) u ON true
WHERE ml.tenant_id = @tenant_id
  AND (sqlc.narg('token_id')::bigint IS NULL OR ml.token_id = sqlc.narg('token_id'))
ORDER BY ml.token_id, ml.model;

-- name: DeleteAIKeyModelLimits :exec
-- Clears a key's per-model limits, inside the transaction that saves its
-- limits again. A limit is a setting replaced as a whole, not an entity
-- someone deletes. The caller checks the key belongs to tenant_id.
DELETE FROM ai_key_model_limits
WHERE token_id = @token_id AND tenant_id = @tenant_id;

-- name: InsertAIKeyModelLimits :exec
-- Sets the models a key may call, each with its limit (0 in tokens_limits is
-- none), after DeleteAIKeyModelLimits in the same transaction. The caller
-- checks the key belongs to tenant_id.
INSERT INTO ai_key_model_limits (token_id, tenant_id, model, tokens_limit, updated_by)
SELECT @token_id::bigint, @tenant_id::bigint, m.model, NULLIF(m.tokens_limit, 0), sqlc.narg('updated_by')::bigint
FROM (
    SELECT unnest(@models::text[])          AS model,
           unnest(@tokens_limits::bigint[]) AS tokens_limit
) m;
