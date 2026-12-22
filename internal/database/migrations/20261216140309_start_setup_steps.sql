-- +goose Up
-- The Start page's step for inviting people, and the AI translation setup the
-- server makes once per organization: the template a first project starts
-- from, and the two engines it runs.
ALTER TABLE get_started_org
    ADD COLUMN invite_skipped_at   timestamptz,
    ADD COLUMN ai_template_id      bigint REFERENCES templates(id) ON DELETE SET NULL,
    ADD COLUMN ai_mt_engine_id     bigint REFERENCES ai_engines(id) ON DELETE SET NULL,
    ADD COLUMN ai_review_engine_id bigint REFERENCES ai_engines(id) ON DELETE SET NULL;

-- Whether who turned the trial AI credit on agreed that it also runs AI
-- translation, so that project files go to its model. False for a credit turned
-- on for the Assistant alone.
ALTER TABLE shared_org_access
    ADD COLUMN ai_credit_translation boolean NOT NULL DEFAULT false;

-- An organization that already has a project is past its setup: the new step,
-- and the integrations step, which a language model's key no longer finishes,
-- count as skipped there.
INSERT INTO get_started_org (tenant_id, invite_skipped_at, integrations_skipped_at)
SELECT DISTINCT p.tenant_id, now(), now()
FROM projects p
WHERE p.deleted_at IS NULL AND p.status <> 'draft'
ON CONFLICT (tenant_id) DO UPDATE
SET invite_skipped_at = now(),
    integrations_skipped_at = COALESCE(get_started_org.integrations_skipped_at, now());

-- +goose Down
ALTER TABLE shared_org_access
    DROP COLUMN ai_credit_translation;
ALTER TABLE get_started_org
    DROP COLUMN ai_review_engine_id,
    DROP COLUMN ai_mt_engine_id,
    DROP COLUMN ai_template_id,
    DROP COLUMN invite_skipped_at;
