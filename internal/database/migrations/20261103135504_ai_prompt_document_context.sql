-- +goose Up
-- What a prompt sends besides the batch: the segments around it (or the whole
-- file) as read-only context, and how many TM matches each segment carries.
-- The defaults keep every existing prompt sending exactly what it sends today.
ALTER TABLE ai_prompts
    ADD COLUMN document_context text NOT NULL DEFAULT 'none'
        CHECK (document_context IN ('none', 'neighbors', 'file')),
    ADD COLUMN neighbor_count int NOT NULL DEFAULT 2
        CHECK (neighbor_count BETWEEN 1 AND 10),
    ADD COLUMN tm_match_limit int NOT NULL DEFAULT 1
        CHECK (tm_match_limit BETWEEN 1 AND 5);

-- Prompt-cache tokens, both already counted in input_tokens: the part read
-- from the provider's cache (billed at a discount) and the part written to it
-- (billed at a premium on Claude, free on OpenAI).
ALTER TABLE ai_usage_events
    ADD COLUMN cache_read_tokens bigint NOT NULL DEFAULT 0,
    ADD COLUMN cache_write_tokens bigint NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE ai_usage_events
    DROP COLUMN cache_write_tokens,
    DROP COLUMN cache_read_tokens;

ALTER TABLE ai_prompts
    DROP COLUMN tm_match_limit,
    DROP COLUMN neighbor_count,
    DROP COLUMN document_context;
