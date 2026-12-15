-- +goose Up
-- What a client lets one of its vendor orgs do with AI channels, set by the
-- client's owners and admins on its Vendors list and read on every request of
-- the vendor org (the tenant gate). Meaningful on a vendor org's row only.
--   ai_mcp_allowed        the vendor org may use the MCP server
--   ai_assistant_allowed  the vendor org may use the in-app assistant
--   ai_edits_allowed      those channels may change the client's jobs; off,
--                         they only read them
-- On by default. A constant default only touches the catalog.
ALTER TABLE tenants
    ADD COLUMN ai_mcp_allowed boolean NOT NULL DEFAULT true,
    ADD COLUMN ai_assistant_allowed boolean NOT NULL DEFAULT true,
    ADD COLUMN ai_edits_allowed boolean NOT NULL DEFAULT true;

-- +goose Down
ALTER TABLE tenants
    DROP COLUMN ai_edits_allowed,
    DROP COLUMN ai_assistant_allowed,
    DROP COLUMN ai_mcp_allowed;
