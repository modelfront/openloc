-- name: LockTestOrgParent :one
-- The organization a test organization is made for, locked so that two first
-- uses make one. No row: an organization that has none (a vendor org, the
-- Playground, a test organization, or one not approved).
SELECT id, name FROM tenants
WHERE id = @tenant_id AND kind = 'customer' AND test_of IS NULL AND status = 'approved'
FOR UPDATE;

-- name: GetTestTenantID :one
-- The test organization of @tenant_id; no row before its first use.
SELECT id FROM tenants WHERE test_of = @tenant_id::bigint;

-- name: CreateTestTenant :one
-- A taken slug returns no row, as in CreateApprovedTenant.
INSERT INTO tenants (name, slug, status, test_of)
VALUES (@name, @slug, 'approved', @test_of)
ON CONFLICT (slug) DO NOTHING
RETURNING *;

-- name: CopyTestMemberships :exec
-- A new test organization gets its organization's people with their roles;
-- the memberships_mirror_test trigger keeps them the same after that.
INSERT INTO memberships (user_id, tenant_id, role, extra_roles, portal_human, disabled_at, disabled_reason, joined_via)
SELECT m.user_id, @test_tenant_id::bigint, m.role, m.extra_roles, m.portal_human, m.disabled_at, m.disabled_reason, m.joined_via
FROM memberships m
WHERE m.tenant_id = @tenant_id
ON CONFLICT (user_id, tenant_id) DO NOTHING;

-- name: MarkStaleTestProjectsDeleted :execrows
-- Internal: every tenant. Marks deleted, as a person's delete does, up to
-- @row_limit live projects of test organizations with no change since
-- @before: not the project itself, its files, its jobs, the edits in them,
-- nor its history. projectdelete's sweep then purges them.
UPDATE projects SET deleted_at = now(), updated_at = now()
WHERE id IN (
    SELECT p.id
    FROM projects p
    JOIN tenants t ON t.id = p.tenant_id
    WHERE t.test_of IS NOT NULL AND p.deleted_at IS NULL AND p.updated_at < @before
      AND NOT EXISTS (SELECT 1 FROM project_events e WHERE e.project_id = p.id AND e.created_at >= @before)
      AND NOT EXISTS (
          SELECT 1 FROM files f
          LEFT JOIN jobs j ON j.file_id = f.id
          LEFT JOIN job_translation_stats st ON st.file_id = f.id
          WHERE f.project_id = p.id
            AND (f.updated_at >= @before OR j.updated_at >= @before OR st.last_activity_at >= @before)
      )
    ORDER BY p.id
    LIMIT @row_limit
);

-- name: GetTenantTestOf :one
-- The organization @tenant_id is the test organization of; NULL when it is
-- not one.
SELECT test_of FROM tenants WHERE id = @tenant_id;
