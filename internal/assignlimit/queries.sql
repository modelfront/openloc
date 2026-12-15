-- Step and domain limits on people and vendor orgs; a person's rows sit in
-- their membership's org (tenant_id, user_id); a vendor org's rows sit in its
-- client's org (tenant_id, vendor_tenant_id). Every read joins the live step
-- definition or Domain value, so a soft-deleted one never counts.

-- name: ListAssigneeLimits :many
-- The live step and domain limits of several people of one org
-- (@user_tenant_id, @user_ids) and several vendor orgs of one client
-- (@client_tenant_id, @vendor_ids), ordered by kind and name.
SELECT 'step'::text AS kind, l.user_id, l.vendor_tenant_id, sd.id AS value_id, sd.name AS name
FROM assignee_step_limits l
JOIN step_definitions sd ON sd.id = l.step_definition_id AND sd.deleted_at IS NULL
WHERE (l.tenant_id = @user_tenant_id AND l.user_id = ANY(@user_ids::bigint[]))
   OR (l.tenant_id = @client_tenant_id AND l.vendor_tenant_id = ANY(@vendor_ids::bigint[]))
UNION ALL
SELECT 'domain'::text AS kind, l.user_id, l.vendor_tenant_id, lv.id AS value_id, lv.value AS name
FROM assignee_domain_limits l
JOIN label_values lv ON lv.id = l.label_value_id AND lv.deleted_at IS NULL
WHERE (l.tenant_id = @user_tenant_id AND l.user_id = ANY(@user_ids::bigint[]))
   OR (l.tenant_id = @client_tenant_id AND l.vendor_tenant_id = ANY(@vendor_ids::bigint[]))
ORDER BY kind, name, value_id;

-- name: ListLimitTasks :many
-- The tasks @ids of the org's projects with what the limits look at: the job's
-- pair, the step's live definition, the project's live Domain value, and the
-- names a refusal shows. A task of another org is left out.
SELECT jsa.id, p.source_language, j.target_language, ws.name AS step_name, p.name AS project_name,
       sd.id AS step_definition_id, COALESCE(dv.id, 0)::bigint AS domain_value_id, COALESCE(dv.value, '')::text AS domain_value
FROM job_step_assignments jsa
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
LEFT JOIN step_definitions sd ON sd.id = ws.step_definition_id AND sd.tenant_id = p.tenant_id AND sd.deleted_at IS NULL
LEFT JOIN LATERAL (
    SELECT lv.id, lv.value
    FROM project_labels pl
    JOIN label_definitions ld ON ld.id = pl.label_definition_id AND ld.tenant_id = p.tenant_id
        AND ld.system_key = 'domain' AND ld.deleted_at IS NULL
    JOIN label_values lv ON lv.id = pl.label_value_id AND lv.deleted_at IS NULL
    WHERE pl.project_id = p.id
    LIMIT 1
) dv ON true
WHERE jsa.id = ANY(@ids::bigint[]) AND p.tenant_id = @tenant_id
ORDER BY jsa.id;

-- name: ListLimitDrafts :many
-- The tasks not written yet that each of the jobs @job_ids would get for each
-- of the workflow steps @step_ids, with what the limits look at (as
-- ListLimitTasks). Scoped by the org through the job's project.
SELECT j.id AS job_id, ws.id AS workflow_step_id, p.source_language, j.target_language,
       ws.name AS step_name, p.name AS project_name,
       sd.id AS step_definition_id, COALESCE(dv.id, 0)::bigint AS domain_value_id, COALESCE(dv.value, '')::text AS domain_value
FROM jobs j
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
JOIN workflow_steps ws ON ws.id = ANY(@step_ids::bigint[])
LEFT JOIN step_definitions sd ON sd.id = ws.step_definition_id AND sd.tenant_id = p.tenant_id AND sd.deleted_at IS NULL
LEFT JOIN LATERAL (
    SELECT lv.id, lv.value
    FROM project_labels pl
    JOIN label_definitions ld ON ld.id = pl.label_definition_id AND ld.tenant_id = p.tenant_id
        AND ld.system_key = 'domain' AND ld.deleted_at IS NULL
    JOIN label_values lv ON lv.id = pl.label_value_id AND lv.deleted_at IS NULL
    WHERE pl.project_id = p.id
    LIMIT 1
) dv ON true
WHERE j.id = ANY(@job_ids::bigint[]) AND p.tenant_id = @tenant_id;

-- name: GetLimitPerson :one
-- A person's name and role in an org, for the pair rule and the refusal.
SELECT u.id, COALESCE(NULLIF(u.name, ''), u.email)::text AS name, m.role
FROM memberships m
JOIN users u ON u.id = m.user_id
WHERE m.user_id = @user_id AND m.tenant_id = @tenant_id;

-- name: ListClientStepDefinitions :many
-- The live step definitions among @ids that a person can work (human or
-- hybrid) in the step library of @tenant_id.
SELECT sd.id, sd.name
FROM step_definitions sd
WHERE sd.id = ANY(@ids::bigint[]) AND sd.tenant_id = @tenant_id
  AND sd.deleted_at IS NULL AND sd.step_type IN ('human', 'hybrid')
ORDER BY sd.name, sd.id;

-- name: ListClientDomainValues :many
-- The live values among @ids of the built-in Domain label of @tenant_id.
SELECT lv.id, lv.value AS name
FROM label_values lv
JOIN label_definitions ld ON ld.id = lv.label_definition_id
WHERE lv.id = ANY(@ids::bigint[]) AND ld.tenant_id = @tenant_id
  AND ld.system_key = 'domain' AND ld.deleted_at IS NULL AND lv.deleted_at IS NULL
ORDER BY lv.value, lv.id;

