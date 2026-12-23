-- +goose Up
-- The Start page's first project is done when the assistant (or an AI tool
-- over MCP) made it, or when it is older than the organization's assistant.
-- ai_credit_assistant_on_at: when the assistant's credit was last turned on.
-- project_done_at: the step is done with any live project, whoever made it.
-- ai_setup_owed_at: the AI translation setup is still to be made; the sweep
-- makes it.
ALTER TABLE shared_org_access ADD COLUMN ai_credit_assistant_on_at timestamptz;
ALTER TABLE get_started_org
    ADD COLUMN project_done_at timestamptz,
    ADD COLUMN ai_setup_owed_at timestamptz;

INSERT INTO get_started_org (tenant_id, project_done_at)
SELECT DISTINCT p.tenant_id, now() FROM projects p
WHERE p.deleted_at IS NULL AND p.status <> 'draft'
ON CONFLICT (tenant_id) DO UPDATE SET project_done_at = EXCLUDED.project_done_at;

-- +goose Down
ALTER TABLE get_started_org DROP COLUMN ai_setup_owed_at, DROP COLUMN project_done_at;
ALTER TABLE shared_org_access DROP COLUMN ai_credit_assistant_on_at;
