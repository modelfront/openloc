-- +goose Up
-- Engine rows can hold a setting their model rejects with a 400; the engine
-- settings do not offer it, and a row that still stores it fails validation
-- on every save. Each statement removes one such setting and keeps the rest.

-- OpenAI: reasoning_effort "minimal" exists only on the original GPT-5 line,
-- not on GPT-5.1 and later or the o-series.
UPDATE ai_engine_rows
SET settings = settings - 'reasoning_effort'
WHERE settings->>'reasoning_effort' = 'minimal'
  AND (model ~* '^(ft:)?gpt-(5\.[1-9]|[6-9]|[1-9][0-9])' OR model ~* '^(ft:)?o[0-9]');

-- Claude Opus 4.7 takes effort and adaptive thinking, not the sampling knobs
-- or a fixed thinking budget.
UPDATE ai_engine_rows
SET settings = settings - 'temperature' - 'top_p' - 'top_k' - 'thinking_budget_tokens'
WHERE model ILIKE 'claude-opus-4-7%'
  AND settings ?| ARRAY['temperature', 'top_p', 'top_k', 'thinking_budget_tokens'];

-- Claude Mythos always thinks; it rejects thinking off.
UPDATE ai_engine_rows
SET settings = settings - 'thinking'
WHERE model ILIKE '%mythos%' AND settings ? 'thinking';

-- Claude Haiku 5.5 takes thinking off only at effort high or below; requests
-- already drop the higher effort, and so does the stored row.
UPDATE ai_engine_rows
SET settings = settings - 'effort'
WHERE model ILIKE 'claude-haiku-5-5%'
  AND settings->>'thinking' = 'disabled'
  AND settings->>'effort' IN ('xhigh', 'max');

-- +goose Down
-- Nothing to restore: putting the settings back would make these rows fail
-- validation again.
SELECT 1;
