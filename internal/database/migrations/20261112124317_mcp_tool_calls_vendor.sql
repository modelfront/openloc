-- +goose Up
-- The vendor org an MCP tool call worked for: a vendor member's call on the
-- client's job is recorded in the client's tenant, like the rest of that work,
-- and this names the vendor. No foreign key, so the mark holds after the
-- vendor org is deleted, like translation_history.vendor_tenant_id. Adding a
-- column with no default only touches the catalog; no backfill, since no
-- vendor member could call MCP before.
ALTER TABLE mcp_tool_calls ADD COLUMN vendor_tenant_id bigint;

-- +goose Down
ALTER TABLE mcp_tool_calls DROP COLUMN vendor_tenant_id;
