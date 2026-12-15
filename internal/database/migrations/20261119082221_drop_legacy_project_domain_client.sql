-- +goose Up
-- +goose StatementBegin

-- The built-in Domain label holds a project's and a template's domain; the
-- free-text columns are dropped. A project or template that still has a
-- domain in its column but no Domain pick gets one first, with the same
-- folding as the first backfill: trimmed, matched case-insensitively, and a
-- new value spelled as on the lowest id. Only such rows add values: a domain
-- already picked differently adds nothing to the tenant's list. projects.client was never a label
-- and nothing reads it, so it goes without a copy.

INSERT INTO label_values (label_definition_id, value)
SELECT d.id, v.value
FROM (
    SELECT DISTINCT ON (s.tenant_id, lower(s.value)) s.tenant_id, s.value
    FROM (
        SELECT p.tenant_id, btrim(p.domain) AS value, p.id AS ord, 0 AS kind
        FROM projects p
        WHERE p.domain IS NOT NULL AND btrim(p.domain) <> ''
          AND NOT EXISTS (
              SELECT 1 FROM project_labels pl
              JOIN label_definitions pd ON pd.id = pl.label_definition_id AND pd.system_key = 'domain'
              WHERE pl.project_id = p.id)
        UNION ALL
        SELECT t.tenant_id, btrim(t.domain), t.id, 1
        FROM templates t
        WHERE t.domain IS NOT NULL AND btrim(t.domain) <> ''
          AND NOT EXISTS (
              SELECT 1 FROM template_labels tl
              JOIN label_definitions td ON td.id = tl.label_definition_id AND td.system_key = 'domain'
              WHERE tl.template_id = t.id)
    ) s
    ORDER BY s.tenant_id, lower(s.value), s.kind, s.ord
) v
JOIN label_definitions d ON d.tenant_id = v.tenant_id AND d.system_key = 'domain' AND d.deleted_at IS NULL
WHERE NOT EXISTS (
    SELECT 1 FROM label_values lv
    WHERE lv.label_definition_id = d.id AND lv.deleted_at IS NULL AND lower(lv.value) = lower(v.value)
)
ON CONFLICT DO NOTHING;

INSERT INTO project_labels (project_id, label_definition_id, label_value_id)
SELECT p.id, d.id, lv.id
FROM projects p
JOIN label_definitions d ON d.tenant_id = p.tenant_id AND d.system_key = 'domain' AND d.deleted_at IS NULL
JOIN label_values lv ON lv.label_definition_id = d.id AND lv.deleted_at IS NULL
                    AND lower(lv.value) = lower(btrim(p.domain))
WHERE p.domain IS NOT NULL AND btrim(p.domain) <> ''
ON CONFLICT (project_id, label_definition_id) DO NOTHING;

INSERT INTO template_labels (template_id, label_definition_id, label_value_id)
SELECT t.id, d.id, lv.id
FROM templates t
JOIN label_definitions d ON d.tenant_id = t.tenant_id AND d.system_key = 'domain' AND d.deleted_at IS NULL
JOIN label_values lv ON lv.label_definition_id = d.id AND lv.deleted_at IS NULL
                    AND lower(lv.value) = lower(btrim(t.domain))
WHERE t.domain IS NOT NULL AND btrim(t.domain) <> ''
ON CONFLICT (template_id, label_definition_id) DO NOTHING;

-- deploy-safe: the owner accepts a short outage; old pods that still select these columns fail until the rollout ends.
ALTER TABLE projects DROP COLUMN domain, DROP COLUMN client;
-- deploy-safe: same short outage as above, for templates.
ALTER TABLE templates DROP COLUMN domain;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

-- The columns come back filled from the Domain label picks; client stays empty.
ALTER TABLE projects ADD COLUMN client text, ADD COLUMN domain text;
ALTER TABLE templates ADD COLUMN domain text;

UPDATE projects p SET domain = lv.value
FROM project_labels pl
JOIN label_definitions d ON d.id = pl.label_definition_id AND d.system_key = 'domain'
JOIN label_values lv ON lv.id = pl.label_value_id
WHERE pl.project_id = p.id;

UPDATE templates t SET domain = lv.value
FROM template_labels tl
JOIN label_definitions d ON d.id = tl.label_definition_id AND d.system_key = 'domain'
JOIN label_values lv ON lv.id = tl.label_value_id
WHERE tl.template_id = t.id;

-- +goose StatementEnd