-- name: ListAllClientStepDefinitions :many
-- Every live step definition a person can work in the step library of
-- @tenant_id, by name: what a vendor org with any step may pick from.
SELECT sd.id, sd.name
FROM step_definitions sd
WHERE sd.tenant_id = @tenant_id AND sd.deleted_at IS NULL AND sd.step_type IN ('human', 'hybrid')
ORDER BY sd.name, sd.id;

-- name: ListAllClientDomainValues :many
-- Every live value of the built-in Domain label of @tenant_id, by value.
SELECT lv.id, lv.value AS name
FROM label_values lv
JOIN label_definitions ld ON ld.id = lv.label_definition_id
WHERE ld.tenant_id = @tenant_id AND ld.system_key = 'domain' AND ld.deleted_at IS NULL AND lv.deleted_at IS NULL
ORDER BY lv.value, lv.id;

-- name: DeleteMemberStepLimits :exec
-- Clears a person's step limits in one org, before a replace.
DELETE FROM assignee_step_limits WHERE tenant_id = @tenant_id AND user_id = @user_id;

-- name: DeleteMemberDomainLimits :exec
-- Clears a person's domain limits in one org, before a replace.
DELETE FROM assignee_domain_limits WHERE tenant_id = @tenant_id AND user_id = @user_id;

-- name: DeleteVendorStepLimits :exec
-- Clears a vendor org's step limits set by its client, before a replace.
DELETE FROM assignee_step_limits WHERE tenant_id = @client_tenant_id AND vendor_tenant_id = @vendor_tenant_id;

-- name: DeleteVendorDomainLimits :exec
-- Clears a vendor org's domain limits set by its client, before a replace.
DELETE FROM assignee_domain_limits WHERE tenant_id = @client_tenant_id AND vendor_tenant_id = @vendor_tenant_id;

-- name: InsertStepLimits :exec
-- Writes step limits for one owner: a person (@user_id) or a vendor org
-- (@vendor_tenant_id), never both (the table's CHECK). The caller checked
-- every definition belongs to the client org.
INSERT INTO assignee_step_limits (tenant_id, user_id, vendor_tenant_id, step_definition_id)
SELECT @tenant_id, sqlc.narg('user_id')::bigint, sqlc.narg('vendor_tenant_id')::bigint, v
FROM unnest(@ids::bigint[]) AS v
ON CONFLICT DO NOTHING;

-- name: InsertDomainLimits :exec
-- Writes domain limits for one owner, as InsertStepLimits.
INSERT INTO assignee_domain_limits (tenant_id, user_id, vendor_tenant_id, label_value_id)
SELECT @tenant_id, sqlc.narg('user_id')::bigint, sqlc.narg('vendor_tenant_id')::bigint, v
FROM unnest(@ids::bigint[]) AS v
ON CONFLICT DO NOTHING;

-- name: GetClientVendorOrg :one
-- One vendor org of the client @client_tenant_id, share-locked so turning it
-- off waits for a limit write. No row for any other org.
SELECT t.id, t.name
FROM tenants t
WHERE t.id = @vendor_tenant_id AND t.client_tenant_id = @client_tenant_id AND t.kind = 'vendor'
FOR SHARE;

-- name: GetLimitOrg :one
-- An org's kind and its client, to find whose step library and Domain label
-- its limits come from.
SELECT t.id, t.kind, t.client_tenant_id FROM tenants t WHERE t.id = @tenant_id;

-- name: ListUncoveredVendorLimits :many
-- The steps and domains the client set on vendor org @vendor_tenant_id that no
-- enabled, active member of the vendor may take: their own list allows it (it
-- is empty, or holds it). Only live entries count, in both lists.
WITH vendor_list AS (
    SELECT 'step'::text AS kind, sd.id AS value_id, sd.name
    FROM assignee_step_limits l
    JOIN step_definitions sd ON sd.id = l.step_definition_id AND sd.deleted_at IS NULL
    WHERE l.tenant_id = @client_tenant_id AND l.vendor_tenant_id = @vendor_tenant_id
    UNION ALL
    SELECT 'domain'::text, lv.id, lv.value
    FROM assignee_domain_limits l
    JOIN label_values lv ON lv.id = l.label_value_id AND lv.deleted_at IS NULL
    WHERE l.tenant_id = @client_tenant_id AND l.vendor_tenant_id = @vendor_tenant_id
), people AS (
    SELECT m.user_id
    FROM memberships m
    JOIN users u ON u.id = m.user_id AND u.is_active
    WHERE m.tenant_id = @vendor_tenant_id AND m.disabled_at IS NULL AND m.work_status <> 'on_hold'
), own AS (
    SELECT 'step'::text AS kind, l.user_id, l.step_definition_id AS value_id
    FROM assignee_step_limits l
    JOIN step_definitions sd ON sd.id = l.step_definition_id AND sd.deleted_at IS NULL
    WHERE l.tenant_id = @vendor_tenant_id AND l.user_id IS NOT NULL
    UNION ALL
    SELECT 'domain'::text, l.user_id, l.label_value_id
    FROM assignee_domain_limits l
    JOIN label_values lv ON lv.id = l.label_value_id AND lv.deleted_at IS NULL
    WHERE l.tenant_id = @vendor_tenant_id AND l.user_id IS NOT NULL
)
SELECT vl.kind, vl.value_id, vl.name
FROM vendor_list vl
WHERE NOT EXISTS (
    SELECT 1 FROM people
    WHERE NOT EXISTS (SELECT 1 FROM own WHERE own.user_id = people.user_id AND own.kind = vl.kind)
       OR EXISTS (SELECT 1 FROM own WHERE own.user_id = people.user_id AND own.kind = vl.kind AND own.value_id = vl.value_id)
)
ORDER BY vl.kind DESC, vl.name, vl.value_id;
