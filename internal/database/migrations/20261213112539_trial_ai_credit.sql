-- +goose Up
-- The trial AI credit: the limit is the Store's (in US cents; 0: none
-- offered); on, who turned it on and when, and the amount spent (in
-- millionths of a dollar) are the server's own.
ALTER TABLE shared_org_access
    ADD COLUMN ai_credit_cents        bigint      NOT NULL DEFAULT 0,
    ADD COLUMN ai_credit_on           boolean     NOT NULL DEFAULT false,
    ADD COLUMN ai_credit_on_by        bigint      REFERENCES users (id) ON DELETE SET NULL,
    ADD COLUMN ai_credit_on_at        timestamptz,
    ADD COLUMN ai_credit_spent_micros bigint      NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE shared_org_access
    DROP COLUMN ai_credit_spent_micros,
    DROP COLUMN ai_credit_on_at,
    DROP COLUMN ai_credit_on_by,
    DROP COLUMN ai_credit_on,
    DROP COLUMN ai_credit_cents;
