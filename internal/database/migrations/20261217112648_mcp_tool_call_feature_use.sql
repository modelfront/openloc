-- +goose Up
-- Whether a successful tool call is a use of the MCP in the Store report: a
-- tool that writes or hands out a file. A read only makes the caller active.
-- The calls already recorded keep counting, as they did; a new row says it.
-- deploy-safe: a new column with a default; the old code never names it.
ALTER TABLE mcp_tool_calls ADD COLUMN feature_use boolean NOT NULL DEFAULT true;
-- deploy-safe: changes only the default of the column added above.
ALTER TABLE mcp_tool_calls ALTER COLUMN feature_use SET DEFAULT false;

-- +goose Down
ALTER TABLE mcp_tool_calls DROP COLUMN feature_use;
