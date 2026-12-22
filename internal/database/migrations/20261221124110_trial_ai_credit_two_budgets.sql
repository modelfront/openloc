-- +goose Up
-- The trial AI credit is two budgets, each with the limit the Store gives it:
-- the assistant's (ai_credit_cents, ai_credit_on, ai_credit_spent_micros) and
-- AI translation's (ai_credit_translation_cents, ai_credit_translation_on,
-- ai_credit_translation_spent_micros). Each is turned on and used up on its
-- own. ai_credit_translation_cents is NULL while the Store names no limit
-- for translation: ai_credit_cents is its limit then. What an organization spent before stays
-- on the assistant's budget; translation starts with its whole budget.
-- ai_credit_translation is the one-budget flag: no budget reads it, and the
-- switches keep it equal to (ai_credit_on AND ai_credit_translation_on), so a
-- pod of the code before this one translates on the credit only where both
-- budgets are on.
-- deploy-safe: new columns, NULL or with constant defaults; the old code neither reads nor writes them.
ALTER TABLE shared_org_access
    ADD COLUMN ai_credit_translation_cents bigint,
    ADD COLUMN ai_credit_translation_on boolean NOT NULL DEFAULT false,
    ADD COLUMN ai_credit_translation_spent_micros bigint NOT NULL DEFAULT 0;

-- Translation runs on the credit where the one credit was on and its owner
-- agreed to translation.
UPDATE shared_org_access
SET ai_credit_translation_on = true
WHERE ai_credit_on AND ai_credit_translation;

-- A credit that is off translates nothing: its one-budget flag goes off too.
-- deploy-safe: the old code reads ai_credit_translation only while ai_credit_on is true.
UPDATE shared_org_access
SET ai_credit_translation = false
WHERE ai_credit_translation AND NOT ai_credit_on;

-- +goose Down
-- One budget again: what translation spent joins the assistant's. The
-- one-budget flag says translation only where both budgets are on, so a
-- rollback never turns on a budget nobody agreed to.
UPDATE shared_org_access
SET ai_credit_spent_micros = ai_credit_spent_micros + ai_credit_translation_spent_micros,
    ai_credit_translation = ai_credit_on AND ai_credit_translation_on;
ALTER TABLE shared_org_access
    DROP COLUMN ai_credit_translation_spent_micros,
    DROP COLUMN ai_credit_translation_on,
    DROP COLUMN ai_credit_translation_cents;
