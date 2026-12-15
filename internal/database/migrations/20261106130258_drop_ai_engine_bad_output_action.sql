-- +goose Up
-- An LLM answer that is still unusable after its retry always rejects the
-- segment to a person; there is no per-engine choice.
ALTER TABLE ai_engine_rows DROP COLUMN bad_output_action;

-- +goose Down
ALTER TABLE ai_engine_rows ADD COLUMN bad_output_action text;
UPDATE ai_engine_rows SET bad_output_action = 'reject' WHERE system_prompt_id IS NOT NULL;
