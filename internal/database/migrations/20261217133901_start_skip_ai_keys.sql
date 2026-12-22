-- +goose Up
-- "Skip for now" on the Start page's keys for AI translation and for the assistant.
ALTER TABLE get_started_org
    ADD COLUMN translation_skipped_at timestamptz,
    ADD COLUMN assistant_skipped_at timestamptz;

-- An organization with a project is past its setup: neither key opens the
-- finished AI step again there.
INSERT INTO get_started_org (tenant_id, translation_skipped_at, assistant_skipped_at)
SELECT DISTINCT p.tenant_id, now(), now()
FROM projects p
WHERE p.deleted_at IS NULL AND p.status <> 'draft'
ON CONFLICT (tenant_id) DO UPDATE
SET translation_skipped_at = COALESCE(get_started_org.translation_skipped_at, now()),
    assistant_skipped_at = COALESCE(get_started_org.assistant_skipped_at, now());

-- +goose Down
ALTER TABLE get_started_org
    DROP COLUMN assistant_skipped_at,
    DROP COLUMN translation_skipped_at;
