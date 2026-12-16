-- +goose Up
-- A key's per-model rows are the models it may call; a row with no limit is
-- a model it calls with no limit.
-- deploy-safe: only the new code saves a row with no limit, from its own
-- form; until then every row still has one, which the old code reads as before.
ALTER TABLE ai_key_model_limits ALTER COLUMN tokens_limit DROP NOT NULL;

-- +goose Down
-- The old code has no list of models a key may call: a model with no limit
-- runs as it would with no row.
DELETE FROM ai_key_model_limits WHERE tokens_limit IS NULL;
ALTER TABLE ai_key_model_limits ALTER COLUMN tokens_limit SET NOT NULL;
