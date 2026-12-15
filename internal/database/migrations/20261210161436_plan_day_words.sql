-- +goose Up
-- The words of bulk machine work (machine pre-translation, AI steps) that a
-- plan past its processed words ran on one UTC day, counted as the work runs.
-- tenant_id is the organization whose plan it is; NULL is the server's plan,
-- which counts all its organizations together.
CREATE TABLE plan_day_words (
    day       date   NOT NULL,
    tenant_id bigint REFERENCES tenants(id) ON DELETE CASCADE,
    words     bigint NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX plan_day_words_key ON plan_day_words (day, (COALESCE(tenant_id, 0)));

-- +goose Down
DROP TABLE plan_day_words;
