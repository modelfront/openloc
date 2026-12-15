-- +goose Up
-- An issue can be about several areas, like labels: `areas` replaces the
-- single `area`. Never empty; no pick is {other}. The app keeps the list
-- sorted by the areas' labels, so the first one is what the list sorts by.
-- An area change in the history keeps the field 'area', with the lists
-- comma-joined, as tag changes are.
ALTER TABLE issues ADD COLUMN areas text[] NOT NULL DEFAULT '{other}';
UPDATE issues SET areas = ARRAY[area];
-- deploy-safe: on a column this migration adds; the old code never writes it, and its default passes.
ALTER TABLE issues ADD CONSTRAINT issues_areas_check CHECK (
    cardinality(areas) > 0 AND areas <@ ARRAY[
        'editor', 'tm', 'terminology', 'mt', 'ai_engines', 'qa', 'workflow',
        'project_settings', 'general_settings', 'dashboards', 'integrations', 'api',
        'projects', 'tasks', 'chat', 'mcp', 'other']::text[]);
-- deploy-safe: NOT safe for the old code, which still reads and writes `area`: issue
-- reporting and editing fail until the rollout ends. The owner accepted that short outage.
ALTER TABLE issues DROP COLUMN area;
CREATE INDEX issues_areas_idx ON issues USING gin (areas) WHERE deleted_at IS NULL;

-- +goose Down
-- Each issue keeps its first area; a history entry keeps the first of each list.
ALTER TABLE issues ADD COLUMN area text NOT NULL DEFAULT 'other';
UPDATE issues SET area = areas[1];
ALTER TABLE issues ADD CONSTRAINT issues_area_check CHECK (area IN (
    'editor', 'tm', 'terminology', 'mt', 'ai_engines', 'qa', 'workflow',
    'project_settings', 'general_settings', 'dashboards', 'integrations', 'api',
    'projects', 'tasks', 'chat', 'mcp', 'other'));
UPDATE issue_comments SET from_value = split_part(from_value, ',', 1) WHERE field = 'area' AND from_value LIKE '%,%';
UPDATE issue_comments SET to_value = split_part(to_value, ',', 1) WHERE field = 'area' AND to_value LIKE '%,%';
DROP INDEX issues_areas_idx;
ALTER TABLE issues DROP COLUMN areas;
