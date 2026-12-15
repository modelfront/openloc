-- +goose Up
-- Claude Opus 5.5, Sonnet 5.5 and Fable reject thinking:{type:disabled} at
-- every effort, so their engine settings offer no thinking setting. A row that
-- still stores one fails validation on every save; this removes it. The model
-- runs its default adaptive thinking either way, and the other settings stay.
UPDATE ai_engine_rows
SET settings = settings - 'thinking'
WHERE settings ? 'thinking'
  AND (model ILIKE 'claude-opus-5-5%'
    OR model ILIKE 'claude-sonnet-5-5%'
    OR model ILIKE '%fable%');

-- +goose Down
-- Nothing to restore: putting the setting back would make these rows fail
-- validation again.
SELECT 1;
