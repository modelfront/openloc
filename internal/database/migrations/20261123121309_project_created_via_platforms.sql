-- +goose Up
-- Where a project was made: the app, a content integration, the MCP server,
-- the public API, or the customer portal. The project list filters on it.
-- deploy-safe: widens the allowed values; the running code only writes app and portal.
ALTER TABLE projects DROP CONSTRAINT projects_created_via_check;
ALTER TABLE projects ADD CONSTRAINT projects_created_via_check
    CHECK (created_via IN ('app', 'integration', 'mcp', 'api', 'portal'));

-- +goose Down
UPDATE projects SET created_via = 'app' WHERE created_via IN ('integration', 'mcp', 'api');
ALTER TABLE projects DROP CONSTRAINT projects_created_via_check;
ALTER TABLE projects ADD CONSTRAINT projects_created_via_check
    CHECK (created_via IN ('app', 'portal'));
