-- +goose Up
-- The Get started card: what the server cannot see for itself. A step that
-- the organization skipped ("Skip for now", "Nothing to install") is the
-- organization's; the MCP "Done" click and "Hide" are each person's.
CREATE TABLE get_started_org (
    tenant_id               bigint PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
    ai_skipped_at           timestamptz,
    store_skipped_at        timestamptz,
    integrations_skipped_at timestamptz
);

CREATE TABLE get_started_member (
    tenant_id   bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_id     bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    mcp_done_at timestamptz,
    hidden_at   timestamptz,
    PRIMARY KEY (tenant_id, user_id)
);

-- +goose Down
DROP TABLE get_started_member;
DROP TABLE get_started_org;
